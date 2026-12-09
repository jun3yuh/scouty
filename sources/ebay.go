package sources

import (
	"bytes"
	"context"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/jun3yuh/scouty/deals"
)

// Ebay reads eBay's Deals page (server-rendered tiles with price and was-price).
// eBay's search pages block bots (HTTP 403), so watch-list items are matched against
// these deals instead of searched for directly.
type Ebay struct{ URL string }

func (Ebay) Name() string { return "eBay" }

var reItm = regexp.MustCompile(`/itm/([0-9]{9,})`)

func (e Ebay) Fetch(ctx context.Context) ([]deals.Deal, error) {
	u := e.URL
	if u == "" {
		u = "https://www.ebay.com/deals"
	}
	body, err := get(ctx, u, nil)
	if err != nil {
		return nil, err
	}
	out := ParseEbayDeals(body)
	if len(out) == 0 {
		return nil, ErrEmpty
	}
	return out, nil
}

// ParseEbayDeals reads the deal tiles from an eBay Deals page.
func ParseEbayDeals(body []byte) []deals.Deal {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []deals.Deal
	doc.Find(".dne-itemtile").Each(func(_ int, t *goquery.Selection) {
		href, _ := t.Find("a[itemprop=url]").Attr("href")
		m := reItm.FindStringSubmatch(href)
		title, _ := t.Find(".dne-itemtile-title").Attr("title")
		if m == nil || seen[m[1]] || strings.TrimSpace(title) == "" {
			return
		}
		seen[m[1]] = true
		d := deals.Deal{Source: "eBay", ID: m[1], Title: strings.TrimSpace(title), Store: "eBay"}
		d.URL = deals.CleanURL(href)
		d.PageURL = d.URL
		d.Price = deals.ParseMoney(t.Find("[itemprop=price]").First().Text())
		if l := deals.ParseMoney(t.Find(".itemtile-price-strikethrough").First().Text()); l > d.Price {
			d.ListPrice = l
		}
		out = append(out, d)
	})
	return out
}
