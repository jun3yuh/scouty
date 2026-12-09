package scout

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Notifier posts ntfy-style messages to notify-relay, which delivers them to the Scouty
// Bark group. The URL comes from the secrets file and is never logged or shown.
type Notifier struct {
	URL    string
	Client *http.Client
}

// Alert is one phone notification.
type Alert struct {
	Title    string
	Body     string
	Click    string // opened when the alert is tapped
	Priority int    // 2 = quiet (Bark passive), 3 = normal, 4 = time-sensitive
	Tags     string // relay emoji tags, e.g. "mag"
}

var ErrNoRelay = errors.New("alerts are off: NTFY_SCOUTY_URL is not set in the secrets file")

func (n *Notifier) Send(a Alert) error {
	if n == nil || n.URL == "" {
		return ErrNoRelay
	}
	c := n.Client
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequest(http.MethodPost, n.URL, strings.NewReader(a.Body))
	if err != nil {
		return errors.New("relay URL in the secrets file is not valid")
	}
	req.Header.Set("Title", headerSafe(a.Title))
	if a.Click != "" {
		req.Header.Set("Click", a.Click)
	}
	if a.Priority > 0 {
		req.Header.Set("Priority", strconv.Itoa(a.Priority))
	}
	if a.Tags != "" {
		req.Header.Set("Tags", a.Tags)
	}
	resp, err := c.Do(req)
	if err != nil {
		return errors.New("notify-relay is not reachable") // the error text would contain the URL
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("notify-relay refused the alert (HTTP %d)", resp.StatusCode)
	}
	return nil
}

// headerSafe keeps titles to printable ASCII (HTTP headers), dropping anything else.
func headerSafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r < 127 {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// Secrets reads KEY=VALUE lines (comments and quotes allowed).
func Secrets(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}
