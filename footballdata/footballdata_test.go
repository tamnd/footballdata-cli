package footballdata_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/footballdata-cli/footballdata"
)

func newTestClient(baseURL string) *footballdata.Client {
	cfg := footballdata.DefaultConfig()
	cfg.BaseURL = baseURL
	cfg.Rate = 0 // no pacing in tests
	return footballdata.NewClientWithConfig(cfg)
}

func TestCompetitionsList(t *testing.T) {
	payload := map[string]interface{}{
		"count": 2,
		"competitions": []map[string]interface{}{
			{"id": 2000, "name": "FIFA World Cup", "code": "WC", "type": "CUP",
				"area": map[string]string{"name": "World"}},
			{"id": 2001, "name": "UEFA Champions League", "code": "CL", "type": "CUP",
				"area": map[string]string{"name": "Europe"}},
		},
	}
	body, _ := json.Marshal(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/competitions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	comps, err := c.Competitions(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(comps) != 2 {
		t.Fatalf("got %d competitions, want 2", len(comps))
	}
	if comps[0].Code != "WC" {
		t.Errorf("comps[0].Code = %q, want WC", comps[0].Code)
	}
	if comps[0].Area != "World" {
		t.Errorf("comps[0].Area = %q, want World", comps[0].Area)
	}
	if comps[1].Code != "CL" {
		t.Errorf("comps[1].Code = %q, want CL", comps[1].Code)
	}
}

func TestCompetitionsAreaFilter(t *testing.T) {
	payload := map[string]interface{}{
		"count": 3,
		"competitions": []map[string]interface{}{
			{"id": 2000, "name": "FIFA World Cup", "code": "WC", "type": "CUP",
				"area": map[string]string{"name": "World"}},
			{"id": 2001, "name": "UEFA Champions League", "code": "CL", "type": "CUP",
				"area": map[string]string{"name": "Europe"}},
			{"id": 2002, "name": "Brasileirao Serie A", "code": "BSA", "type": "LEAGUE",
				"area": map[string]string{"name": "Brazil"}},
		},
	}
	body, _ := json.Marshal(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	comps, err := c.Competitions(context.Background(), "Europe", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(comps) != 1 {
		t.Fatalf("got %d competitions after area filter, want 1", len(comps))
	}
	if comps[0].Code != "CL" {
		t.Errorf("comps[0].Code = %q, want CL", comps[0].Code)
	}
}

func TestMatchesForCompetition(t *testing.T) {
	home, away := 0, 2
	payload := map[string]interface{}{
		"matches": []map[string]interface{}{
			{
				"id":       12345,
				"utcDate":  "2022-11-20T16:00:00Z",
				"status":   "FINISHED",
				"matchday": 1,
				"homeTeam": map[string]interface{}{"id": 1, "name": "Qatar", "shortName": "Qatar"},
				"awayTeam": map[string]interface{}{"id": 2, "name": "Ecuador", "shortName": "ECU"},
				"score": map[string]interface{}{
					"winner":   "AWAY_TEAM",
					"fullTime": map[string]interface{}{"home": home, "away": away},
					"halfTime": map[string]interface{}{"home": 0, "away": 1},
				},
			},
		},
	}
	body, _ := json.Marshal(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/competitions/WC/matches" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	matches, err := c.Matches(context.Background(), "WC", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	m := matches[0]
	if m.HomeTeam != "Qatar" {
		t.Errorf("HomeTeam = %q, want Qatar", m.HomeTeam)
	}
	if m.AwayTeam != "Ecuador" {
		t.Errorf("AwayTeam = %q, want Ecuador", m.AwayTeam)
	}
	if m.Winner != "AWAY_TEAM" {
		t.Errorf("Winner = %q, want AWAY_TEAM", m.Winner)
	}
	if m.HomeScore == nil || *m.HomeScore != 0 {
		t.Errorf("HomeScore = %v, want 0", m.HomeScore)
	}
	if m.AwayScore == nil || *m.AwayScore != 2 {
		t.Errorf("AwayScore = %v, want 2", m.AwayScore)
	}
}

func TestMatchdayFilter(t *testing.T) {
	payload := map[string]interface{}{
		"matches": []map[string]interface{}{
			{
				"id": 99, "utcDate": "2022-11-20T16:00:00Z", "status": "FINISHED", "matchday": 1,
				"homeTeam": map[string]interface{}{"id": 1, "name": "A"},
				"awayTeam": map[string]interface{}{"id": 2, "name": "B"},
				"score":    map[string]interface{}{"winner": "DRAW", "fullTime": map[string]interface{}{"home": 1, "away": 1}},
			},
		},
	}
	body, _ := json.Marshal(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("matchday") != "1" {
			http.Error(w, "missing matchday", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	matches, err := c.Matches(context.Background(), "WC", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	if matches[0].Matchday == nil || *matches[0].Matchday != 1 {
		t.Errorf("Matchday = %v, want 1", matches[0].Matchday)
	}
}

func TestNullScoreHandling(t *testing.T) {
	payload := map[string]interface{}{
		"matches": []map[string]interface{}{
			{
				"id": 555, "utcDate": "2099-01-01T15:00:00Z", "status": "TIMED", "matchday": 3,
				"homeTeam": map[string]interface{}{"id": 10, "name": "Team C"},
				"awayTeam": map[string]interface{}{"id": 11, "name": "Team D"},
				"score": map[string]interface{}{
					"winner":   nil,
					"fullTime": map[string]interface{}{"home": nil, "away": nil},
					"halfTime": map[string]interface{}{"home": nil, "away": nil},
				},
			},
		},
	}
	body, _ := json.Marshal(payload)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	matches, err := c.Matches(context.Background(), "WC", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	m := matches[0]
	if m.HomeScore != nil {
		t.Errorf("HomeScore = %v, want nil for unplayed match", m.HomeScore)
	}
	if m.AwayScore != nil {
		t.Errorf("AwayScore = %v, want nil for unplayed match", m.AwayScore)
	}
	if m.Status != "TIMED" {
		t.Errorf("Status = %q, want TIMED", m.Status)
	}
}

func TestRetryOn429(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		payload := map[string]interface{}{
			"count":        0,
			"competitions": []interface{}{},
		}
		body, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	cfg := footballdata.DefaultConfig()
	cfg.BaseURL = srv.URL
	cfg.Rate = 0
	cfg.Retries = 5
	c := footballdata.NewClientWithConfig(cfg)

	start := time.Now()
	comps, err := c.Competitions(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if len(comps) != 0 {
		t.Errorf("expected 0 competitions, got %d", len(comps))
	}
	// should have backed off at least once
	if time.Since(start) < 400*time.Millisecond {
		t.Error("retries did not back off")
	}
}
