// Package web serves Scouty's report page: watch-list hits, hot deals, past reports,
// the watch-list editor (with mute / bought) and the event calendar.
package web

import (
	"encoding/json"
	"context"
	"embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jun3yuh/scouty/deals"
	"github.com/jun3yuh/scouty/scout"
	"github.com/jun3yuh/scouty/store"
)

//go:embed templates/*.html
var tmplFS embed.FS

type Server struct {
	S      *scout.Scout
	tmpl   *template.Template
	watchM sync.Mutex
}

func New(s *scout.Scout) *Server {
	funcs := template.FuncMap{
		"money": func(f float64) string {
			if f <= 0 {
				return ""
			}
			return "$" + strconv.FormatFloat(f, 'f', 2, 64)
		},
		"pct":    func(f float64) int { return int(f*100 + 0.5) },
		"anchor": scout.Anchor,
		"when": func(t time.Time) string {
			return t.In(s.Cfg.Loc()).Format("Mon Jan 2, 3:04 PM")
		},
		"join": strings.Join,
		"dict2": func(d deals.Deal, back string) map[string]any { return map[string]any{"D": d, "Back": back} },
	}
	return &Server{S: s, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(tmplFS, "templates/*.html"))}
}

func (w *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", w.latest)
	m.HandleFunc("GET /r/{id}", w.report)
	m.HandleFunc("GET /history", w.history)
	m.HandleFunc("GET /watch", w.watchPage)
	m.HandleFunc("POST /watch", w.watchPost)
	m.HandleFunc("POST /deal", w.dealPost)
	m.HandleFunc("GET /events", w.events)
	m.HandleFunc("POST /run", w.runNow)
	m.HandleFunc("GET /api/stats", w.stats)
	m.HandleFunc("GET /healthz", func(rw http.ResponseWriter, _ *http.Request) { fmt.Fprint(rw, "ok") })
	return sameOrigin(m)
}

// sameOrigin refuses form posts coming from other sites.
func sameOrigin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					http.Error(rw, "cross-site request refused", http.StatusForbidden)
					return
				}
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(rw, "cross-site request refused", http.StatusForbidden)
				return
			}
		}
		rw.Header().Set("X-Frame-Options", "DENY")
		rw.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(rw, r)
	})
}

