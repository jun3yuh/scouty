// Package store keeps Scouty's SQLite data: reports, price history, mutes, purchases,
// alerts already sent and each source's health.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/jun3yuh/scouty/deals"
)

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS runs (id INTEGER PRIMARY KEY, started TEXT, kind TEXT, title TEXT, report TEXT);
CREATE TABLE IF NOT EXISTS prices (key TEXT, price REAL, seen TEXT, title TEXT, source TEXT);
CREATE INDEX IF NOT EXISTS prices_key ON prices(key, seen);
CREATE TABLE IF NOT EXISTS watch_prices (item TEXT, price REAL, seen TEXT, title TEXT, url TEXT);
CREATE INDEX IF NOT EXISTS watch_prices_item ON watch_prices(item, seen);
CREATE TABLE IF NOT EXISTS alerted (uid TEXT, kind TEXT, at TEXT, PRIMARY KEY (uid, kind));
CREATE TABLE IF NOT EXISTS muted (key TEXT PRIMARY KEY, title TEXT, at TEXT);
CREATE TABLE IF NOT EXISTS bought (key TEXT PRIMARY KEY, title TEXT, price REAL, url TEXT, watch TEXT, at TEXT);
CREATE TABLE IF NOT EXISTS source_status (name TEXT PRIMARY KEY, ok INTEGER, detail TEXT, since TEXT);
CREATE TABLE IF NOT EXISTS kv (k TEXT PRIMARY KEY, v TEXT);
`

const tf = time.RFC3339

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Report is one run's results, stored as JSON and shown on the report page.
type Report struct {
	ID        int64          `json:"id"`
	Started   time.Time      `json:"started"`
	Kind      string         `json:"kind"`  // weekend, event, manual, test
	Event     string         `json:"event"` // active sale event, if any
	WatchHits []deals.Deal   `json:"watch_hits"`
	Hot       []deals.Deal   `json:"hot"`
	Sources   []SourceResult `json:"sources"`
	Skipped   int            `json:"skipped"` // deals outside your categories or below the score floor
	Muted     int            `json:"muted"`
}

type SourceResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Count  int    `json:"count"`
	Detail string `json:"detail"`
}

// RunSummary is a row on the past-reports page.
type RunSummary struct {
	ID      int64
	Started time.Time
	Kind    string
	Title   string
}

func (s *Store) SaveReport(r *Report, title string) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`INSERT INTO runs(started, kind, title, report) VALUES(?,?,?,?)`, r.Started.UTC().Format(tf), r.Kind, title, string(b))
	if err != nil {
		return err
	}
	r.ID, err = res.LastInsertId()
	if err == nil { // store the id inside the JSON too
		b, _ = json.Marshal(r)
		_, err = s.db.Exec(`UPDATE runs SET report=? WHERE id=?`, string(b), r.ID)
	}
	return err
}

func (s *Store) Report(id int64) (*Report, error) {
	var b string
	if err := s.db.QueryRow(`SELECT report FROM runs WHERE id=?`, id).Scan(&b); err != nil {
		return nil, err
	}
	var r Report
	return &r, json.Unmarshal([]byte(b), &r)
}

// LatestID is 0 when there are no reports yet.
func (s *Store) LatestID() int64 {
	var id int64
	s.db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM runs`).Scan(&id)
	return id
}

func (s *Store) Runs(limit int) ([]RunSummary, error) {
	rows, err := s.db.Query(`SELECT id, started, kind, title FROM runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RunSummary
	for rows.Next() {
		var r RunSummary
		var st string
		if err := rows.Scan(&r.ID, &st, &r.Kind, &r.Title); err != nil {
			return nil, err
		}
		r.Started, _ = time.Parse(tf, st)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Low90 is the lowest price for key seen in the 90 days before `before` (0 if none), and its date.
func (s *Store) Low90(key string, before time.Time) (float64, string) {
	var p sql.NullFloat64
	var seen sql.NullString
	s.db.QueryRow(`SELECT price, seen FROM prices WHERE key=? AND price>0 AND seen>=? AND seen<? ORDER BY price ASC, seen DESC LIMIT 1`,
		key, before.Add(-90*24*time.Hour).UTC().Format(tf), before.UTC().Format(tf)).Scan(&p, &seen)
	return p.Float64, day(seen.String)
}

func (s *Store) AddPrice(key string, price float64, at time.Time, title, source string) error {
	if key == "" || price <= 0 {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO prices(key, price, seen, title, source) VALUES(?,?,?,?,?)`, key, price, at.UTC().Format(tf), title, source)
	return err
}

