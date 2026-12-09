package scout

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jun3yuh/scouty/deals"
	"github.com/jun3yuh/scouty/sources"
	"github.com/jun3yuh/scouty/store"
)

type fakeSource struct {
	name  string
	deals []deals.Deal
	err   error
}

func (f *fakeSource) Name() string { return f.name }
func (f *fakeSource) Fetch(context.Context) ([]deals.Deal, error) {
	return f.deals, f.err
}

type relay struct {
	mu   sync.Mutex
	got  []Alert
	srv  *httptest.Server
	fail bool
}

func newRelay(t *testing.T) *relay {
	r := &relay{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.fail {
			http.Error(w, "no", 502)
			return
		}
		r.got = append(r.got, Alert{Title: q.Header.Get("Title"), Body: string(b), Click: q.Header.Get("Click"), Tags: q.Header.Get("Tags"),
			Priority: map[string]int{"2": 2, "3": 3, "4": 4}[q.Header.Get("Priority")]})
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *relay) take() []Alert {
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.got
	r.got = nil
	return g
}

const testConfig = `
timezone: America/New_York
weekend_runs: [{day: Friday, time: "18:00"}, {day: Saturday, time: "09:00"}]
event_every_hours: 3
quiet_hours: "22:00-08:00"
categories:
  - {name: PC parts, keywords: [ssd, ddr5, ram], source_hints: [computer]}
  - {name: Tools, keywords: [drill], source_hints: [tools]}
`

const testWatch = `items:
  - {name: SSDs, keywords: [ssd, nvme], exclude: [enclosure], min_price: 0, max_price: 200}
`

const testEvents = `events:
  - {name: Black Friday week, start: "2026-11-23", end: "2026-11-29"}
  - {name: After-Christmas sales, start: "2026-12-26", end: "2027-01-02"}
`

func setup(t *testing.T, now time.Time) (*Scout, *relay, *fakeSource, *fakeSource) {
	dir := t.TempDir()
	write := func(n, s string) string {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	cfg := write("config.yaml", testConfig)
	c, err := LoadConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := newRelay(t)
	good := &fakeSource{name: "Slickdeals", deals: []deals.Deal{
		{Source: "Slickdeals", ID: "1", Title: "Samsung 990 Pro 2TB NVMe SSD", Price: 120, ListPrice: 200, Votes: 40},
		{Source: "Slickdeals", ID: "2", Title: "DeWalt drill kit", Price: 99, ListPrice: 179, Votes: 30, Category: "Tools"},
		{Source: "Slickdeals", ID: "3", Title: "Walgreens photo prints", Price: 0.12, Votes: 50},          // no category
		{Source: "Slickdeals", ID: "4", Title: "Old SSD deal", Price: 50, Expired: true},                   // expired
		{Source: "Slickdeals", ID: "5", Title: "LG 65in OLED TV price error", Price: 99, ListPrice: 1999}, // no category, but…
	}}
	bad := &fakeSource{name: "r/buildapcsales", err: errors.New("blocked (HTTP 403): needs a Reddit app key (see README)")}
	s := &Scout{Cfg: c, Store: st, Sources: []sources.Source{good, bad}, Notify: &Notifier{URL: r.srv.URL + "/topic"},
		WatchPath: filepath.Join(dir, "watchlist.yaml"), WatchSeed: write("seed.yaml", testWatch),
		EventsPath: write("events.yaml", testEvents), PublicURL: "http://scouty.test:8106", Now: func() time.Time { return now }}
	return s, r, good, bad
}

func TestRunWeekend(t *testing.T) {
	now := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC) // Friday 18:00 New York
	s, r, good, bad := setup(t, now)
	s.Now = func() time.Time { return now } // follows the test's clock below
	rep, err := s.Run(context.Background(), "weekend")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.WatchHits) != 1 || rep.WatchHits[0].Watch != "SSDs" {
		t.Errorf("watch hits: %+v", rep.WatchHits)
	}
	if len(rep.Hot) != 1 || rep.Hot[0].Title != "DeWalt drill kit" {
		t.Errorf("hot: %+v", rep.Hot)
	}
	if _, err := os.Stat(s.WatchPath); err != nil {
		t.Errorf("watch list should be created from the seed: %v", err)
	}
	alerts := r.take()
	// one source-broken alert + one digest; no instant alerts outside events
	if len(alerts) != 2 || !strings.Contains(alerts[0].Title, "r/buildapcsales is broken") {
		t.Fatalf("alerts: %+v", alerts)
	}
	dg := alerts[1]
	if dg.Click != "http://scouty.test:8106/r/1" || !strings.Contains(dg.Title, "1 watch hit, 1 hot deal") ||
		!strings.Contains(dg.Body, "Watch SSDs: Samsung") || !strings.Contains(dg.Body, "Broken: r/buildapcsales") || dg.Priority != 3 {
		t.Errorf("digest: %+v", dg)
	}

	// Second run, a week later: the source is still broken (no repeat alert), SSD is cheaper
	// (90-day low), and the drill costs more than last time (a fake sale sinks).
	now = now.Add(7 * 24 * time.Hour)
	good.deals[0].Price = 110
	good.deals[1].Price, good.deals[1].Title = 129, "DeWalt drill kit 30% off"
	rep, _ = s.Run(context.Background(), "weekend")
	alerts = r.take()
	if len(alerts) != 1 {
		t.Fatalf("broken source should alert once: %+v", alerts)
	}
	if w := rep.WatchHits[0]; !w.Lowest90 || w.Low90 != 120 || w.New {
		t.Errorf("history: %+v", w)
	}
	if len(rep.Hot) != 0 && !rep.Hot[0].FakeSale {
		t.Errorf("drill at a higher price should be a fake sale: %+v", rep.Hot)
	}
	if lw, ok := s.Store.WatchLow90("SSDs", now); !ok || lw.Price != 110 {
		t.Errorf("watch low: %+v", lw)
	}

	// Source recovers: one "works again" alert.
	bad.err, bad.deals = nil, []deals.Deal{{Source: "r/buildapcsales", ID: "z", Title: "[Case] something", Price: 50}}
	s.Run(context.Background(), "weekend")
	alerts = r.take()
	if len(alerts) != 2 || !strings.Contains(alerts[0].Title, "works again") {
		t.Errorf("recovery: %+v", alerts)
	}

	// Muting the SSD hides it.
	s.Store.Mute(deals.ProductKey("Samsung 990 Pro 2TB NVMe SSD"), "ssd")
	rep, _ = s.Run(context.Background(), "weekend")
	r.take()
	if len(rep.WatchHits) != 0 || rep.Muted != 1 {
		t.Errorf("muted: hits %d muted %d", len(rep.WatchHits), rep.Muted)
	}
}

