package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jun3yuh/scouty/deals"
)

func open(t *testing.T) *Store {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestPriceHistory(t *testing.T) {
	s := open(t)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	s.AddPrice("ssd", 80, now.Add(-100*24*time.Hour), "old", "x") // outside 90 days
	s.AddPrice("ssd", 95, now.Add(-30*24*time.Hour), "a", "x")
	s.AddPrice("ssd", 90, now.Add(-10*24*time.Hour), "b", "x")
	s.AddPrice("ssd", 50, now, "this run", "x") // same moment as the run: not "before"
	if p, on := s.Low90("ssd", now); p != 90 || on != "Nov 29" {
		t.Errorf("low90 = %v %q", p, on)
	}
	if p, _ := s.Low90("none", now); p != 0 {
		t.Errorf("unknown key: %v", p)
	}
	s.AddWatchPrice("RAM", 120, now.Add(-time.Hour), "kit a", "u")
	s.AddWatchPrice("RAM", 99, now.Add(-2*time.Hour), "kit b", "u")
	if w, ok := s.WatchLow90("RAM", now); !ok || w.Price != 99 || w.Title != "kit b" {
		t.Errorf("watch low: %+v %v", w, ok)
	}
}

func TestReportsMutesStatus(t *testing.T) {
	s := open(t)
	if s.LatestID() != 0 {
		t.Fatal("empty db should have no reports")
	}
	r := &Report{Started: time.Now(), Kind: "manual", Hot: []deals.Deal{{Title: "x", Score: 50}}}
	if err := s.SaveReport(r, "t"); err != nil || r.ID == 0 {
		t.Fatal(err, r.ID)
	}
	got, err := s.Report(s.LatestID())
	if err != nil || got.ID != r.ID || len(got.Hot) != 1 {
		t.Errorf("report: %+v %v", got, err)
	}
	s.Mute("k1", "t1")
	s.Bought("k2", "t2", 10, "u", "RAM")
	if h := s.Hidden(); h["k1"] != "muted" || h["k2"] != "bought" {
		t.Errorf("hidden: %v", h)
	}
	s.Unmute("k1")
	if _, ok := s.Hidden()["k1"]; ok {
		t.Error("unmute")
	}
	now := time.Now()
	if p, _ := s.SetSourceStatus("eBay", true, "", now); p != -1 {
		t.Errorf("first: %d", p)
	}
	if p, _ := s.SetSourceStatus("eBay", false, "blocked", now); p != 1 {
		t.Errorf("ok->broken: %d", p)
	}
	if p, _ := s.SetSourceStatus("eBay", false, "blocked", now); p != 0 {
		t.Errorf("still broken: %d", p)
	}
	if s.Alerted("a", "instant") {
		t.Error("not alerted yet")
	}
	s.MarkAlerted("a", "instant", now)
	if !s.Alerted("a", "instant") || s.Alerted("a", "digest") {
		t.Error("alerted kinds")
	}
}
