package sources

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jun3yuh/scouty/deals"
	"github.com/mmcdole/gofeed"
)

// Slickdeals reads the Frontpage and Popular RSS feeds, then each thread page for the
// final price, list price, category, store and whether the deal has expired.
// Slickdeals hides store links behind its own click tracker (403 to bots), so a deal links
// to the plain store URL when the post spells one out, otherwise to the thread page.
type Slickdeals struct {
	Feeds       []string
	ThreadDelay time.Duration
}

// DefaultSlickdealsFeeds are the Frontpage and Popular deals.
var DefaultSlickdealsFeeds = []string{
	"https://slickdeals.net/newsearch.php?mode=frontpage&searcharea=deals&searchin=first&rss=1",
	"https://slickdeals.net/newsearch.php?mode=popdeals&searcharea=deals&searchin=first&rss=1",
}

func (s Slickdeals) Name() string { return "Slickdeals" }

var (
	reThumb     = regexp.MustCompile(`Thumb Score:\s*([+-]?[0-9]+)`)
	reThreadID  = regexp.MustCompile(`[0-9]{5,}`)
	rePlainURL  = regexp.MustCompile(`https?://[^\s<>"']+`)
	reFinalList = regexp.MustCompile(`"finalPrice":"([0-9.]*)","listPrice":"([0-9.]*)"`)
	reCategory  = regexp.MustCompile(`"category":"([^"]*)","isExpiredDeal":"(Yes|No)"`)
	reExitSite  = regexp.MustCompile(`data-product-exitwebsite="([^"]+)"`)
)

func (s Slickdeals) Fetch(ctx context.Context) ([]deals.Deal, error) {
	feeds := s.Feeds
	if len(feeds) == 0 {
		feeds = DefaultSlickdealsFeeds
	}
	seen := map[string]bool{}
	var out []deals.Deal
	var firstErr error
	for _, f := range feeds {
		body, err := get(ctx, f, nil)
		if err != nil {
			firstErr = err
			continue
		}
		feed, err := gofeed.NewParser().Parse(bytes.NewReader(body))
		if err != nil {
			firstErr = err
			continue
		}
		for _, it := range feed.Items {
			id := reThreadID.FindString(it.GUID)
			if id == "" {
				id = reThreadID.FindString(it.Link)
			}
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			d := deals.Deal{Source: s.Name(), ID: id, Title: strings.TrimSpace(it.Title)}
			d.PageURL = deals.CleanURL(it.Link)
			d.URL = d.PageURL
			if m := reThumb.FindStringSubmatch(it.Content); m != nil {
				d.Votes, _ = strconv.Atoi(strings.TrimPrefix(m[1], "+"))
			}
			if it.PublishedParsed != nil {
				d.Posted = *it.PublishedParsed
			}
			for _, u := range rePlainURL.FindAllString(it.Description, -1) {
				if !strings.Contains(u, "...") && !strings.Contains(u, "slickdeals.net") {
					d.URL = deals.CleanURL(strings.TrimRight(u, ".,);"))
					break
				}
			}
			d.Price, d.ListPrice = deals.PricesFromTitle(d.Title)
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, ErrEmpty
	}
	for i := range out {
		if ctx.Err() != nil {
			break
		}
		if page, err := get(ctx, out[i].PageURL, nil); err == nil {
			ApplySlickThread(&out[i], string(page))
		}
		pause(ctx, s.ThreadDelay)
	}
	return out, nil
}

// ApplySlickThread fills price, list price, category, store and expiry from a thread page.
func ApplySlickThread(d *deals.Deal, page string) {
	i := strings.Index(page, `"threadId":`+d.ID)
	if i < 0 {
		return
	}
	win := page[max(0, i-600):min(len(page), i+900)]
	if m := reFinalList.FindStringSubmatch(win); m != nil {
		if p := deals.ParseMoney(m[1]); p > 0 {
			d.Price = p
		}
		if l := deals.ParseMoney(m[2]); l > d.Price {
			d.ListPrice = l
		}
	}
	if m := reCategory.FindStringSubmatch(win); m != nil {
		d.Category, d.Expired = m[1], m[2] == "Yes"
	}
	if m := reExitSite.FindStringSubmatch(page); m != nil {
		d.Store = m[1]
	}
}
