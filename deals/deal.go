// Package deals holds Scouty's deal type and the rules applied to every deal:
// price parsing, watch-list matching, categories, scoring and price-error flags.
package deals

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Deal is one offer found by a source.
type Deal struct {
	Source    string    `json:"source"`     // "Slickdeals", "eBay", "r/buildapcsales"
	ID        string    `json:"id"`         // unique within the source
	Title     string    `json:"title"`
	URL       string    `json:"url"`        // cleaned store link (or the source page if the store link is hidden)
	PageURL   string    `json:"page_url"`   // discussion / listing page on the source
	Store     string    `json:"store"`
	Price     float64   `json:"price"`      // 0 = unknown
	ListPrice float64   `json:"list_price"` // 0 = unknown
	Votes     int       `json:"votes"`
	Category  string    `json:"category"` // the source's own category text
	Posted    time.Time `json:"posted"`
	Expired   bool      `json:"expired"`
	// EditorPick: posted by a deal site's editors (the RSS feeds), which have no votes.
	EditorPick bool `json:"editor_pick,omitempty"`

	// Filled in by Scouty.
	Key        string   `json:"key"`         // product key for price history
	Cats       []string `json:"cats"`        // Jay's categories it falls in
	PctOff     float64  `json:"pct_off"`     // real % off from list price, 0..1
	Low90      float64  `json:"low90"`       // lowest price seen in the 90 days before this run, 0 = never seen
	Low90On    string   `json:"low90_on"`    // date of that low
	Lowest90   bool     `json:"lowest90"`    // current price is the lowest in 90 days (with history)
	FakeSale   bool     `json:"fake_sale"`   // claims a discount but was cheaper recently
	PriceError bool     `json:"price_error"` // likely pricing mistake
	Score      int      `json:"score"`       // 0..100
	Watch      string   `json:"watch"`       // watch-list item it hit, if any
	New        bool     `json:"new"`         // not featured in a digest before

	// Set when the same deal was posted on several sites (see Merge).
	Sites  []string   `json:"sites,omitempty"`  // every source it came from, this one first
	Others []SiteLink `json:"others,omitempty"` // the other sites' pages for it
	UIDs   []string   `json:"uids,omitempty"`   // every merged deal's UID
	Keys   []string   `json:"keys,omitempty"`   // every merged deal's product key
}

// UID is the deal's id across all sources.
func (d Deal) UID() string { return d.Source + ":" + d.ID }

// SiteLink is another site's page for a merged deal.
type SiteLink struct {
	Source string `json:"source"`
	URL    string `json:"url"`
}

// AllUIDs is every UID the deal was merged from (just its own if it wasn't merged).
func (d Deal) AllUIDs() []string {
	if len(d.UIDs) > 0 {
		return d.UIDs
	}
	return []string{d.UID()}
}

// AllKeys is every product key the deal was merged from.
func (d Deal) AllKeys() []string {
	if len(d.Keys) > 0 {
		return d.Keys
	}
	return []string{d.Key}
}

var (
	reMoney   = regexp.MustCompile(`\$\s?([0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(\.[0-9]{1,2})?`)
	reListCue = regexp.MustCompile(`(?i)(?:was|reg\.?|regularly|msrp|list(?: price)?|orig(?:inal)?)\s*:?\s*\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)`)
	reParen   = regexp.MustCompile(`\(\s*\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)`)
	rePctOff  = regexp.MustCompile(`([0-9]{1,2})\s?%\s?off`)
	reOffNext = regexp.MustCompile(`(?i)^\s*off\b`)
	// An amount tied to a trade-in or credit, within 3 words and with no other $ amount,
	// comma, "+", "plus" or "and" between: "$250 off w/ trade", "$100 store credit", "$20 Best Buy rewards",
	// "$50 gift card". It is a trade-in value or credit, never what the item costs.
	// Or the word comes right before it, joined only by linking words ("as much as", "at
	// least", "up to", "of", "worth", "valued at", "a", "an", "bonus", "free"): "trade-in
	// credit up to $800", "gift card a $100 value". Not "for": "credit for a $799 iPhone".
	reTiedPrev = regexp.MustCompile(`(?i)\b(?:trade(?:-ins?)?|credit|gift\s?cards?|rewards?)(?:\s+(?:as\s+much\s+as|at\s+least|up\s+to|of|worth|valued\s+at|an?|bonus|free))*\s+$`)
	reNextStop = regexp.MustCompile(`(?i)\s(?:plus|and)\b`)
	reTiedNext = regexp.MustCompile(`(?i)^(?:\s+[^\s$,;+]+){0,3}?\s+(?:trade(?:-ins?)?|credit|gift\s?cards?|rewards?)\b`)
	reParenOff = regexp.MustCompile(`(?i)\(\s*\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)\s+off\b`)
	rePricePct = regexp.MustCompile(`(?i)^\s*(?:at\s+|\(\s*)([1-9][0-9]?)\s?%\s?off\b`)
)

