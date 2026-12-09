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
}

// UID is the deal's id across all sources.
func (d Deal) UID() string { return d.Source + ":" + d.ID }

var (
	reMoney   = regexp.MustCompile(`\$\s?([0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(\.[0-9]{1,2})?`)
	reListCue = regexp.MustCompile(`(?i)(?:was|reg\.?|regularly|msrp|list(?: price)?|orig(?:inal)?)\s*:?\s*\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)`)
	reParen   = regexp.MustCompile(`\(\s*\$\s?([0-9][0-9,]*(?:\.[0-9]{1,2})?)`)
	rePctOff  = regexp.MustCompile(`([0-9]{1,2})\s?%\s?off`)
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

// PricesFromTitle pulls the deal price (first $ amount) and, when the title names one,
// a higher list price ("was $X", "MSRP $X", or "$79 ($109 - 30)").
func PricesFromTitle(title string) (price, list float64) {
	m := reMoney.FindStringSubmatch(title)
	if m == nil {
		return 0, 0
	}
	price = ParseMoney(m[1] + m[2])
	if l := reListCue.FindStringSubmatch(title); l != nil {
		list = ParseMoney(l[1])
	} else if l := reParen.FindStringSubmatch(title); l != nil {
		list = ParseMoney(l[1])
	}
	if list <= price {
		list = 0
	}
	return price, list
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
}

// DefaultRules is used for anything config.yaml leaves out.
var DefaultRules = Rules{HotVotes: 25, PriceErrorPct: 0.70, PriceErrorMin: 40, FakeSaleMargin: 0.10, MinScore: 25}

// Score fills PctOff, Lowest90, FakeSale, PriceError and Score. low90 is the lowest price
// seen for d.Key in the 90 days before this run (0 = no history).
func Score(d *Deal, low90 float64, r Rules) {
	d.PctOff = 0
	if d.ListPrice > 0 && d.Price > 0 && d.ListPrice > d.Price {
		d.PctOff = (d.ListPrice - d.Price) / d.ListPrice
	}
	pct := math.Min(d.PctOff, 0.8) / 0.8 * 45 // real % off: up to 45 points

	votes := 0.0 // community votes: up to 30 points, full at HotVotes
	if d.Votes > 0 && r.HotVotes > 0 {
		votes = math.Min(float64(d.Votes)/float64(r.HotVotes), 1) * 30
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
	d.Score = max(0, min(100, s))
}