func TestRunEventInstantAlerts(t *testing.T) {
	now := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC) // Black Friday, 03:00 New York (quiet hours)
	s, r, _, _ := setup(t, now)
	rep, err := s.Run(context.Background(), "event")
	if err != nil || rep.Event != "Black Friday week" {
		t.Fatal(err, rep)
	}
	alerts := r.take()
	var instant, digest []Alert
	for _, a := range alerts {
		if a.Priority == 4 {
			instant = append(instant, a)
		} else if strings.HasPrefix(a.Title, "Scouty (Black Friday week)") {
			digest = append(digest, a)
		}
	}
	if len(instant) != 1 || !strings.Contains(instant[0].Title, "SSDs") || !strings.HasPrefix(instant[0].Click, "http://scouty.test:8106/r/1#d-") {
		t.Errorf("instant: %+v", instant)
	}
	if len(digest) != 1 || digest[0].Priority != 2 {
		t.Errorf("night digest should be quiet: %+v", digest)
	}
	s.Run(context.Background(), "event")
	for _, a := range r.take() {
		if a.Priority == 4 {
			t.Errorf("instant alert repeated: %+v", a)
		}
	}
}

func TestTestRunSendsOneDigest(t *testing.T) {
	s, r, _, _ := setup(t, time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC))
	if _, err := s.Run(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	a := r.take()
	if len(a) != 1 || !strings.HasPrefix(a[0].Title, "TEST Scouty") || a[0].Tags != "test_tube" {
		t.Errorf("test run: %+v", a)
	}
	// Test runs leave source health alone, so the first real run still alerts.
	s.Run(context.Background(), "weekend")
	if a := r.take(); len(a) != 2 {
		t.Errorf("first real run after test: %+v", a)
	}
}

func TestRelayDownKeepsReport(t *testing.T) {
	s, r, _, _ := setup(t, time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC))
	r.fail = true
	rep, err := s.Run(context.Background(), "manual")
	if err == nil || rep == nil || s.Store.LatestID() != rep.ID || strings.Contains(err.Error(), r.srv.URL) {
		t.Errorf("rep %v err %v", rep, err)
	}
	s.Notify.URL = ""
	if _, err := s.Run(context.Background(), "manual"); !errors.Is(err, ErrNoRelay) {
		t.Errorf("no relay: %v", err)
	}
}