// ParseMoney turns "$1,299.99" / "1299.99" into 1299.99 (0 if none).
func ParseMoney(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "$", ""), ",", ""))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0
	}
	return f
}

// PricesFromTitle pulls the deal price (first $ amount not followed by "off": "$100 off"
// is a discount, not a price) and, when the title names one, a higher list price:
// "was $X" / "MSRP $X", "$59 ($70 off)" (list = price + 70), "$63 at 37% off" or
// "$63 (37% off)" (list = price / 0.63), or "$79 ($109 - 30)". Amounts tied to a trade-in,
// store credit, a gift card or rewards are skipped too; with nothing left, there is no price.
func PricesFromTitle(title string) (price, list float64) {
	after := ""
	for _, m := range reMoney.FindAllStringSubmatchIndex(title, -1) {
		rest, next := title[m[1]:], title[m[1]:]
		if i := reNextStop.FindStringIndex(next); i != nil {
			next = next[:i[0]]
		}
		if !reOffNext.MatchString(rest) && !reTiedNext.MatchString(next) && !reTiedPrev.MatchString(title[:m[0]]) {
			price, after = ParseMoney(title[m[0]:m[1]]), title[m[1]:]
			break
		}
	}
	if price == 0 {
		return 0, 0
	}
	if l := reListCue.FindStringSubmatch(title); l != nil {
		list = ParseMoney(l[1])
	} else if l := reParenOff.FindStringSubmatch(title); l != nil {
		if off := ParseMoney(l[1]); off > 0 && off < price*20 {
			list = math.Round((price+off)*100) / 100
		}
	} else if l := rePricePct.FindStringSubmatch(after); l != nil {
		pct, _ := strconv.Atoi(l[1])
		list = math.Round(price/(1-float64(pct)/100)*100) / 100
	} else if l := reParen.FindStringSubmatch(title); l != nil {
		list = ParseMoney(l[1])
	}
	if list <= price {
		list = 0
	}
	return price, list
}

var (
	reDollarOff = regexp.MustCompile(`(?i)(?:\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)\s+off\b|\bsave\s+\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?))`)
	rePctOffN   = regexp.MustCompile(`(?i)\b([1-9][0-9]?)\s?%\s?off\b`)
	reUpTo      = regexp.MustCompile(`(?i)\bup\s+to\s+[0-9]{1,2}\s?%`)
)

// ListFromText works out a list price from deal text when a feed has no list price field:
// "was $X" / "MSRP $X", "$X off" / "save $X" (list = price + X), or, from a title only,
// "N% off" (list = price / (1 - N%)). 0 when it can't tell.
func ListFromText(price float64, text string, isTitle bool) float64 {
	if price <= 0 {
		return 0
	}
	if l := reListCue.FindStringSubmatch(text); l != nil {
		if v := ParseMoney(l[1]); v > price {
			return v
		}
	}
	if m := reDollarOff.FindStringSubmatch(text); m != nil {
		off := ParseMoney(m[1] + m[2])
		if off > 0 && off < price*20 {
			return math.Round((price+off)*100) / 100
		}
	}
	if isTitle && !reUpTo.MatchString(text) { // "up to 82% off" is a store-wide claim, not this price's discount
		if m := rePctOffN.FindStringSubmatch(text); m != nil {
			pct, _ := strconv.Atoi(m[1])
			return math.Round(price/(1-float64(pct)/100)*100) / 100
		}
	}
	return 0
}

// Tokens lowercases text and splits it into words (keeps "m.2", "ddr5", "4k", "c++").
func Tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '+' || r == '#')
	}) {
		w = strings.Trim(w, ".")
		if w != "" {
			out[w] = true
		}
	}
	return out
}

