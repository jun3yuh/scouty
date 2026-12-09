package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const slickRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel><title>SD</title>
<item><title>Ryobi USB Rechargeable Tire Inflator (Tool Only) $29.85 + Free S&amp;H</title>
<link>%[1]s/f/20493948-ryobi?utm_source=rss&amp;utm_medium=RSS2</link>
<description>Home Depot has it for $29.88. https://www.homedepot.com/p/RYOBI-Inflator/341861757?cm_mmc=aff&amp;utm_source=x</description>
<content:encoded><![CDATA[<div>Thumb Score: +58 </div>]]></content:encoded>
<pubDate>Wed, 09 Dec 2026 19:05:45 +0000</pubDate><guid>thread-20493948</guid></item>
<item><title>Photo Prints $0.12 Each</title><link>%[1]s/f/20488773-prints</link>
<description>https://photo.walgreens.com/store...ory=Prints</description>
<content:encoded><![CDATA[<div>Thumb Score: +41 </div>]]></content:encoded><guid>thread-20488773</guid></item>
</channel></rss>`

const slickThread = `<html><script>var d={"category":"Automotive Tools","isExpiredDeal":"No","threadId":20493948,"fireLevel":0,"finalPrice":"29.88","listPrice":"49.97"}</script>
<div data-product-exitwebsite="homedepot.com"></div></html>`

func TestSlickdeals(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/feed":
			fmt.Fprintf(w, slickRSS, srv.URL)
		case strings.HasPrefix(r.URL.Path, "/f/20493948"):
			fmt.Fprint(w, slickThread)
		default:
			http.Error(w, "nope", 404)
		}
	}))
	defer srv.Close()
	got, err := Slickdeals{Feeds: []string{srv.URL + "/feed"}}.Fetch(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d deals, err %v", len(got), err)
	}
	d := got[0]
	if d.ID != "20493948" || d.Votes != 58 || d.Price != 29.88 || d.ListPrice != 49.97 ||
		d.Category != "Automotive Tools" || d.Store != "homedepot.com" || d.Expired {
		t.Errorf("deal: %+v", d)
	}
	if d.URL != "https://www.homedepot.com/p/RYOBI-Inflator/341861757?cm_mmc=aff" {
		t.Errorf("store link: %q", d.URL)
	}
	if strings.Contains(d.PageURL, "utm_") {
		t.Errorf("thread link not cleaned: %q", d.PageURL)
	}
	if got[1].URL != got[1].PageURL { // truncated store URL: fall back to the thread
		t.Errorf("truncated link should fall back to thread: %q", got[1].URL)
	}
}

func TestBlockedSourceErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/empty" {
			fmt.Fprint(w, "<html><body>nothing</body></html>")
			return
		}
		http.Error(w, "blocked", 403)
	}))
	defer srv.Close()
	if _, err := (Slickdeals{Feeds: []string{srv.URL + "/x"}}).Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Errorf("slickdeals 403: %v", err)
	}
	if _, err := (Ebay{URL: srv.URL + "/empty"}).Fetch(context.Background()); err != ErrEmpty {
		t.Errorf("ebay empty page: %v", err)
	}
	if _, err := (Reddit{Sub: "buildapcsales", APIURL: srv.URL}).Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "app key") {
		t.Errorf("reddit without key: %v", err)
	}
}

func TestEbay(t *testing.T) {
	page := `<div class="dne-itemtile dne-itemtile-medium"><a href=https://www.ebay.com/itm/358456698679?_trkparms=5373%3A0 itemprop=url>
<h3 class="dne-itemtile-title ellipse-2" title="Nintendo Switch 32GB Console"></h3></a>
<div class=dne-itemtile-price><span itemprop=price class=first>$199.99</span></div>
<div class=dne-itemtile-original-price><span class=itemtile-price-strikethrough>$339.99 </span></div></div>
<div class="dne-itemtile dne-show-more"></div>`
	got := ParseEbayDeals([]byte(page))
	if len(got) != 1 {
		t.Fatalf("got %d", len(got))
	}
	d := got[0]
	if d.ID != "358456698679" || d.Price != 199.99 || d.ListPrice != 339.99 || d.URL != "https://www.ebay.com/itm/358456698679" {
		t.Errorf("%+v", d)
	}
}

func TestRedditOAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if id, sec, ok := r.BasicAuth(); !ok || id != "id" || sec != "sec" {
				http.Error(w, "bad", 401)
				return
			}
			fmt.Fprint(w, `{"access_token":"tok","expires_in":3600}`)
		case "/r/buildapcsales/new.json":
			if r.Header.Get("Authorization") != "bearer tok" {
				http.Error(w, "no", 403)
				return
			}
			fmt.Fprint(w, `{"data":{"children":[
{"data":{"id":"a1","title":"[RAM] G.Skill 32GB DDR5 6000 - $79.99 ($109.99 - $30)","url":"https://www.amazon.com/dp/B0ABCDEFGH?tag=x-20","permalink":"/r/buildapcsales/comments/a1/x/","score":120,"link_flair_text":"","created_utc":1765300000,"domain":"amazon.com"}},
{"data":{"id":"a2","title":"[SSD] Old one $50","url":"https://newegg.com/p/1","permalink":"/r/x/2","score":5,"link_flair_text":"Expired: Product Not Available"}},
{"data":{"id":"s","title":"Weekly thread","stickied":true}}]}}`)
		}
	}))
	defer srv.Close()
	auth := &RedditAuth{ID: "id", Secret: "sec", TokenURL: srv.URL + "/token"}
	got, err := Reddit{Sub: "buildapcsales", Auth: auth, APIURL: srv.URL}.Fetch(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("%d %v", len(got), err)
	}
	if d := got[0]; d.Category != "RAM" || d.Price != 79.99 || d.ListPrice != 109.99 || d.Votes != 120 || d.URL != "https://www.amazon.com/dp/B0ABCDEFGH" {
		t.Errorf("%+v", d)
	}
	if !got[1].Expired {
		t.Errorf("expired flair: %+v", got[1])
	}
	bad := &RedditAuth{ID: "id", Secret: "wrong", TokenURL: srv.URL + "/token"}
	if _, err := (Reddit{Sub: "buildapcsales", Auth: bad, APIURL: srv.URL}).Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "app key") {
		t.Errorf("bad key: %v", err)
	}
}
