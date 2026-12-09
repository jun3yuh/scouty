package deals

import (
	"math"
	"strings"
)

// Merge folds the same deal posted on several sites into one entry. Two deals from
// different sources are the same when their store links match, or when their titles share
// most of their words and their price and store agree. The entry keeps the best-informed
// deal (most votes, then has a list price, then source order) and lists every site in Sites.
func Merge(in []Deal) []Deal {
	n := len(in)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	words := make([]map[string]bool, n)
	for i, d := range in {
		words[i] = sigWords(d.Title)
		delete(words[i], storeName(d.Store)) // "... at Amazon" shouldn't count as a shared word
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if in[i].Source != in[j].Source && same(in[i], in[j], words[i], words[j]) {
				// never put two deals from one source in a group
				gi, gj := find(i), find(j)
				if gi != gj && !sharesSource(in, parent, find, gi, gj) {
					parent[gj] = gi
				}
			}
		}
	}
	groups := map[int][]int{}
	var order []int
	for i := range in {
		g := find(i)
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], i)
	}
	out := make([]Deal, 0, len(order))
	for _, g := range order {
		out = append(out, combine(in, groups[g]))
	}
	return out
}

func sharesSource(in []Deal, parent []int, find func(int) int, a, b int) bool {
	srcA := map[string]bool{}
	for i := range in {
		if find(i) == a {
			srcA[in[i].Source] = true
		}
	}
	for i := range in {
		if find(i) == b && srcA[in[i].Source] {
			return true
		}
	}
	return false
}

func combine(in []Deal, idx []int) Deal {
	if len(idx) == 1 {
		return in[idx[0]]
	}
	best := idx[0]
	for _, i := range idx[1:] {
		a, b := in[i], in[best]
		sameInfo := a.Votes == b.Votes && (a.ListPrice > 0) == (b.ListPrice > 0)
		if a.Votes > b.Votes || (a.Votes == b.Votes && a.ListPrice > 0 && b.ListPrice == 0) ||
			(sameInfo && len(a.Title) < len(b.Title)) { // a tie goes to the plainer, shorter title
			best = i
		}
	}
	d := in[best]
	d.Sites = []string{d.Source}
	d.UIDs = []string{d.UID()}
	d.Keys = nil
	keys := map[string]bool{}
	addKey := func(t string) {
		if k := ProductKey(t); k != "" && !keys[k] {
			keys[k] = true
			d.Keys = append(d.Keys, k)
		}
	}
	addKey(d.Title)
	for _, i := range idx {
		m := in[i]
		if i == best {
			continue
		}
		d.Sites = append(d.Sites, m.Source)
		d.UIDs = append(d.UIDs, m.UID())
		d.Others = append(d.Others, SiteLink{Source: m.Source, URL: m.PageURL})
		addKey(m.Title)
		if d.Price <= 0 && m.Price > 0 {
			d.Price = m.Price
		}
		if m.Votes > d.Votes {
			d.Votes = m.Votes
		}
		d.EditorPick = d.EditorPick || m.EditorPick
		if d.URL == d.PageURL && m.URL != "" && m.URL != m.PageURL {
			d.URL = m.URL // a real store link beats a deal-site page
		}
		if d.Store == "" {
			d.Store = m.Store
		}
		if d.Category == "" {
			d.Category = m.Category
		}
	}
	for _, i := range idx {
		if l := in[i].ListPrice; l > d.ListPrice && l > d.Price {
			d.ListPrice = l
		}
	}
	return d
}

func same(a, b Deal, wa, wb map[string]bool) bool {
	if a.URL != a.PageURL && b.URL != b.PageURL && a.URL != "" && a.URL == b.URL {
		return true
	}
	if sa, sb := storeName(a.Store), storeName(b.Store); sa != "" && sb != "" && sa != sb {
		return false
	}
	j := jaccard(wa, wb)
	switch {
	case a.Price > 0 && b.Price > 0:
		diff := math.Abs(a.Price - b.Price)
		if diff <= math.Max(a.Price, b.Price)*0.03 && j >= 0.5 {
			return true
		}
		// Chatty titles ("Stuff stockings with LEGO's Up-Scaled Santa…") vs short ones: same
		// price, and most of the shorter title's words are in the longer one.
		inter, small := overlap(wa, wb)
		return diff <= math.Max(a.Price, b.Price)*0.01 && inter >= 3 && float64(inter) >= 0.6*float64(small)
	default:
		return j >= 0.7
	}
}

func overlap(a, b map[string]bool) (inter, small int) {
	for w := range a {
		if b[w] {
			inter++
		}
	}
	return inter, min(len(a), len(b))
}

// storeName turns "Amazon", "amazon.com" and "www.Amazon.com" into "amazon".
func storeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "www.")
	if i := strings.IndexByte(s, '.'); i > 0 {
		s = s[:i]
	}
	return strings.ReplaceAll(s, " ", "")
}

var stopWords = map[string]bool{"for": true, "at": true, "the": true, "a": true, "an": true, "with": true, "and": true,
	"w": true, "free": true, "shipping": true, "s": true, "h": true, "+": true, "deal": true, "off": true, "sale": true,
	"prime": true, "on": true, "or": true, "in": true, "of": true, "to": true, "from": true, "only": true, "new": true,
	"get": true, "buy": true, "now": true, "price": true, "low": true, "lowest": true, "ever": true, "best": true}

// sigWords is a title's meaningful words: no stop words, prices or the store prefix.
func sigWords(title string) map[string]bool {
	t := reMoney.ReplaceAllString(title, " ")
	out := map[string]bool{}
	for w := range Tokens(t) {
		if !stopWords[w] && !strings.HasSuffix(w, "%") {
			out[w] = true
		}
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for w := range a {
		if b[w] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}