// HasPhrase is true when every word of phrase is a word of the title (so "ram" never matches "program").
func HasPhrase(tokens map[string]bool, phrase string) bool {
	words := Tokens(phrase)
	if len(words) == 0 {
		return false
	}
	for w := range words {
		if !tokens[w] {
			return false
		}
	}
	return true
}

var reKeyNoise = regexp.MustCompile(`(?i)\$\s?[0-9][0-9,.]*|[0-9]+\s?%\s?off|[0-9]+%|free (s&h|shipping|store pickup)|\bw/\b|\+|\b(ac|sd|fs|ymmv|deal|sale|new|only|shipped|s&h)\b`)

// ProductKey makes a stable key from a title for price history: prices, "% off" and
// shipping words are dropped, the first 8 words kept.
func ProductKey(title string) string {
	t := strings.ToLower(reKeyNoise.ReplaceAllString(title, " "))
	t = regexp.MustCompile(`\[[^\]]*\]`).ReplaceAllString(t, " ")
	words := strings.FieldsFunc(t, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.')
	})
	if len(words) > 8 {
		words = words[:8]
	}
	return strings.Join(words, " ")
}

var rePriceErrorWords = regexp.MustCompile(`(?i)price (error|mistake|glitch)|pricing (error|mistake)|\bglitch\b|\bPE\b`)

// Rules for scoring; the defaults come from config.yaml.
type Rules struct {
	HotVotes       int     `yaml:"hot_votes"`        // votes that count as fully hot (Kramerbot's "super deal": 25)
	PriceErrorPct  float64 `yaml:"price_error_pct"`  // % off (0..1) that looks like a mistake
	PriceErrorMin  float64 `yaml:"price_error_min"`  // ...on a list price of at least this
	FakeSaleMargin float64 `yaml:"fake_sale_margin"` // price this much above the 90-day low = not a real sale
	MinScore       int     `yaml:"min_score"`        // hot deals below this are left off the report
	SitePoints     int     `yaml:"site_points"`      // per extra site that posted the same deal (up to 2 extra)
	EditorVotes    int     `yaml:"editor_pick_votes"` // votes an editor-picked deal counts as having
}

// DefaultRules is used for anything config.yaml leaves out.
var DefaultRules = Rules{HotVotes: 25, PriceErrorPct: 0.70, PriceErrorMin: 40, FakeSaleMargin: 0.10, MinScore: 25, SitePoints: 8, EditorVotes: 10}

// Score fills PctOff, Lowest90, FakeSale, PriceError and Score. low90 is the lowest price
// seen for d.Key in the 90 days before this run (0 = no history).
func Score(d *Deal, low90 float64, r Rules) {
	d.PctOff = 0
	if d.ListPrice > 0 && d.Price > 0 && d.ListPrice > d.Price {
		d.PctOff = (d.ListPrice - d.Price) / d.ListPrice
	}
	pct := math.Min(d.PctOff, 0.8) / 0.8 * 45 // real % off: up to 45 points

	votes := 0.0 // community votes: up to 30 points, full at HotVotes
	v := d.Votes
	if d.EditorPick && v < r.EditorVotes { // editors vouched for it: like a modestly upvoted deal
		v = r.EditorVotes
	}
	if v > 0 && r.HotVotes > 0 {
		votes = math.Min(float64(v)/float64(r.HotVotes), 1) * 30
	}

	hist := 0.0 // price history: up to 25 points
	d.Low90, d.Lowest90, d.FakeSale = low90, false, false
	switch {
	case d.Price <= 0:
	case low90 <= 0:
		hist = 10 // never seen: neutral
	case d.Price <= low90+0.005:
		hist, d.Lowest90 = 25, true
	case d.Price > low90*(1+r.FakeSaleMargin):
		hist = -20
		d.FakeSale = d.PctOff >= 0.10 || rePctOff.MatchString(strings.ToLower(d.Title))
	default:
		hist = 5
	}

	d.PriceError = rePriceErrorWords.MatchString(d.Title) ||
		(d.PctOff >= r.PriceErrorPct && d.ListPrice >= r.PriceErrorMin)

	s := int(math.Round(pct + votes + hist))
	if d.PriceError {
		s += 10
	}
	if n := len(d.Sites) - 1; n > 0 { // posted on several sites: a sign it's a good deal
		s += min(n, 2) * r.SitePoints
	}
	d.Score = max(0, min(100, s))
}
