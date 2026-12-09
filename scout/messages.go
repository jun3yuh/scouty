package scout

import (
	"fmt"
	"strings"

	"github.com/jun3yuh/scouty/deals"
	"github.com/jun3yuh/scouty/store"
)

// DigestTitle is the digest's alert title, also the report's title on the past-reports page.
func DigestTitle(r *store.Report, test bool) string {
	t := "Scouty"
	if test {
		t = "TEST Scouty"
	}
	if r.Event != "" {
		t += " (" + r.Event + ")"
	}
	return fmt.Sprintf("%s: %s, %s", t, plural(len(r.WatchHits), "watch hit"), plural(len(r.Hot), "hot deal"))
}

// Featured is what the digest lists: the top watch hits and top hot deals.
func Featured(r *store.Report, top int) []deals.Deal {
	var out []deals.Deal
	out = append(out, r.WatchHits[:min(top, len(r.WatchHits))]...)
	return append(out, r.Hot[:min(top, len(r.Hot))]...)
}

// DigestBody is the short text of the digest alert.
func DigestBody(r *store.Report, top int) string {
	var b strings.Builder
	for _, d := range r.WatchHits[:min(top, len(r.WatchHits))] {
		fmt.Fprintf(&b, "Watch %s: %s\n", d.Watch, line(d))
	}
	for _, d := range r.Hot[:min(top, len(r.Hot))] {
		fmt.Fprintf(&b, "Hot: %s\n", line(d))
	}
	if len(r.WatchHits)+len(r.Hot) == 0 {
		b.WriteString("Nothing worth your time this run.\n")
	}
	for _, s := range r.Sources {
		if !s.OK {
			fmt.Fprintf(&b, "Broken: %s (%s)\n", s.Name, short(s.Detail, 60))
		}
	}
	b.WriteString("Tap for the full report.")
	return b.String()
}

// InstantAlert is sent at once for a watch-list hit during a sale event.
func InstantAlert(d deals.Deal, click, event string) Alert {
	t := "Scouty: " + d.Watch
	if event != "" {
		t += " (" + event + ")"
	}
	tags := "tada"
	if d.PriceError {
		tags = "rotating_light"
	}
	return Alert{Title: t, Body: line(d) + "\n" + d.Source, Click: click + "#" + Anchor(d), Priority: 4, Tags: tags}
}

// Anchor is the deal's id on the report page.
func Anchor(d deals.Deal) string {
	r := strings.NewReplacer(":", "-", "/", "-", " ", "-")
	return "d-" + r.Replace(d.UID())
}

func line(d deals.Deal) string {
	s := short(d.Title, 70)
	if d.PriceError {
		s = "PRICE ERROR? " + s
	}
	if d.Price > 0 && !strings.Contains(d.Title, fmt.Sprintf("%.2f", d.Price)) {
		s += fmt.Sprintf(" $%.2f", d.Price)
	}
	switch {
	case d.Lowest90:
		s += " (90-day low)"
	case d.Low90 > 0:
		s += fmt.Sprintf(" (90-day low $%.2f, %s)", d.Low90, d.Low90On)
	}
	if d.PctOff >= 0.05 {
		s += fmt.Sprintf(" -%d%%", int(d.PctOff*100+0.5))
	}
	if len(d.Sites) > 1 {
		s += fmt.Sprintf(" [%d sites]", len(d.Sites))
	}
	return s
}

func short(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}
