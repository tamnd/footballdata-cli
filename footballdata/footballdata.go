// Package footballdata is the library behind the footballdata command line:
// the HTTP client, request shaping, and typed data models for the football-data.org API.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package footballdata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// DefaultUserAgent identifies the client to football-data.org.
const DefaultUserAgent = "footballdata-cli/0.1.0 (github.com/tamnd/footballdata-cli)"

// Host is the API host.
const Host = "api.football-data.org"

// BaseURL is the root every request is built from.
const BaseURL = "https://api.football-data.org/v4"

// Config holds the client configuration.
type Config struct {
	BaseURL   string
	UserAgent string
	Token     string // optional X-Auth-Token
	Rate      time.Duration
	Timeout   time.Duration
	Retries   int
}

// DefaultConfig returns sensible defaults for the free tier (10 req/min).
func DefaultConfig() Config {
	return Config{
		BaseURL:   BaseURL,
		UserAgent: DefaultUserAgent,
		Token:     "",
		Rate:      6 * time.Second, // 10 req/min = 1 req/6s
		Timeout:   30 * time.Second,
		Retries:   3,
	}
}

// Client talks to football-data.org over HTTP.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client using DefaultConfig.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// NewClientWithConfig returns a Client using the given Config.
func NewClientWithConfig(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// Competition is a football competition (league, cup, tournament).
type Competition struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
	Area string `json:"area"` // flattened from area.name
	Type string `json:"type,omitempty"`
}

// Match is a single football match.
type Match struct {
	ID        int    `json:"id"`
	UTCDate   string `json:"utc_date"`
	Status    string `json:"status"`
	Matchday  *int   `json:"matchday,omitempty"`
	HomeTeam  string `json:"home_team"`
	AwayTeam  string `json:"away_team"`
	HomeScore *int   `json:"home_score,omitempty"`
	AwayScore *int   `json:"away_score,omitempty"`
	Winner    string `json:"winner,omitempty"` // HOME_TEAM, AWAY_TEAM, DRAW
}

// --- raw API response shapes ---

type rawCompetition struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
	Type string `json:"type"`
	Area struct {
		Name string `json:"name"`
	} `json:"area"`
}

type competitionsResponse struct {
	Count        int              `json:"count"`
	Competitions []rawCompetition `json:"competitions"`
}

type rawTeam struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"shortName"`
	TLA       string `json:"tla"`
}

type rawScore struct {
	Winner   string `json:"winner"`
	FullTime struct {
		Home *int `json:"home"`
		Away *int `json:"away"`
	} `json:"fullTime"`
	HalfTime struct {
		Home *int `json:"home"`
		Away *int `json:"away"`
	} `json:"halfTime"`
}

type rawMatch struct {
	ID       int      `json:"id"`
	UTCDate  string   `json:"utcDate"`
	Status   string   `json:"status"`
	Matchday *int     `json:"matchday"`
	HomeTeam rawTeam  `json:"homeTeam"`
	AwayTeam rawTeam  `json:"awayTeam"`
	Score    rawScore `json:"score"`
}

type matchesResponse struct {
	Matches []rawMatch `json:"matches"`
}

// Competitions returns all available competitions, optionally filtered by area name.
// limit <= 0 means no limit.
func (c *Client) Competitions(ctx context.Context, area string, limit int) ([]*Competition, error) {
	body, err := c.Get(ctx, c.cfg.BaseURL+"/competitions")
	if err != nil {
		return nil, err
	}

	var resp competitionsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode competitions: %w", err)
	}

	var out []*Competition
	for _, rc := range resp.Competitions {
		if area != "" && rc.Area.Name != area {
			continue
		}
		out = append(out, &Competition{
			ID:   rc.ID,
			Name: rc.Name,
			Code: rc.Code,
			Area: rc.Area.Name,
			Type: rc.Type,
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Matches returns matches for a competition. matchday <= 0 means all matchdays.
// limit <= 0 means no limit.
func (c *Client) Matches(ctx context.Context, code string, matchday, limit int) ([]*Match, error) {
	u := c.cfg.BaseURL + "/competitions/" + code + "/matches"
	if matchday > 0 {
		u += fmt.Sprintf("?matchday=%d", matchday)
	}

	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}

	var resp matchesResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode matches: %w", err)
	}

	var out []*Match
	for _, rm := range resp.Matches {
		m := &Match{
			ID:        rm.ID,
			UTCDate:   rm.UTCDate,
			Status:    rm.Status,
			Matchday:  rm.Matchday,
			HomeTeam:  rm.HomeTeam.Name,
			AwayTeam:  rm.AwayTeam.Name,
			HomeScore: rm.Score.FullTime.Home,
			AwayScore: rm.Score.FullTime.Away,
			Winner:    rm.Score.Winner,
		}
		out = append(out, m)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Get fetches url and returns the response body. It paces and retries according
// to the client's settings.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	if c.cfg.Token != "" {
		req.Header.Set("X-Auth-Token", c.cfg.Token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.cfg.Rate <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if wait := c.cfg.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
