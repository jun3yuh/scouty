package scout

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jun3yuh/scouty/deals"
	"github.com/jun3yuh/scouty/sources"
	"github.com/jun3yuh/scouty/store"
)

// Scout ties config, sources, storage and alerts together.
type Scout struct {
	Cfg        Config
	Store      *store.Store
	Sources    []sources.Source
	Notify     *Notifier
	WatchPath  string // data/watchlist.yaml (live)
	WatchSeed  string // watchlist.default.yaml, copied on first start
	EventsPath string // events.yaml
	PublicURL  string // report links in alerts, e.g. http://juneserver...:8106
	Now        func() time.Time

	mu      sync.Mutex
	running bool
}

var ErrBusy = errors.New("a run is already going")

func (s *Scout) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Running is true while a run is in progress.
func (s *Scout) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Watch loads the live watch list (creating it from the seed the first time).
func (s *Scout) Watch() (deals.WatchList, error) { return deals.LoadWatchList(s.WatchPath, s.WatchSeed) }

// Calendar loads the sale-event calendar.
func (s *Scout) Calendar() (Calendar, error) { return LoadCalendar(s.EventsPath) }

// Run scrapes every source, scores the deals, saves a report and sends alerts.
// kind is "weekend", "event", "manual" or "test". A test run sends one digest marked
// TEST and nothing else (no instant or source alerts, source health left as it was).
func (s *Scout) Run(ctx context.Context, kind string) (*store.Report, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.running = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.running = false; s.mu.Unlock() }()

	test := kind == "test"
	started := s.now()
	watch, err := s.Watch()
	if err != nil {
		return nil, fmt.Errorf("watch list: %w", err)
	}
	cal, err := s.Calendar()
	if err != nil {
		log.Printf("event calendar: %v (running without events)", err)
	}
	rep := &store.Report{Started: started, Kind: kind, Event: cal.Active(started.In(s.Cfg.Loc()))}

	// 1. Scrape. A broken source is reported (and alerted once), never fatal.
	var all []deals.Deal
	for _, src := range s.Sources {
		sctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		got, err := src.Fetch(sctx)
		cancel()
		res := store.SourceResult{Name: src.Name(), OK: err == nil, Count: len(got)}
		if err != nil {
			res.Detail = err.Error()
			log.Printf("source %s: %v", src.Name(), err)
		}
		rep.Sources = append(rep.Sources, res)
		all = append(all, got...)
		if !test {
			s.sourceHealth(res, started)
		}
	}

	// 2. Merge the same deal across sites, score, match, and sort into watch-list hits and hot deals.
	hidden := s.Store.Hidden()
	seen := map[string]bool{}
	var live []deals.Deal
	for _, d := range all {
		if !d.Expired && !seen[d.UID()] {
			seen[d.UID()] = true
			live = append(live, d)
		}
	}
	bestWatch := map[string]deals.Deal{}
	var hot []deals.Deal
	for _, d := range deals.Merge(live) {
		d.Key = deals.ProductKey(d.Title)
		if anyHidden(hidden, d.AllKeys()) {
			rep.Muted++
			continue
		}
		low, on := 0.0, ""
		for _, k := range d.AllKeys() { // lowest across every site's title for it
			if l, o := s.Store.Low90(k, started); l > 0 && (low == 0 || l < low) {
				low, on = l, o
			}
		}
		deals.Score(&d, low, s.Cfg.Rules)
		d.Low90On = on
		d.Cats = deals.Categorize(d, s.Cfg.Categories)
		d.New = !s.alerted(d, "digest")
		for _, k := range d.AllKeys() {
			if err := s.Store.AddPrice(k, d.Price, started, d.Title, d.Source); err != nil {
				log.Printf("price history: %v", err)
			}
		}
		if w, ok := watch.FirstMatch(d); ok {
			d.Watch = w.Name
			rep.WatchHits = append(rep.WatchHits, d)
			if b, ok := bestWatch[w.Name]; d.Price > 0 && (!ok || d.Price < b.Price) {
				bestWatch[w.Name] = d
			}
			continue
		}
		if len(d.Cats) > 0 && (d.Score >= s.Cfg.Rules.MinScore || d.PriceError) {
			hot = append(hot, d)
		} else {
			rep.Skipped++
		}
	}
	for name, d := range bestWatch {
		s.Store.AddWatchPrice(name, d.Price, started, d.Title, d.URL)
	}
	rank := func(l []deals.Deal) {
		sort.SliceStable(l, func(i, j int) bool {
			if l[i].PriceError != l[j].PriceError {
				return l[i].PriceError
			}
			return l[i].Score > l[j].Score
		})
	}
	rank(rep.WatchHits)
	rank(hot)
	if len(hot) > s.Cfg.ReportHot {
		rep.Skipped += len(hot) - s.Cfg.ReportHot
		hot = hot[:s.Cfg.ReportHot]
	}
	rep.Hot = hot

	// 3. Save the report, then alert.
	title := DigestTitle(rep, test)
	if err := s.Store.SaveReport(rep, title); err != nil {
		return nil, fmt.Errorf("saving report: %w", err)
	}
	click := s.ReportURL(rep.ID)
	if kind == "event" {
		for _, d := range rep.WatchHits {
			if s.alerted(d, "instant") {
				continue
			}
			if err := s.Notify.Send(InstantAlert(d, click, rep.Event)); err != nil {
				log.Printf("instant alert: %v", err)
				continue
			}
			s.markAlerted(d, "instant", started)
		}
	}
	a := Alert{Title: title, Body: DigestBody(rep, s.Cfg.DigestTop), Click: click, Priority: 3, Tags: "mag"}
	if test {
		a.Tags = "test_tube"
	} else if s.Cfg.IsQuiet(started) {
		a.Priority = 2 // overnight event runs: delivered silently
	}
	if err := s.Notify.Send(a); err != nil {
		log.Printf("digest: %v", err)
		return rep, fmt.Errorf("report %d saved, but the digest was not sent: %w", rep.ID, err)
	}
	for _, d := range Featured(rep, s.Cfg.DigestTop) {
		s.markAlerted(d, "digest", started)
	}
	return rep, nil
}

