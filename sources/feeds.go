package sources

import (
	"bytes"
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jun3yuh/scouty/deals"
	"github.com/mmcdole/gofeed"
)

// Public deal RSS feeds (no key or account). Checked 2026-12-09: each returned current
// deals to juneserver and its robots.txt allows the feed. See README, Sources.

// Feed is one RSS deal feed with a site-specific item parser.
type Feed struct {
	Label string
	URL   string
	Parse func(ctx context.Context, it *gofeed.Item) (deals.Deal, bool)
}

func (f Feed) Name() string { return f.Label }

func (f Feed) Fetch(ctx context.Context) ([]deals.Deal, error) {
	body, err := get(ctx, f.URL, nil)
	if err != nil {
		return nil, err
	}
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("the feed isn't valid RSS anymore (" + short(err.Error()) + ")")
	}
	var out []deals.Deal
	seen := map[string]bool{}
	for _, it := range feed.Items {
		d, ok := f.Parse(ctx, it)
		if !ok || d.ID == "" || seen[d.ID] || strings.TrimSpace(d.Title) == "" {
			continue
		}
		seen[d.ID] = true
		d.Source = f.Label
		d.EditorPick = true
		if it.PublishedParsed != nil {
			d.Posted = *it.PublishedParsed
		}
		if d.PageURL == "" {
			d.PageURL = deals.CleanURL(it.Link)
		}
		if d.URL == "" {
			d.URL = d.PageURL
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil, ErrEmpty
	}
	return out, nil
}

func short(s string) string {
	if len(s) > 80 {
		return s[:80]
	}
	return s
}

var (
	reHref   = regexp.MustCompile(`href=["'](https?://[^"']+)["']`)
	reTagsRe = regexp.MustCompile(`<[^>]+>`)
	reDigits = regexp.MustCompile(`[0-9]{3,}`)
)

func text(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(reTagsRe.ReplaceAllString(s, " "))), " ")
}

func ext(it *gofeed.Item, prefix, name string) string {
	if e := it.Extensions[prefix][name]; len(e) > 0 {
		return strings.TrimSpace(e[0].Value)
	}
	return ""
}

// NewDealNews reads DealNews' main feed. It gives price, retailer and category as fields;
// "$X off" in the summary gives the list price. Store links aren't in the feed, so deals
// link to the DealNews page.
func NewDealNews() Feed {
	return Feed{Label: "DealNews", URL: "https://www.dealnews.com/?rss=1", Parse: func(_ context.Context, it *gofeed.Item) (deals.Deal, bool) {
		d := deals.Deal{ID: reDigits.FindString(it.GUID), Title: strings.TrimSpace(it.Title),
			Store: ext(it, "dealnews", "retailer"), Category: ext(it, "dealnews", "category")}
		if d.ID == "" {
			d.ID = reDigits.FindString(it.Link)
		}
		if ext(it, "dealnews", "dealType") == "sale" {
			return d, true // a store-wide sale ("Up to 70% off"): no single price or list price
		}
		d.Price = deals.ParseMoney(ext(it, "dealnews", "price"))
		if d.Price <= 0 {
			d.Price, d.ListPrice = deals.PricesFromTitle(d.Title)
		}
		if d.ListPrice == 0 {
			if d.ListPrice = deals.ListFromText(d.Price, d.Title, true); d.ListPrice == 0 {
				d.ListPrice = deals.ListFromText(d.Price, text(it.Description), false)
			}
		}
		return d, true
	}}
}

var reAtStore = regexp.MustCompile(`\s+at\s+([A-Z][\w.&' -]{1,30})\s*$`)

// NewBensBargains reads Ben's Bargains. Titles end in "$price at Store"; the post links
// straight to the store (through affiliate links, which are cleaned).
func NewBensBargains() Feed {
	return Feed{Label: "Ben's Bargains", URL: "https://bensbargains.com/rss/", Parse: func(ctx context.Context, it *gofeed.Item) (deals.Deal, bool) {
		d := deals.Deal{ID: reDigits.FindString(it.GUID), Title: strings.Join(strings.Fields(it.Title), " ")}
		if m := reAtStore.FindStringSubmatch(d.Title); m != nil {
			d.Store = strings.TrimSpace(m[1])
		}
		d.PageURL = deals.CleanURL(strings.TrimSuffix(it.Link, "#rss"))
		d.URL = storeLink(ctx, it.Description, "bensbargains.com")
		d.Price, d.ListPrice = deals.PricesFromTitle(d.Title)
		if d.ListPrice == 0 {
			d.ListPrice = deals.ListFromText(d.Price, d.Title, true)
		}
		return d, true
	}}
}

var reStorePrefix = regexp.MustCompile(`^\s*([^-]{2,30}?)\s+-\s+(.+)$`)

