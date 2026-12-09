package sources

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Fixtures follow the real feeds' shapes (checked 2026-12-09), with made-up deals.
const dealNewsRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dealnews="https://www.dealnews.com/ns/rss/1.1.htm"><channel><title>DealNews</title>
<item><title>CAP 150-lb. Rubber Hex Dumbbell Set for $120 + free shipping</title>
<link>https://www.dealnews.com/CAP-Dumbbell-Set/22482037.html?iref=rss</link>
<description>&lt;div class="snippet summary"&gt;This set is $70 off at Walmart. Buy Now at Walmart&lt;/div&gt;</description>
<guid>https://www.dealnews.com/22482037.html?iref=rss</guid><pubDate>Wed, 09 Dec 2026 14:50:16 -0500</pubDate>
<dealnews:retailer>Walmart</dealnews:retailer><dealnews:category>Exercise Equipment</dealnews:category>
<dealnews:dealType>deal</dealnews:dealType><dealnews:price currency="USD">120.00</dealnews:price></item>
<item><title>REI Past Season Footwear Deals: Up to 70% off + free shipping w/ $100</title>
<link>https://www.dealnews.com/REI-Footwear/22482000.html?iref=rss</link><guid>https://www.dealnews.com/22482000.html?iref=rss</guid>
<dealnews:retailer>REI</dealnews:retailer><dealnews:dealType>sale</dealnews:dealType></item>
</channel></rss>`

const bensRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Ben's</title>
<item><title>Fsolis Book Nook Kit  $30 at Amazon</title>
<description>&lt;p&gt;Amazon has the Fsolis Book Nook Kit for &lt;b&gt;$30&lt;/b&gt;. &lt;a href="https://www.amazon.com/Fsolis-Book-Nook/dp/B0CJ2S15WT?ie=UTF8&amp;tag=bensb407-20&amp;linkCode=ur2"&gt;Buy&lt;/a&gt;&lt;/p&gt;</description>
<link>https://bensbargains.com/bargain/fsolis-book-nook-kit-1104542/#rss</link>
<guid isPermaLink="false">https://bensbargains.com/bargain/fsolis-book-nook-kit-1104542/</guid>
<pubDate>Wed, 09 Dec 2026 11:17:00 -0800</pubDate></item>
<item><title>Shark Handheld Vacuum  $40 at Woot</title>
<description>&lt;a href="https://bensbargains.com/r2/x"&gt;own link&lt;/a&gt; &lt;a href="http://www.tkqlhce.com/click-404255-13112209?url=https%3A%2F%2Fhome.woot.com%2Foffers%2Fshark-vacuum"&gt;Woot&lt;/a&gt;</description>
<link>https://bensbargains.com/bargain/shark-1104540/#rss</link><guid>https://bensbargains.com/bargain/shark-1104540/</guid></item>
</channel></rss>`

const dealCatcherRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>DealCatcher</title>
<item><title>Woot - GAMDIAS TALOS P1A E-ATX Mid-Tower Gaming PC Case $50.00</title>
<pubDate>Wed, 09 Dec 2026 19:50:15 GMT</pubDate>
<link>https://www.dealcatcher.com/deals/computers-office/peripherals/gamdias-talos-500392?utm_source=rss</link>
<guid>https://www.dealcatcher.com/deals/computers-office/peripherals/gamdias-talos-500392?utm_source=rss</guid>
<description>&lt;img src="https://images.dealcatcher.com/x.jpeg" alt="Woot Deal"&gt;</description></item>
</channel></rss>`

const toysRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>9to5Toys</title>
<item><title>Refresh your Apple Magic Mouse while it&#8217;s $63 at 37% off (Best price ever)</title>
<link>https://9to5toys.com/2026/12/09/magic-mouse/</link><category>Deals</category>
<guid isPermaLink="false">https://9to5toys.com/?p=1250123</guid><pubDate>Wed, 09 Dec 2026 18:55:57 +0000</pubDate>
<description>&lt;a href="https://9to5toys.com/2026/12/09/magic-mouse/#more"&gt;more&lt;/a&gt; &lt;a href="SRV/short/abc"&gt;Amazon&lt;/a&gt;</description></item>
<item><title>They&#8217;re back! AirPods Pro 3 at $100 off, AirPods 5 at $89 low &#8211; Holiday shipping starting to slip</title>
<link>https://9to5toys.com/2026/12/09/airpods-back/</link><category>Deals</category>
<guid isPermaLink="false">https://9to5toys.com/?p=1250130</guid>
<description>&lt;p&gt;Amazon has now brought back the wild $100 price drop on AirPods Pro 3 and all-time low pricing on AirPods 5 at just $89.&lt;/p&gt;
&lt;ul&gt;&lt;li&gt;AirPods 5 $89 (Reg. $129) &#8211; Best price ever&lt;/li&gt;&lt;li&gt;AirPods Pro 3 $149 (Reg. $249) &#8211; $100 off!&lt;/li&gt;&lt;li&gt;AirPods Max 2 Silver (RED) $450 (Reg. $500) &#8211; All-time low&lt;/li&gt;&lt;/ul&gt;</description></item>
<item><title>Apple AirPods 5 with ANC now even lower at new $89 all-time low (Best price ever)</title>
<link>https://9to5toys.com/2026/12/06/airpods-5/</link><category>Deals</category>
<guid isPermaLink="false">https://9to5toys.com/?p=1250131</guid>
<description>&lt;p&gt;Amazon has now dropped the AirPods 5 price even lower to $89 shipped.&lt;/p&gt;&lt;p&gt;This surprising price drop comes just after catching the wild $400 price drops on M5 MacBook Air, and all-time low pricing on the most affordable 13-inch M5 iPad Pro at $350 off.&lt;/p&gt;</description></item>
<item><title>The palm-sized 2nd-Gen Bose SoundLink Micro Bluetooth speaker just hit a new $59 low ($70 off)</title>
<link>https://9to5toys.com/2026/12/09/bose-micro/</link><category>Deals</category>
<guid isPermaLink="false">https://9to5toys.com/?p=1250133</guid>
<description>&lt;p&gt;Amazon is now offering the Bose SoundLink Micro at $59 shipped. Also check out the Sonos Era 100 at $50 off.&lt;/p&gt;</description></item>
<item><title>Galaxy Watch 9/Ultra 2: Up to $250 off w/ trade, $100 store credit, more</title>
<link>https://9to5toys.com/2026/12/09/galaxy-watch/</link><category>Deals</category>
<guid isPermaLink="false">https://9to5toys.com/?p=1250132</guid>
<description>&lt;p&gt;Everyone can score at least $50 in instant store credit with Galaxy Watch 9 and $100 with Galaxy Watch Ultra 2 right now.&lt;/p&gt;</description></item>
<item><title>Apple announces a new thing</title><link>https://9to5toys.com/2026/12/09/news/</link><category>News</category>
<guid isPermaLink="false">https://9to5toys.com/?p=1250124</guid></item>
</channel></rss>`

