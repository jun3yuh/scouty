package deals

import "strings"

// Category is one of Jay's hot-deal categories (config.yaml): a deal is in it when its
// title has one of the keyword phrases, or the source's own category contains a hint.
type Category struct {
	Name     string   `yaml:"name"`
	Keywords []string `yaml:"keywords"`
	Hints    []string `yaml:"source_hints"`
}

// Categorize returns the names of every category the deal falls in.
func Categorize(d Deal, cats []Category) []string {
	t := Tokens(d.Title)
	src := strings.ToLower(d.Category)
	var out []string
	for _, c := range cats {
		hit := false
		for _, k := range c.Keywords {
			if HasPhrase(t, k) {
				hit = true
				break
			}
		}
		for _, h := range c.Hints {
			if !hit && src != "" && strings.Contains(src, strings.ToLower(h)) {
				hit = true
			}
		}
		if hit {
			out = append(out, c.Name)
		}
	}
	return out
}