// NewDealCatcher reads DealCatcher. Titles are "Store - product $price"; the feed has no
// store links, so deals link to the DealCatcher page.
func NewDealCatcher() Feed {
	return Feed{Label: "DealCatcher", URL: "https://www.dealcatcher.com/rss", Parse: func(_ context.Context, it *gofeed.Item) (deals.Deal, bool) {
		d := deals.Deal{ID: reDigits.FindString(it.Link), Title: strings.TrimSpace(it.Title)}
		if m := reStorePrefix.FindStringSubmatch(d.Title); m != nil {
			d.Store, d.Title = m[1], m[2]
		}
		d.Price, d.ListPrice = deals.PricesFromTitle(d.Title)
		if d.ListPrice == 0 {
			d.ListPrice = deals.ListFromText(d.Price, d.Title, true)
		}
		return d, true
	}}
}

// New9to5Toys reads 9to5Toys' deal posts. The first store link in the post is used (short
// affiliate links are resolved through their redirects); the store comes from its domain.
func New9to5Toys() Feed {
	return Feed{Label: "9to5Toys", URL: "https://9to5toys.com/feed/", Parse: func(ctx context.Context, it *gofeed.Item) (deals.Deal, bool) {
		isDeal := false
		for _, c := range it.Categories {
			if strings.EqualFold(c, "Deals") || strings.EqualFold(c, "Steals") {
				isDeal = true
			}
		}
		if !isDeal {
			return deals.Deal{}, false
		}
		d := deals.Deal{ID: reDigits.FindString(it.GUID), Title: html.UnescapeString(strings.TrimSpace(it.Title))}
		d.URL = storeLink(ctx, it.Description, "9to5toys.com", "9to5mac.com", "9to5google.com", "electrek.co")
		if u, err := url.Parse(d.URL); err == nil && d.URL != "" {
			d.Store = strings.TrimPrefix(u.Hostname(), "www.")
		}
		var titleList float64
		d.Price, titleList = deals.PricesFromTitle(d.Title)
		if d.ListPrice = regAfter(d.Price, d.Title+"\n"+text(it.Description)); d.ListPrice == 0 {
			d.ListPrice = titleList // only the title's own cues, never the post body's "$X off"
		}
		return d, true
	}}
}

var reRegAfter = regexp.MustCompile(`(?i)\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)\s*\(\s*reg\.?\s*\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)\s*\)`)

// regAfter is the list price from "$P (Reg. $Y)" where $P is the deal's own price; 0 if the
// post has none. 9to5Toys round-ups list several products, so any other "$X off" or
// "was $X" in the post may belong to a different product.
func regAfter(price float64, s string) float64 {
	if price <= 0 {
		return 0
	}
	for _, m := range reRegAfter.FindAllStringSubmatch(s, -1) {
		if deals.ParseMoney(m[1]) == price {
			if l := deals.ParseMoney(m[2]); l > price {
				return l
			}
		}
	}
	return 0
}

// storeLink is the first link in a post that leaves the deal site, cleaned of affiliate
// redirects. "" if there is none.
func storeLink(ctx context.Context, desc string, self ...string) string {
	for _, m := range reHref.FindAllStringSubmatch(html.UnescapeString(desc), -1) {
		u, err := url.Parse(m[1])
		if err != nil {
			continue
		}
		h := strings.ToLower(u.Hostname())
		skip := false
		for _, s := range self {
			if h == s || strings.HasSuffix(h, "."+s) {
				skip = true
			}
		}
		if skip {
			continue
		}
		return deals.CleanURL(Resolve(ctx, m[1]))
	}
	return ""
}

// Short affiliate links that hide the store URL until followed.
var shortHosts = []string{"link.amazon", "amzlinks.in", "amzn.to", "7tiv.net", "pxf.io", "howl.link", "bit.ly", "sjv.io"}

// Resolve follows a short affiliate link's redirects (Location headers only, at most 3 hops;
// the final store page is never loaded) and returns where it points. Other links, and links
// that fail to resolve, come back unchanged.
func Resolve(ctx context.Context, raw string) string {
	if v, ok := resolved.Load(raw); ok { // short links don't change: resolve each once
		return v.(string)
	}
	out := resolve(ctx, raw)
	if out != raw {
		resolved.Store(raw, out)
	}
	return out
}

var resolved sync.Map

func resolve(ctx context.Context, raw string) string {
	cur := raw
	for range 3 {
		u, err := url.Parse(cur)
		if err != nil || !isShort(u.Hostname()) {
			return cur
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cur, nil)
		if err != nil {
			return cur
		}
		req.Header.Set("User-Agent", UserAgent)
		resp, err := noFollow.Do(req)
		if err != nil {
			return cur
		}
		resp.Body.Close()
		loc := resp.Header.Get("Location")
		if resp.StatusCode/100 != 3 || loc == "" {
			return cur
		}
		next, err := u.Parse(loc)
		if err != nil {
			return cur
		}
		cur = next.String()
		if c := deals.CleanURL(cur); c != cur { // the destination is in a parameter now: done
			return c
		}
	}
	return cur
}

var noFollow = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func isShort(host string) bool {
	host = strings.ToLower(host)
	for _, s := range shortHosts {
		if host == s || strings.HasSuffix(host, "."+s) {
			return true
		}
	}
	return false
}