func (w *Server) render(rw http.ResponseWriter, name string, data map[string]any) {
	data["Running"] = w.S.Running()
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := w.tmpl.ExecuteTemplate(rw, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

func (w *Server) latest(rw http.ResponseWriter, r *http.Request) {
	id := w.S.Store.LatestID()
	if id == 0 {
		w.render(rw, "empty.html", map[string]any{"Title": "Scouty", "Flash": r.URL.Query().Get("m")})
		return
	}
	w.showReport(rw, r, id)
}

// stats is a small JSON summary of the latest run, for the Homepage tile: when it ran and
// how many deals it kept (watch-list hits + hot deals).
func (w *Server) stats(rw http.ResponseWriter, r *http.Request) {
	out := map[string]any{"report": 0, "last_run": "never", "deals": 0, "watch_hits": 0, "hot": 0}
	if id := w.S.Store.LatestID(); id > 0 {
		if rep, err := w.S.Store.Report(id); err == nil {
			out["report"] = rep.ID
			out["last_run"] = rep.Started.In(w.S.Cfg.Loc()).Format("Mon 3:04 PM")
			out["deals"] = len(rep.WatchHits) + len(rep.Hot)
			out["watch_hits"] = len(rep.WatchHits)
			out["hot"] = len(rep.Hot)
		}
	}
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(rw).Encode(out)
}

func (w *Server) report(rw http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	w.showReport(rw, r, id)
}

// WatchGroup is one watch-list item's hits on the report, with its 90-day low.
type WatchGroup struct {
	Name  string
	Low   store.WatchLow
	Hits  []deals.Deal
	HasLo bool
}

func (w *Server) showReport(rw http.ResponseWriter, r *http.Request, id int64) {
	rep, err := w.S.Store.Report(id)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	hidden := w.S.Store.Hidden()
	isHidden := func(d deals.Deal) bool {
		for _, k := range d.AllKeys() {
			if hidden[k] != "" {
				return true
			}
		}
		return false
	}
	var groups []WatchGroup
	idx := map[string]int{}
	for _, d := range rep.WatchHits {
		if isHidden(d) {
			continue
		}
		i, ok := idx[d.Watch]
		if !ok {
			lo, has := w.S.Store.WatchLow90(d.Watch, time.Now())
			groups = append(groups, WatchGroup{Name: d.Watch, Low: lo, HasLo: has})
			i = len(groups) - 1
			idx[d.Watch] = i
		}
		groups[i].Hits = append(groups[i].Hits, d)
	}
	var hot []deals.Deal
	for _, d := range rep.Hot {
		if !isHidden(d) {
			hot = append(hot, d)
		}
	}
	w.render(rw, "report.html", map[string]any{
		"Title": "Scouty report", "R": rep, "Groups": groups, "Hot": hot,
		"NotBuilt": w.S.Cfg.NotBuilt, "Latest": w.S.Store.LatestID() == id,
		"Flash": r.URL.Query().Get("m"), "Back": r.URL.Path,
	})
}

func (w *Server) history(rw http.ResponseWriter, r *http.Request) {
	runs, err := w.S.Store.Runs(200)
	if err != nil {
		http.Error(rw, err.Error(), 500)
		return
	}
	w.render(rw, "history.html", map[string]any{"Title": "Past reports", "Runs": runs})
}

func (w *Server) events(rw http.ResponseWriter, r *http.Request) {
	cal, err := w.S.Calendar()
	now := time.Now().In(w.S.Cfg.Loc())
	w.render(rw, "events.html", map[string]any{
		"Title": "Sale events", "Events": cal.Upcoming(now), "Active": cal.Active(now), "Err": err,
		"Every": w.S.Cfg.EventEveryHours, "Weekend": w.S.Cfg.WeekendRuns, "TZ": w.S.Cfg.Timezone,
	})
}

func (w *Server) runNow(rw http.ResponseWriter, r *http.Request) {
	if w.S.Running() {
		http.Redirect(rw, r, "/?m="+url.QueryEscape("A run is already going."), http.StatusSeeOther)
		return
	}
	go func() {
		if _, err := w.S.Run(context.Background(), "manual"); err != nil {
			log.Printf("manual run: %v", err)
		}
	}()
	http.Redirect(rw, r, "/?m="+url.QueryEscape("Scouting now. Refresh in a minute or two."), http.StatusSeeOther)
}

// WatchRow is a watch-list item on the editor page.
type WatchRow struct {
	deals.WatchItem
	I     int
	Low   store.WatchLow
	HasLo bool
}

func (w *Server) watchPage(rw http.ResponseWriter, r *http.Request) {
	l, err := w.S.Watch()
	rows := make([]WatchRow, len(l.Items))
	for i, it := range l.Items {
		lo, has := w.S.Store.WatchLow90(it.Name, time.Now())
		rows[i] = WatchRow{WatchItem: it, I: i, Low: lo, HasLo: has}
	}
	w.render(rw, "watch.html", map[string]any{
		"Title": "Watch list", "Rows": rows, "Err": err, "Hidden": w.S.Store.HiddenList(),
		"Flash": r.URL.Query().Get("m"),
	})
}

func (w *Server) watchPost(rw http.ResponseWriter, r *http.Request) {
	w.watchM.Lock()
	defer w.watchM.Unlock()
	l, err := w.S.Watch()
	if err != nil {
		http.Error(rw, "watch list file: "+err.Error(), 500)
		return
	}
	i, _ := strconv.Atoi(r.FormValue("i"))
	valid := i >= 0 && i < len(l.Items)
	msg := ""
	switch a := r.FormValue("action"); {
	case a == "add" || (a == "save" && valid):
		it := deals.WatchItem{
			Name:     strings.TrimSpace(r.FormValue("name")),
			Keywords: deals.SplitList(r.FormValue("keywords")),
			Exclude:  deals.SplitList(r.FormValue("exclude")),
			MinPrice: num(r.FormValue("min")), MaxPrice: num(r.FormValue("max")),
		}
		if it.Name == "" || len(it.Keywords) == 0 {
			msg = "Give it a name and at least one keyword."
			break
		}
		if a == "add" {
			l.Items = append(l.Items, it)
			msg = "Added " + it.Name + "."
		} else {
			it.Muted, it.Bought = l.Items[i].Muted, l.Items[i].Bought
			l.Items[i] = it
			msg = "Saved " + it.Name + "."
		}
	case a == "delete" && valid:
		msg = "Removed " + l.Items[i].Name + "."
		l.Items = append(l.Items[:i], l.Items[i+1:]...)
	case a == "mute" && valid:
		l.Items[i].Muted = !l.Items[i].Muted
	case a == "bought" && valid:
		l.Items[i].Bought = !l.Items[i].Bought
	case a == "unhide":
		w.S.Store.Unmute(r.FormValue("key"))
		msg = "Showing it again."
	default:
		msg = "That item changed; try again."
	}
	if strings.HasPrefix(msg, "Give") || strings.HasPrefix(msg, "That") || r.FormValue("action") == "unhide" {
		http.Redirect(rw, r, "/watch?m="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}
	if err := l.Save(w.S.WatchPath); err != nil {
		http.Error(rw, "saving watch list: "+err.Error(), 500)
		return
	}
	http.Redirect(rw, r, "/watch?m="+url.QueryEscape(msg), http.StatusSeeOther)
}

// dealPost mutes a product or marks it bought (and its watch-list item, if it hit one).
func (w *Server) dealPost(rw http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	keys, title := r.PostForm["key"], r.FormValue("title") // a merged deal sends every site's key
	back := r.FormValue("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/"
	}
	if len(keys) == 0 || keys[0] == "" {
		http.Redirect(rw, r, back, http.StatusSeeOther)
		return
	}
	msg := ""
	switch r.FormValue("action") {
	case "mute":
		for _, k := range keys {
			w.S.Store.Mute(k, title)
		}
		msg = "Muted. Undo on the Watch list page."
	case "bought":
		watch := r.FormValue("watch")
		for _, k := range keys {
			w.S.Store.Bought(k, title, num(r.FormValue("price")), r.FormValue("url"), watch)
		}
		msg = "Marked bought."
		if watch != "" {
			w.watchM.Lock()
			if l, err := w.S.Watch(); err == nil {
				for i := range l.Items {
					if l.Items[i].Name == watch {
						l.Items[i].Bought = true
						msg = "Marked bought; " + watch + " won't alert anymore."
					}
				}
				l.Save(w.S.WatchPath)
			}
			w.watchM.Unlock()
		}
	}
	http.Redirect(rw, r, back+"?m="+url.QueryEscape(msg), http.StatusSeeOther)
}

func num(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "$")), 64)
	if err != nil || f < 0 {
		return 0
	}
	return f
}