func TestDue(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, ny) }
	s, _, _, _ := setup(t, time.Now())
	cal, _ := s.Calendar()

	cases := []struct {
		now  time.Time
		kind string
		ok   bool
	}{
		{at(2026, 12, 4, 17, 59), "", false},       // Friday just before 18:00
		{at(2026, 12, 4, 18, 0), "weekend", true},  // Friday 18:00
		{at(2026, 12, 4, 23, 30), "weekend", true}, // caught up within 6h
		{at(2026, 12, 5, 2, 0), "", false},         // too late for Friday's slot
		{at(2026, 12, 5, 9, 5), "weekend", true},   // Saturday 09:00
		{at(2026, 12, 6, 12, 0), "", false},        // Sunday
		{at(2026, 11, 27, 3, 0), "event", true},    // Black Friday week
	}
	for _, c := range cases {
		kind, _, ok := s.Due(c.now, cal)
		if kind != c.kind && c.ok || ok != c.ok {
			t.Errorf("%v: got %q %v want %q %v", c.now, kind, ok, c.kind, c.ok)
		}
	}
	// Once a slot ran, it doesn't run again.
	_, slot, _ := s.Due(at(2026, 12, 4, 18, 0), cal)
	s.Store.Set(slot, "done")
	if _, _, ok := s.Due(at(2026, 12, 4, 18, 30), cal); ok {
		t.Error("slot repeated")
	}
	// Events: every 3 hours.
	s.Store.Set("last_event_run", at(2026, 11, 27, 3, 0).UTC().Format(time.RFC3339))
	if _, _, ok := s.Due(at(2026, 11, 27, 5, 0), cal); ok {
		t.Error("event run after 2h")
	}
	if _, _, ok := s.Due(at(2026, 11, 27, 6, 0), cal); !ok {
		t.Error("event run after 3h")
	}
}

func TestCalendarAndConfigErrors(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "e.yaml")
	os.WriteFile(p, []byte("events:\n  - {name: X, start: 2027-07-20, end: 2027-07-01}\n"), 0o644)
	if _, err := LoadCalendar(p); err == nil {
		t.Error("end before start should fail")
	}
	os.WriteFile(p, []byte("weekend_runs: [{day: Fryday, time: '18:00'}]\n"), 0o644)
	if _, err := LoadConfig(p); err == nil {
		t.Error("bad day should fail")
	}
	// The real files in the repo must load.
	if _, err := LoadConfig("../config.yaml"); err != nil {
		t.Errorf("config.yaml: %v", err)
	}
	cal, err := LoadCalendar("../events.yaml")
	if err != nil || len(cal.Events) < 11 {
		t.Errorf("events.yaml: %v (%d events)", err, len(cal.Events))
	}
	if _, err := deals.LoadWatchList(filepath.Join(dir, "w.yaml"), "../watchlist.default.yaml"); err != nil {
		t.Errorf("watchlist.default.yaml: %v", err)
	}
}

func TestMergedAcrossSites(t *testing.T) {
	now := time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC) // Black Friday, daytime
	s, r, good, bad := setup(t, now)
	good.deals = []deals.Deal{{Source: "Slickdeals", ID: "1", Title: "Samsung 990 Pro 2TB NVMe SSD $120", Price: 120, ListPrice: 200, Votes: 5}}
	bad.err = nil
	bad.name = "DealNews"
	bad.deals = []deals.Deal{{Source: "DealNews", ID: "9", Title: "Samsung 990 Pro 2TB NVMe Internal SSD for $120", Price: 120, Store: "Amazon",
		PageURL: "https://www.dealnews.com/9.html", URL: "https://www.dealnews.com/9.html"}}
	rep, err := s.Run(context.Background(), "event")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.WatchHits) != 1 {
		t.Fatalf("one merged hit expected: %+v", rep.WatchHits)
	}
	h := rep.WatchHits[0]
	if len(h.Sites) != 2 || len(h.Others) != 1 || h.Others[0].Source != "DealNews" {
		t.Errorf("merged: %+v", h)
	}
	var instant []Alert
	for _, a := range r.take() {
		if a.Priority == 4 {
			instant = append(instant, a)
		}
	}
	if len(instant) != 1 || !strings.Contains(instant[0].Body, "[2 sites]") {
		t.Errorf("one instant alert naming 2 sites: %+v", instant)
	}
	// Next run DealNews has more votes and leads the group: still no second instant alert.
	bad.deals[0].Votes = 50
	s.Run(context.Background(), "event")
	for _, a := range r.take() {
		if a.Priority == 4 {
			t.Errorf("instant alert repeated after the lead site changed: %+v", a)
		}
	}
	// Muting by one site's key hides the merged deal.
	s.Store.Mute(deals.ProductKey("Samsung 990 Pro 2TB NVMe Internal SSD for $120"), "ssd")
	rep, _ = s.Run(context.Background(), "event")
	r.take()
	if len(rep.WatchHits) != 0 || rep.Muted != 1 {
		t.Errorf("muted merged deal: hits %d muted %d", len(rep.WatchHits), rep.Muted)
	}
}
