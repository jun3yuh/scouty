package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jun3yuh/scouty/deals"
)

// Reddit reads a deal subreddit's newest posts. With a Reddit app key (REDDIT_CLIENT_ID and
// REDDIT_CLIENT_SECRET in the secrets file) it uses Reddit's official API; without one it tries
// the public JSON, which Reddit blocks from juneserver, so the source reports "needs app keys".
type Reddit struct {
	Sub    string
	Auth   *RedditAuth // nil = no app key
	APIURL string      // tests only
	Limit  int
}

func (r Reddit) Name() string { return "r/" + r.Sub }

// RedditAuth gets and caches an app-only OAuth token.
type RedditAuth struct {
	ID, Secret string
	TokenURL   string // tests only
	mu         sync.Mutex
	token      string
	expires    time.Time
}

const redditUA = "linux:scouty:v1.0 (personal deal alerts)"

func (a *RedditAuth) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Now().Before(a.expires) {
		return a.token, nil
	}
	tu := a.TokenURL
	if tu == "" {
		tu = "https://www.reddit.com/api/v1/access_token"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, tu, strings.NewReader("grant_type=client_credentials"))
	req.SetBasicAuth(a.ID, a.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", redditUA)
	resp, err := Client.Do(req)
	if err != nil {
		return "", errors.New("Reddit login failed: could not connect")
	}
	defer resp.Body.Close()
	var t struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&t) != nil || t.Token == "" {
		return "", fmt.Errorf("Reddit login refused (HTTP %d): check the app key", resp.StatusCode)
	}
	a.token, a.expires = t.Token, time.Now().Add(time.Duration(t.Expires-60)*time.Second)
	return a.token, nil
}

type redditListing struct {
	Data struct {
		Children []struct {
			Data struct {
				ID        string  `json:"id"`
				Title     string  `json:"title"`
				URL       string  `json:"url"`
				Permalink string  `json:"permalink"`
				Score     int     `json:"score"`
				Flair     string  `json:"link_flair_text"`
				Created   float64 `json:"created_utc"`
				Stickied  bool    `json:"stickied"`
				Self      bool    `json:"is_self"`
				Domain    string  `json:"domain"`
			} `json:"data"`
		} `json:"children"`
	} `json:"data"`
}

var reTag = regexp.MustCompile(`^\s*\[([^\]]+)\]`)

func (r Reddit) Fetch(ctx context.Context) ([]deals.Deal, error) {
	limit := r.Limit
	if limit == 0 {
		limit = 50
	}
	base, hdr := "https://www.reddit.com", map[string]string{}
	if r.Auth != nil {
		tok, err := r.Auth.Token(ctx)
		if err != nil {
			return nil, err
		}
		base, hdr = "https://oauth.reddit.com", map[string]string{"Authorization": "bearer " + tok, "User-Agent": redditUA}
	}
	if r.APIURL != "" {
		base = r.APIURL
	}
	body, err := get(ctx, fmt.Sprintf("%s/r/%s/new.json?limit=%d&raw_json=1", base, url.PathEscape(r.Sub), limit), hdr)
	if err != nil {
		if r.Auth == nil {
			return nil, fmt.Errorf("%v: needs a Reddit app key (see README)", err)
		}
		return nil, err
	}
	out, err := ParseReddit(body, r.Name())
	if err != nil {
		return nil, errors.New("Reddit sent something that isn't a post list")
	}
	if len(out) == 0 {
		return nil, ErrEmpty
	}
	return out, nil
}

// ParseReddit turns a /new.json listing into deals.
func ParseReddit(body []byte, source string) ([]deals.Deal, error) {
	var l redditListing
	if err := json.Unmarshal(body, &l); err != nil {
		return nil, err
	}
	var out []deals.Deal
	for _, c := range l.Data.Children {
		p := c.Data
		if p.Stickied || p.ID == "" {
			continue
		}
		d := deals.Deal{Source: source, ID: p.ID, Title: strings.TrimSpace(p.Title), Votes: p.Score,
			PageURL: "https://www.reddit.com" + p.Permalink, Store: p.Domain}
		d.URL = d.PageURL
		if !p.Self && p.URL != "" {
			d.URL = deals.CleanURL(p.URL)
		}
		if m := reTag.FindStringSubmatch(p.Title); m != nil {
			d.Category = m[1]
		}
		d.Expired = strings.Contains(strings.ToLower(p.Flair), "expired")
		d.Posted = time.Unix(int64(p.Created), 0)
		d.Price, d.ListPrice = deals.PricesFromTitle(d.Title)
		out = append(out, d)
	}
	return out, nil
}
