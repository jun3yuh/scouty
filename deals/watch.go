package deals

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// WatchItem is one watch-list rule, rebuilt from Deals-Scraper's config:
// Keywords (any phrase; every word of a phrase must be in the title),
// Exclude (any phrase in the title skips the deal) and a min/max price.
type WatchItem struct {
	Name     string   `yaml:"name"`
	Keywords []string `yaml:"keywords"`
	Exclude  []string `yaml:"exclude,omitempty"`
	MinPrice float64  `yaml:"min_price"`
	MaxPrice float64  `yaml:"max_price"` // 0 = no max
	Muted    bool     `yaml:"muted"`
	Bought   bool     `yaml:"bought"`
}

// Active is false when the item is muted or already bought.
func (w WatchItem) Active() bool { return !w.Muted && !w.Bought }

// Match applies the item's rules to a deal. A deal with no known price only matches
// when the item has no price limits.
func (w WatchItem) Match(d Deal) bool {
	t := Tokens(d.Title)
	hit := false
	for _, k := range w.Keywords {
		if HasPhrase(t, k) {
			hit = true
			break
		}
	}
	if !hit {
		return false
	}
	for _, x := range w.Exclude {
		if HasPhrase(t, x) {
			return false
		}
	}
	if d.Price <= 0 {
		return w.MinPrice <= 0 && w.MaxPrice <= 0
	}
	return d.Price >= w.MinPrice && (w.MaxPrice <= 0 || d.Price <= w.MaxPrice)
}

// WatchList is the watch-list file (data/watchlist.yaml).
type WatchList struct {
	Items []WatchItem `yaml:"items"`
}

// FirstMatch returns the first active item the deal hits.
func (l WatchList) FirstMatch(d Deal) (WatchItem, bool) {
	for _, w := range l.Items {
		if w.Active() && w.Match(d) {
			return w, true
		}
	}
	return WatchItem{}, false
}

// LoadWatchList reads the file; if it is missing, it is created from seed.
func LoadWatchList(path, seed string) (WatchList, error) {
	var l WatchList
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) && seed != "" {
		if b, err = os.ReadFile(seed); err == nil {
			err = os.WriteFile(path, b, 0o644)
		}
	}
	if err != nil {
		return l, err
	}
	return l, yaml.Unmarshal(b, &l)
}

// Save writes the list atomically, keeping a header comment for people editing it by hand.
func (l WatchList) Save(path string) error {
	for i := range l.Items {
		l.Items[i].Keywords = clean(l.Items[i].Keywords)
		l.Items[i].Exclude = clean(l.Items[i].Exclude)
	}
	b, err := yaml.Marshal(l)
	if err != nil {
		return err
	}
	b = append([]byte(WatchHeader), b...)
	tmp := filepath.Join(filepath.Dir(path), ".watchlist.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// WatchHeader explains the file format at the top of watchlist.yaml.
const WatchHeader = `# Scouty watch list. Edit here or on the Watch list page; both read this file.
# keywords:  any of these phrases; every word of a phrase must be in the deal title.
# exclude:   skip the deal if any of these phrases is in the title.
# min_price / max_price: dollars; max_price 0 = no limit.
# muted: true = ignore for now. bought: true = done, stop alerting.
`

// SplitList turns "a, b,c" into ["a","b","c"].
func SplitList(s string) []string { return clean(strings.Split(s, ",")) }

func clean(in []string) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
