// Package sources fetches deals from each site. Every source returns an error (never an
// empty list) when it is blocked or its page changed, so Scouty can alert by name.
package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jun3yuh/scouty/deals"
)

// Source is one site Scouty scouts.
type Source interface {
	Name() string
	Fetch(ctx context.Context) ([]deals.Deal, error)
}

// UserAgent is sent to deal sites (a normal browser string; Reddit's API gets its own).
const UserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

// Client is shared by all sources so connections are reused (juneserver's Pi-hole limits lookups).
var Client = &http.Client{Timeout: 25 * time.Second}

// ErrEmpty means the page loaded but held no deals: usually a layout change or a soft block.
var ErrEmpty = errors.New("no deals found on the page (layout changed or soft block)")

// get fetches a URL and turns blocks into short, readable errors.
func get(ctx context.Context, url string, hdr map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := Client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("timed out")
		}
		return nil, fmt.Errorf("could not connect: %w", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read failed: %w", err)
	}
	switch {
	case resp.StatusCode == 403 || resp.StatusCode == 401:
		return nil, fmt.Errorf("blocked (HTTP %d)", resp.StatusCode)
	case resp.StatusCode == 429:
		return nil, errors.New("rate limited (HTTP 429)")
	case resp.StatusCode >= 400:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
