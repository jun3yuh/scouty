// Package scout runs Scouty: config, the sale-event calendar, the schedule, each run
// (scrape, score, report) and the alerts it sends through notify-relay.
package scout

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jun3yuh/scouty/deals"
)

// Config is config.yaml.
type Config struct {
	Timezone        string           `yaml:"timezone"`
	WeekendRuns     []Slot           `yaml:"weekend_runs"`
	EventEveryHours int              `yaml:"event_every_hours"`
	QuietHours      string           `yaml:"quiet_hours"` // "22:00-08:00": digests arrive silently
	Sources         SourceConfig     `yaml:"sources"`
	Rules           deals.Rules      `yaml:"rules"`
	ReportHot       int              `yaml:"report_hot_deals"`
	DigestTop       int              `yaml:"digest_top"`
	Categories      []deals.Category `yaml:"categories"`
	NotBuilt        []NotBuilt       `yaml:"not_built"`

	loc *time.Location
}

type SourceConfig struct {
	Slickdeals   bool     `yaml:"slickdeals"`
	DealNews     bool     `yaml:"dealnews"`
	BensBargains bool     `yaml:"bensbargains"`
	DealCatcher  bool     `yaml:"dealcatcher"`
	NineToFive   bool     `yaml:"9to5toys"`
	Ebay         bool     `yaml:"ebay"`
	Reddit       []string `yaml:"reddit"`
}

// NotBuilt is a source picked in the interview that Scouty can't scrape yet, shown on the page.
type NotBuilt struct {
	Name string `yaml:"name"`
	Why  string `yaml:"why"`
}

// Slot is a weekend run time, e.g. {day: Friday, time: "18:00"}.
type Slot struct {
	Day  string `yaml:"day"`
	Time string `yaml:"time"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.fill()
}

func (c *Config) fill() error {
	if c.Timezone == "" {
		c.Timezone = "America/New_York"
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return fmt.Errorf("timezone %q: %w", c.Timezone, err)
	}
	c.loc = loc
	if c.EventEveryHours <= 0 {
		c.EventEveryHours = 3
	}
	if c.ReportHot <= 0 {
		c.ReportHot = 30
	}
	if c.DigestTop <= 0 {
		c.DigestTop = 3
	}
	d := deals.DefaultRules
	if c.Rules.HotVotes == 0 {
		c.Rules.HotVotes = d.HotVotes
	}
	if c.Rules.PriceErrorPct == 0 {
		c.Rules.PriceErrorPct = d.PriceErrorPct
	}
	if c.Rules.PriceErrorMin == 0 {
		c.Rules.PriceErrorMin = d.PriceErrorMin
	}
	if c.Rules.FakeSaleMargin == 0 {
		c.Rules.FakeSaleMargin = d.FakeSaleMargin
	}
	if c.Rules.MinScore == 0 {
		c.Rules.MinScore = d.MinScore
	}
	if c.Rules.SitePoints == 0 {
		c.Rules.SitePoints = d.SitePoints
	}
	if c.Rules.EditorVotes == 0 {
		c.Rules.EditorVotes = d.EditorVotes
	}
	for _, s := range c.WeekendRuns {
		if _, _, _, err := s.parse(); err != nil {
			return err
		}
	}
	if _, _, ok := c.quiet(); c.QuietHours != "" && !ok {
		return fmt.Errorf("quiet_hours %q: want like 22:00-08:00", c.QuietHours)
	}
	return nil
}

// Loc is the configured timezone.
func (c Config) Loc() *time.Location {
	if c.loc == nil {
		return time.UTC
	}
	return c.loc
}

func (s Slot) parse() (time.Weekday, int, int, error) {
	var h, m int
	if _, err := fmt.Sscanf(s.Time, "%d:%d", &h, &m); err != nil || h > 23 || m > 59 {
		return 0, 0, 0, fmt.Errorf("weekend run time %q: want HH:MM", s.Time)
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(d.String(), s.Day) || strings.EqualFold(d.String()[:3], s.Day) {
			return d, h, m, nil
		}
	}
	return 0, 0, 0, fmt.Errorf("weekend run day %q: want a weekday name", s.Day)
}

// quiet returns the quiet window in minutes after midnight.
func (c Config) quiet() (from, to int, ok bool) {
	var h1, m1, h2, m2 int
	if _, err := fmt.Sscanf(c.QuietHours, "%d:%d-%d:%d", &h1, &m1, &h2, &m2); err != nil {
		return 0, 0, false
	}
	return h1*60 + m1, h2*60 + m2, true
}

// IsQuiet is true inside quiet hours (local time).
func (c Config) IsQuiet(t time.Time) bool {
	from, to, ok := c.quiet()
	if !ok {
		return false
	}
	t = t.In(c.Loc())
	m := t.Hour()*60 + t.Minute()
	if from <= to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

// Event is one sale event in events.yaml (dates inclusive, local time).
type Event struct {
	Name  string `yaml:"name"`
	Start string `yaml:"start"`
	End   string `yaml:"end"`
	Note  string `yaml:"note,omitempty"`
}

type Calendar struct {
	Events []Event `yaml:"events"`
}

func LoadCalendar(path string) (Calendar, error) {
	var c Calendar
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for _, e := range c.Events {
		s, err1 := time.Parse("2006-01-02", e.Start)
		en, err2 := time.Parse("2006-01-02", e.End)
		if err1 != nil || err2 != nil || en.Before(s) {
			return c, fmt.Errorf("%s: event %q needs start/end as YYYY-MM-DD, end on or after start", path, e.Name)
		}
	}
	return c, nil
}

// Active is the name of the event running on t's local date ("" if none; first listed wins).
func (c Calendar) Active(t time.Time) string {
	d := t.Format("2006-01-02")
	for _, e := range c.Events {
		if d >= e.Start && d <= e.End {
			return e.Name
		}
	}
	return ""
}

// Upcoming lists events that haven't ended yet, in file order.
func (c Calendar) Upcoming(t time.Time) []Event {
	d := t.Format("2006-01-02")
	var out []Event
	for _, e := range c.Events {
		if e.End >= d {
			out = append(out, e)
		}
	}
	return out
}