func feedServer(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dealnews":
			fmt.Fprint(w, dealNewsRSS)
		case "/bens":
			io.WriteString(w, bensRSS)
		case "/dealcatcher":
			fmt.Fprint(w, dealCatcherRSS)
		case "/9to5":
			io.WriteString(w, strings.ReplaceAll(toysRSS, "SRV", srv.URL))
		case "/short/abc": // like link.amazon -> amzlinks.in -> amazon.com
			http.Redirect(w, r, "/short/hop", http.StatusFound)
		case "/short/hop":
			http.Redirect(w, r, "https://www.amazon.com/Apple-Magic-Mouse/dp/B0DL72PK1P?th=1&linkCode=sl2&tag=toysj-20", http.StatusFound)
		case "/html":
			fmt.Fprint(w, "<html><body>Just a moment...</body></html>")
		case "/empty":
			fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>x</title></channel></rss>`)
		default:
			http.Error(w, "blocked", 403)
		}
	}))
	t.Cleanup(srv.Close)
	shortHosts = append(shortHosts, "127.0.0.1")
	t.Cleanup(func() { shortHosts = shortHosts[:len(shortHosts)-1] })
	return srv
}

func fetch(t *testing.T, f Feed, url string) []string {
	f.URL = url
	got, err := f.Fetch(context.Background())
	if err != nil {
		t.Fatalf("%s: %v", f.Label, err)
	}
	var out []string
	for _, d := range got {
		out = append(out, fmt.Sprintf("%s|%s|%s|%.2f|%.2f|%s|%s", d.Source, d.ID, d.Title, d.Price, d.ListPrice, d.Store, d.URL))
	}
	return out
}

func TestFeeds(t *testing.T) {
	srv := feedServer(t)
	cases := []struct {
		f    Feed
		path string
		want []string
	}{
		{NewDealNews(), "/dealnews", []string{
			"DealNews|22482037|CAP 150-lb. Rubber Hex Dumbbell Set for $120 + free shipping|120.00|190.00|Walmart|https://www.dealnews.com/CAP-Dumbbell-Set/22482037.html",
			"DealNews|22482000|REI Past Season Footwear Deals: Up to 70% off + free shipping w/ $100|0.00|0.00|REI|https://www.dealnews.com/REI-Footwear/22482000.html"}},
		{NewBensBargains(), "/bens", []string{
			"Ben's Bargains|1104542|Fsolis Book Nook Kit $30 at Amazon|30.00|0.00|Amazon|https://www.amazon.com/dp/B0CJ2S15WT",
			"Ben's Bargains|1104540|Shark Handheld Vacuum $40 at Woot|40.00|0.00|Woot|https://home.woot.com/offers/shark-vacuum"}},
		{NewDealCatcher(), "/dealcatcher", []string{
			"DealCatcher|500392|GAMDIAS TALOS P1A E-ATX Mid-Tower Gaming PC Case $50.00|50.00|0.00|Woot|https://www.dealcatcher.com/deals/computers-office/peripherals/gamdias-talos-500392"}},
		// The News post is skipped; the short link is resolved and cleaned. Real posts from
		// 2026-12-09: "$X off" is never the price; trade-in/credit amounts are skipped; the list
		// price is "(Reg. $Y)" right after the deal's own price, else the title's own "($70
		// off)" or "$63 at 37% off", never another product's "$350 off" in the post body.
		{New9to5Toys(), "/9to5", []string{
			"9to5Toys|1250123|Refresh your Apple Magic Mouse while it’s $63 at 37% off (Best price ever)|63.00|100.00|amazon.com|https://www.amazon.com/dp/B0DL72PK1P",
			"9to5Toys|1250130|They’re back! AirPods Pro 3 at $100 off, AirPods 5 at $89 low – Holiday shipping starting to slip|89.00|129.00||https://9to5toys.com/2026/12/09/airpods-back/",
			"9to5Toys|1250131|Apple AirPods 5 with ANC now even lower at new $89 all-time low (Best price ever)|89.00|0.00||https://9to5toys.com/2026/12/06/airpods-5/",
			"9to5Toys|1250133|The palm-sized 2nd-Gen Bose SoundLink Micro Bluetooth speaker just hit a new $59 low ($70 off)|59.00|129.00||https://9to5toys.com/2026/12/09/bose-micro/",
			"9to5Toys|1250132|Galaxy Watch 9/Ultra 2: Up to $250 off w/ trade, $100 store credit, more|0.00|0.00||https://9to5toys.com/2026/12/09/galaxy-watch/"}},
	}
	for _, c := range cases {
		got := fetch(t, c.f, srv.URL+c.path)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got %s\nwant %s", c.f.Label, strings.Join(got, "\n     "), strings.Join(c.want, "\n     "))
		}
	}
}

func TestFeedBreaks(t *testing.T) {
	srv := feedServer(t)
	for path, want := range map[string]string{"/blocked": "blocked (HTTP 403)", "/html": "isn't valid RSS", "/empty": "no deals found"} {
		f := NewDealNews()
		f.URL = srv.URL + path
		if _, err := f.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", path, err, want)
		}
	}
	if got := Resolve(context.Background(), "https://example.com/not-short"); got != "https://example.com/not-short" {
		t.Errorf("non-short links are left alone: %q", got)
	}
}

func TestFeedDealsAreEditorPicks(t *testing.T) {
	srv := feedServer(t)
	f := NewDealCatcher()
	f.URL = srv.URL + "/dealcatcher"
	got, err := f.Fetch(context.Background())
	if err != nil || len(got) == 0 || !got[0].EditorPick {
		t.Errorf("feed deals should be editor picks: %v %+v", err, got)
	}
}