// WatchLow is the lowest price recorded for a watch-list item in 90 days, with title and date.
type WatchLow struct {
	Price float64
	Title string
	On    string
}

func (s *Store) AddWatchPrice(item string, price float64, at time.Time, title, url string) error {
	_, err := s.db.Exec(`INSERT INTO watch_prices(item, price, seen, title, url) VALUES(?,?,?,?,?)`, item, price, at.UTC().Format(tf), title, url)
	return err
}

func (s *Store) WatchLow90(item string, now time.Time) (WatchLow, bool) {
	var w WatchLow
	var seen string
	err := s.db.QueryRow(`SELECT price, title, seen FROM watch_prices WHERE item=? AND price>0 AND seen>=? ORDER BY price ASC LIMIT 1`,
		item, now.Add(-90*24*time.Hour).UTC().Format(tf)).Scan(&w.Price, &w.Title, &seen)
	w.On = day(seen)
	return w, err == nil
}

// Alerted / MarkAlerted track deals already sent, per kind ("instant", "digest").
func (s *Store) Alerted(uid, kind string) bool {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM alerted WHERE uid=? AND kind=?`, uid, kind).Scan(&n)
	return n > 0
}

func (s *Store) MarkAlerted(uid, kind string, at time.Time) {
	s.db.Exec(`INSERT OR REPLACE INTO alerted(uid, kind, at) VALUES(?,?,?)`, uid, kind, at.UTC().Format(tf))
}

// Mute hides a product (by product key) from future reports.
func (s *Store) Mute(key, title string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO muted(key, title, at) VALUES(?,?,?)`, key, title, time.Now().UTC().Format(tf))
	return err
}

// Unmute un-hides a product, along with the other sites' keys muted with it (same title).
func (s *Store) Unmute(key string) error {
	_, err := s.db.Exec(`DELETE FROM muted WHERE key=? OR title=(SELECT title FROM muted WHERE key=?)`, key, key)
	return err
}

// Bought records a purchase; the product stops showing up.
func (s *Store) Bought(key, title string, price float64, url, watch string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO bought(key, title, price, url, watch, at) VALUES(?,?,?,?,?,?)`,
		key, title, price, url, watch, time.Now().UTC().Format(tf))
	return err
}

// Hidden is every muted or bought product key.
func (s *Store) Hidden() map[string]string {
	out := map[string]string{}
	rows, err := s.db.Query(`SELECT key, 'muted' FROM muted UNION ALL SELECT key, 'bought' FROM bought`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, why string
		if rows.Scan(&k, &why) == nil {
			out[k] = why
		}
	}
	return out
}

// HiddenItem is a muted or bought product, for the watch-list page.
type HiddenItem struct {
	Key, Title, Why, At string
	Price               float64
}

func (s *Store) HiddenList() []HiddenItem {
	rows, err := s.db.Query(`SELECT key, title, 'muted', 0, at FROM muted UNION ALL SELECT key, title, 'bought', price, at FROM bought ORDER BY 5 DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []HiddenItem
	seen := map[string]bool{} // a merged deal is stored once per site's key: list it once
	for rows.Next() {
		var h HiddenItem
		if rows.Scan(&h.Key, &h.Title, &h.Why, &h.Price, &h.At) == nil && !seen[h.Why+"\x00"+h.Title] {
			seen[h.Why+"\x00"+h.Title] = true
			h.At = day(h.At)
			out = append(out, h)
		}
	}
	return out
}

// SetSourceStatus records a source's health and returns its previous state:
// prev = -1 never seen, 0 broken, 1 ok.
func (s *Store) SetSourceStatus(name string, ok bool, detail string, at time.Time) (prev int, err error) {
	var old int
	err = s.db.QueryRow(`SELECT ok FROM source_status WHERE name=?`, name).Scan(&old)
	prev = old
	if errors.Is(err, sql.ErrNoRows) {
		prev = -1
	} else if err != nil {
		return -1, err
	}
	if prev == b2i(ok) {
		_, err = s.db.Exec(`UPDATE source_status SET detail=? WHERE name=?`, detail, name)
	} else {
		_, err = s.db.Exec(`INSERT OR REPLACE INTO source_status(name, ok, detail, since) VALUES(?,?,?,?)`, name, b2i(ok), detail, at.UTC().Format(tf))
	}
	return prev, err
}

func (s *Store) Get(k string) string {
	var v string
	s.db.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v)
	return v
}

func (s *Store) Set(k, v string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO kv(k, v) VALUES(?,?)`, k, v)
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func day(ts string) string {
	if t, err := time.Parse(tf, ts); err == nil {
		return t.Format("Jan 2")
	}
	return ""
}
