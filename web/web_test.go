package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jun3yuh/scouty/deals"
	"github.com/jun3yuh/scouty/scout"
	"github.com/jun3yuh/scouty/store"
)

func setup(t *testing.T) (*Server, *httptest.Server) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg, err := scout.LoadConfig("../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := &scout.Scout{Cfg: cfg, Store: st, WatchPath: filepath.Join(dir, "watchlist.yaml"),
		WatchSeed: "../watchlist.default.yaml", EventsPath: "../events.yaml", PublicURL: "http://x"}
	w := New(s)
	srv := httptest.NewServer(w.Handler())
	t.Cleanup(srv.Close)
	return w, srv
}

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func get(t *testing.T, u string) (int, string) {
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func post(t *testing.T, u string, f url.Values, origin string) *http.Response {
	req, _ := http.NewRequest("POST", u, strings.NewReader(f.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := noRedirect().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestPages(t *testing.T) {
	w, srv := setup(t)
	if code, body := get(t, srv.URL+"/"); code != 200 || !strings.Contains(body, "No reports yet") {
		t.Errorf("empty: %d", code)
	}
	ssd := deals.Deal{Source: "Slickdeals", ID: "1", Title: "Samsung 990 Pro <script>alert(1)</script> SSD", Price: 110, ListPrice: 200,
		Low90: 120, Low90On: "Nov 29", Key: "samsung 990 pro ssd", Watch: "SSDs", Score: 70, URL: "https://www.amazon.com/dp/B0BHJJ9Y77", PageURL: "https://slickdeals.net/f/1"}
	drill := deals.Deal{Source: "Slickdeals", ID: "2", Title: "LG OLED TV", Price: 99, ListPrice: 1999, PctOff: 0.95, PriceError: true, Key: "lg oled tv", Score: 90, URL: "https://www.bestbuy.com/x", PageURL: "https://www.bestbuy.com/x"}
	rep := &store.Report{Started: time.Now(), Kind: "weekend", WatchHits: []deals.Deal{ssd}, Hot: []deals.Deal{drill},
		Sources: []store.SourceResult{{Name: "Slickdeals", OK: true, Count: 2}, {Name: "r/deals", Detail: "blocked (HTTP 403): needs a Reddit app key"}}}
	w.S.Store.SaveReport(rep, "Scouty: 1 watch hit, 1 hot deal")
	w.S.Store.AddWatchPrice("SSDs", 105, time.Now().Add(-time.Hour), "older SSD", "u")

	code, body := get(t, srv.URL+"/")
	for _, want := range []string{"Watch-list hits", "SSDs", "90-day low $105.00", "$110.00", "90-day low before this: <b>$120.00</b> on Nov 29",
		"Likely price error", "-95%", "r/deals is broken", "Not built", "Amazon deal pages", "&lt;script&gt;", `href="https://slickdeals.net/f/1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("report page missing %q", want)
		}
	}
	if code != 200 || strings.Contains(body, "<script>alert") {
		t.Errorf("code %d or unescaped title", code)
	}
	if code, _ := get(t, srv.URL+"/r/999"); code != 404 {
		t.Errorf("missing report: %d", code)
	}
	if code, body := get(t, srv.URL+"/history"); code != 200 || !strings.Contains(body, "1 watch hit, 1 hot deal") {
		t.Errorf("history: %d", code)
	}
	if code, body := get(t, srv.URL+"/events"); code != 200 || !strings.Contains(body, "Friday 18:00") || !strings.Contains(body, "Black Friday week") {
		t.Errorf("events: %d", code)
	}

	// Mute the TV deal: it disappears from the report.
	r := post(t, srv.URL+"/deal", url.Values{"action": {"mute"}, "key": {"lg oled tv"}, "title": {"LG OLED TV"}, "back": {"/r/1"}}, "")
	if r.StatusCode != 303 || !strings.HasPrefix(r.Header.Get("Location"), "/r/1?m=") {
		t.Errorf("mute redirect: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	if _, body := get(t, srv.URL+"/r/1"); strings.Contains(body, "LG OLED TV") {
		t.Error("muted deal still shown")
	}
	// Bought on a watch hit marks the watch item bought too.
	post(t, srv.URL+"/deal", url.Values{"action": {"bought"}, "key": {"samsung 990 pro ssd"}, "title": {"SSD"}, "price": {"110"}, "watch": {"SSDs"}, "back": {"//evil.example"}}, "")
	l, _ := w.S.Watch()
	for _, it := range l.Items {
		if it.Name == "SSDs" && !it.Bought {
			t.Error("watch item not marked bought")
		}
	}
	if _, body := get(t, srv.URL+"/watch"); !strings.Contains(body, "Bought for $110.00") || !strings.Contains(body, "Muted") {
		t.Error("watch page should list muted and bought deals")
	}
	// Unmute brings the TV back.
	post(t, srv.URL+"/watch", url.Values{"action": {"unhide"}, "key": {"lg oled tv"}}, "")
	if _, body := get(t, srv.URL+"/r/1"); !strings.Contains(body, "LG OLED TV") {
		t.Error("unmuted deal missing")
	}
}

func TestWatchEditing(t *testing.T) {
	w, srv := setup(t)
	n := func() int { l, _ := w.S.Watch(); return len(l.Items) }
	start := n()
	post(t, srv.URL+"/watch", url.Values{"action": {"add"}, "name": {"AirPods Pro"}, "keywords": {"airpods pro, airpods pro 2"}, "exclude": {"case"}, "min": {"100"}, "max": {"$180"}}, "")
	l, _ := w.S.Watch()
	if n() != start+1 {
		t.Fatalf("add: %d items", n())
	}
	a := l.Items[start]
	if a.Name != "AirPods Pro" || len(a.Keywords) != 2 || a.Exclude[0] != "case" || a.MinPrice != 100 || a.MaxPrice != 180 {
		t.Errorf("added: %+v", a)
	}
	if !a.Match(deals.Deal{Title: "Apple AirPods Pro 2 USB-C", Price: 169}) || a.Match(deals.Deal{Title: "AirPods Pro case", Price: 120}) {
		t.Error("added rule should work like Deals-Scraper's")
	}
	i := url.Values{"i": {"0"}}
	post(t, srv.URL+"/watch", url.Values{"i": i["i"], "action": {"mute"}}, "")
	post(t, srv.URL+"/watch", url.Values{"i": i["i"], "action": {"save"}, "name": {"RAM"}, "keywords": {"ddr5"}, "max": {"150"}}, "")
	l, _ = w.S.Watch()
	if it := l.Items[0]; it.Name != "RAM" || !it.Muted || it.MaxPrice != 150 || len(it.Exclude) != 0 {
		t.Errorf("save should keep mute: %+v", it)
	}
	r := post(t, srv.URL+"/watch", url.Values{"action": {"add"}, "name": {""}, "keywords": {""}}, "")
	if !strings.Contains(r.Header.Get("Location"), "keyword") || n() != start+1 {
		t.Error("empty add should be refused")
	}
	post(t, srv.URL+"/watch", url.Values{"i": i["i"], "action": {"delete"}}, "")
	if n() != start {
		t.Errorf("delete: %d", n())
	}
	b, _ := os.ReadFile(w.S.WatchPath)
	if !strings.HasPrefix(string(b), "# Scouty watch list") {
		t.Error("saved file should keep its header")
	}
	if r := post(t, srv.URL+"/watch", url.Values{"action": {"delete"}, "i": {"0"}}, "https://evil.example"); r.StatusCode != 403 || n() != start {
		t.Errorf("cross-site post: %d", r.StatusCode)
	}
}

func TestMergedDealOnPage(t *testing.T) {
	w, srv := setup(t)
	d := deals.Deal{Source: "Slickdeals", ID: "1", Title: "Ransom Notes Party Game", Price: 26, Key: "ransom notes party game", Score: 60,
		URL: "https://www.amazon.com/dp/B0ABCDEFGH", PageURL: "https://slickdeals.net/f/1",
		Sites: []string{"Slickdeals", "DealNews", "Ben's Bargains"}, Keys: []string{"ransom notes party game", "ransom notes the ridiculous word magnet party game"},
		Others: []deals.SiteLink{{Source: "DealNews", URL: "https://www.dealnews.com/2.html"}, {Source: "Ben's Bargains", URL: "https://bensbargains.com/bargain/x-3/"}}}
	w.S.Store.SaveReport(&store.Report{Started: time.Now(), Kind: "manual", Hot: []deals.Deal{d}}, "t")
	_, body := get(t, srv.URL+"/r/1")
	for _, want := range []string{"Also on 3 sites", `href="https://www.dealnews.com/2.html"`, ">Ben&#39;s Bargains<", `name="key" value="ransom notes the ridiculous word magnet party game"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	post(t, srv.URL+"/deal", url.Values{"action": {"mute"}, "key": d.Keys, "title": {d.Title}, "back": {"/r/1"}}, "")
	if h := w.S.Store.Hidden(); h[d.Keys[0]] != "muted" || h[d.Keys[1]] != "muted" {
		t.Errorf("every site's key should be muted: %v", h)
	}
	if _, body := get(t, srv.URL+"/watch"); strings.Count(body, "Ransom Notes Party Game") != 1 {
		t.Error("a merged mute should be listed once")
	}
	post(t, srv.URL+"/watch", url.Values{"action": {"unhide"}, "key": {d.Keys[1]}}, "")
	if len(w.S.Store.Hidden()) != 0 {
		t.Errorf("unmute should clear every site's key: %v", w.S.Store.Hidden())
	}
}

func TestStats(t *testing.T) {
	w, srv := setup(t)
	if code, body := get(t, srv.URL+"/api/stats"); code != 200 || !strings.Contains(body, `"last_run":"never"`) || !strings.Contains(body, `"deals":0`) {
		t.Errorf("empty stats: %d %s", code, body)
	}
	at := time.Date(2026, 12, 9, 20, 31, 0, 0, time.UTC) // 3:31 PM in New York
	rep := &store.Report{Started: at, Kind: "test", WatchHits: []deals.Deal{{ID: "1", Title: "a"}},
		Hot: []deals.Deal{{ID: "2", Title: "b"}, {ID: "3", Title: "c"}}}
	w.S.Store.SaveReport(rep, "x")
	code, body := get(t, srv.URL+"/api/stats")
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil {
		t.Fatalf("stats: %d %v %s", code, err, body)
	}
	want := map[string]any{"report": 1.0, "last_run": "Wed 3:31 PM", "deals": 3.0, "watch_hits": 1.0, "hot": 2.0}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %v want %v", k, got[k], v)
		}
	}
}
