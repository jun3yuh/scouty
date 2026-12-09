// Scouty: a weekend and sale-event deal scout for juneserver.
// Forked from Kramerbot (github.com/intothevoid/kramerbot); watch-list rules after Deals-Scraper.
//
//	scouty               serve the report page and run on schedule
//	scouty run [kind]    one run now (kind: manual or test), then exit
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the slim image has no zoneinfo

	"github.com/jun3yuh/scouty/scout"
	"github.com/jun3yuh/scouty/sources"
	"github.com/jun3yuh/scouty/store"
	"github.com/jun3yuh/scouty/web"
)

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	log.SetFlags(log.LstdFlags)
	cfg, err := scout.LoadConfig(env("CONFIG", "config.yaml"))
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	data := env("DATA", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		log.Fatalf("data folder: %v", err)
	}
	st, err := store.Open(filepath.Join(data, "scouty.db"))
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()

	sec := scout.Secrets(env("SECRETS", "/run/secrets/scouty.env"))
	s := &scout.Scout{
		Cfg: cfg, Store: st, Sources: buildSources(cfg, sec),
		Notify:     &scout.Notifier{URL: sec["NTFY_SCOUTY_URL"]},
		WatchPath:  filepath.Join(data, "watchlist.yaml"),
		WatchSeed:  env("WATCH_SEED", "watchlist.default.yaml"),
		EventsPath: env("EVENTS", "events.yaml"),
		PublicURL:  env("PUBLIC_URL", "http://127.0.0.1:"+env("PORT", "8106")),
	}
	if sec["NTFY_SCOUTY_URL"] == "" {
		log.Print("warning: ", scout.ErrNoRelay)
	}
	if _, err := s.Watch(); err != nil {
		log.Fatalf("watch list: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(os.Args) > 1 && os.Args[1] == "run" {
		kind := "manual"
		if len(os.Args) > 2 {
			kind = os.Args[2]
		}
		if kind != "manual" && kind != "test" {
			log.Fatalf("run kind must be manual or test")
		}
		rep, err := s.Run(ctx, kind)
		if rep != nil {
			fmt.Printf("report %d: %d watch hits, %d hot deals, %d skipped\n", rep.ID, len(rep.WatchHits), len(rep.Hot), rep.Skipped)
			for _, r := range rep.Sources {
				status := fmt.Sprintf("ok, %d deals", r.Count)
				if !r.OK {
					status = "BROKEN: " + r.Detail
				}
				fmt.Printf("  %-18s %s\n", r.Name, status)
			}
			fmt.Println("link:", s.ReportURL(rep.ID))
		}
		if err != nil {
			log.Fatalf("run: %v", err)
		}
		fmt.Println("digest sent")
		return
	}

	h := web.New(s).Handler()
	port := env("PORT", "8106")
	for _, host := range strings.Split(env("BIND_HOSTS", "127.0.0.1"), ",") {
		go serve(ctx, net.JoinHostPort(strings.TrimSpace(host), port), h)
	}
	log.Printf("Scouty up: %d sources, report page on port %s", len(s.Sources), port)
	s.Loop(ctx)
}

// serve binds one address, retrying every 30s if it isn't there yet (Tailscale can come up late).
func serve(ctx context.Context, addr string, h http.Handler) {
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			log.Printf("listening on %s", addr)
			srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
			go func() { <-ctx.Done(); srv.Close() }()
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("%s: %v", addr, err)
			}
			if ctx.Err() != nil {
				return
			}
		} else {
			log.Printf("can't listen on %s yet: %v (retrying in 30s)", addr, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func buildSources(cfg scout.Config, sec map[string]string) []sources.Source {
	var out []sources.Source
	if cfg.Sources.Slickdeals {
		out = append(out, sources.Slickdeals{ThreadDelay: 700 * time.Millisecond})
	}
	if cfg.Sources.DealNews {
		out = append(out, sources.NewDealNews())
	}
	if cfg.Sources.BensBargains {
		out = append(out, sources.NewBensBargains())
	}
	if cfg.Sources.DealCatcher {
		out = append(out, sources.NewDealCatcher())
	}
	if cfg.Sources.NineToFive {
		out = append(out, sources.New9to5Toys())
	}
	var auth *sources.RedditAuth
	if sec["REDDIT_CLIENT_ID"] != "" && sec["REDDIT_CLIENT_SECRET"] != "" {
		auth = &sources.RedditAuth{ID: sec["REDDIT_CLIENT_ID"], Secret: sec["REDDIT_CLIENT_SECRET"]}
	}
	for _, sub := range cfg.Sources.Reddit {
		out = append(out, sources.Reddit{Sub: sub, Auth: auth})
	}
	if cfg.Sources.Ebay {
		out = append(out, sources.Ebay{})
	}
	return out
}