// alerted is true if any site's copy of a (merged) deal was already sent.
func (s *Scout) alerted(d deals.Deal, kind string) bool {
	for _, u := range d.AllUIDs() {
		if s.Store.Alerted(u, kind) {
			return true
		}
	}
	return false
}

func (s *Scout) markAlerted(d deals.Deal, kind string, at time.Time) {
	for _, u := range d.AllUIDs() {
		s.Store.MarkAlerted(u, kind, at)
	}
}

func anyHidden(hidden map[string]string, keys []string) bool {
	for _, k := range keys {
		if hidden[k] != "" {
			return true
		}
	}
	return false
}

func (s *Scout) ReportURL(id int64) string {
	return strings.TrimRight(s.PublicURL, "/") + fmt.Sprintf("/r/%d", id)
}

// sourceHealth alerts when a source breaks (including the first time it fails) and when it recovers.
func (s *Scout) sourceHealth(r store.SourceResult, at time.Time) {
	prev, err := s.Store.SetSourceStatus(r.Name, r.OK, r.Detail, at)
	if err != nil {
		log.Printf("source status: %v", err)
		return
	}
	var a Alert
	switch {
	case !r.OK && prev != 0:
		a = Alert{Title: "Scouty: " + r.Name + " is broken", Body: r.Name + ": " + r.Detail + "\nScouty keeps going with the other sources.", Priority: 3, Tags: "warning"}
	case r.OK && prev == 0:
		a = Alert{Title: "Scouty: " + r.Name + " works again", Body: fmt.Sprintf("%s is back (%d deals).", r.Name, r.Count), Priority: 3, Tags: "white_check_mark"}
	default:
		return
	}
	a.Click = strings.TrimRight(s.PublicURL, "/") + "/"
	if err := s.Notify.Send(a); err != nil {
		log.Printf("source alert: %v", err)
	}
}

// Due says whether a scheduled run should start now. During a sale event Scouty runs every
// event_every_hours; otherwise at each weekend slot (caught up within 6 hours if it was down).
func (s *Scout) Due(now time.Time, cal Calendar) (kind, slot string, ok bool) {
	local := now.In(s.Cfg.Loc())
	if cal.Active(local) != "" {
		last, _ := time.Parse(time.RFC3339, s.Store.Get("last_event_run"))
		every := time.Duration(s.Cfg.EventEveryHours) * time.Hour
		return "event", "", now.Sub(last) >= every-time.Minute
	}
	for _, sl := range s.Cfg.WeekendRuns {
		day, h, m, err := sl.parse()
		if err != nil {
			continue
		}
		back := (int(local.Weekday()) - int(day) + 7) % 7
		t := time.Date(local.Year(), local.Month(), local.Day()-back, h, m, 0, 0, s.Cfg.Loc())
		if t.After(local) {
			t = t.AddDate(0, 0, -7)
		}
		id := "slot:" + t.Format("2006-01-02T15:04")
		if local.Sub(t) < 6*time.Hour && s.Store.Get(id) == "" {
			return "weekend", id, true
		}
	}
	return "", "", false
}

// Loop checks the schedule every minute until ctx ends.
func (s *Scout) Loop(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		now := s.now()
		cal, err := s.Calendar()
		if err != nil {
			log.Printf("event calendar: %v", err)
		}
		if kind, slot, ok := s.Due(now, cal); ok {
			// Mark first so a failing run doesn't repeat every minute.
			if kind == "event" {
				s.Store.Set("last_event_run", now.UTC().Format(time.RFC3339))
			} else {
				s.Store.Set(slot, now.UTC().Format(time.RFC3339))
			}
			log.Printf("scheduled %s run", kind)
			if rep, err := s.Run(ctx, kind); err != nil {
				log.Printf("run: %v", err)
			} else {
				log.Printf("run done: report %d, %d watch hits, %d hot deals", rep.ID, len(rep.WatchHits), len(rep.Hot))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
