package usage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The shape of an /api/oauth/usage?cedar_ember=1 response, trimmed, with
// made-up values.
const claudeFixture = `{
 "five_hour": {"utilization": 41.0, "resets_at": "2030-01-07T13:00:00.000000+00:00"},
 "seven_day": {"utilization": 12.0, "resets_at": "2030-01-14T09:00:00.000000+00:00"},
 "cedar_ember": {
  "eligible": true, "ineligible_reason": null, "cooldown_until": null,
  "grants": [{"id": "example-grant", "label": "Example reset grant", "resets_total": 1, "resets_left": 0,
   "ends_at": "2030-03-01T00:00:00+00:00", "clears": ["five_hour"], "paused": false, "usable_now": false}]
 },
 "limits": [
  {"kind": "session", "group": "session", "percent": 41, "percent_precise": 41.2, "resets_at": "2030-01-07T13:00:00.000000+00:00", "scope": null},
  {"kind": "weekly_all", "group": "weekly", "percent": 12, "percent_precise": 12.4, "resets_at": "2030-01-14T09:00:00.000000+00:00", "scope": null},
  {"kind": "weekly_scoped", "group": "weekly", "percent": 9, "percent_precise": 9.6, "resets_at": "2030-01-14T09:00:00.000000+00:00",
   "scope": {"model": {"id": null, "display_name": "Fable"}, "surface": null}}
 ],
 "meter": {"show_from": 70.0, "warning": 75.0, "critical": 90.0}
}`

func writeCreds(t *testing.T, home string, expires time.Time) {
	t.Helper()
	dir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	creds := `{"claudeAiOauth":{"accessToken":"tok-123","expiresAt":` +
		strconv.FormatInt(expires.UnixMilli(), 10) + `,"rateLimitTier":"default_claude_pro","subscriptionType":"pro"}}`
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(creds), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeFetch(t *testing.T) {
	home := t.TempDir()
	writeCreds(t, home, time.Now().Add(time.Hour))
	var gotAuth, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotUA = r.Header.Get("Authorization"), r.Header.Get("User-Agent")
		w.Write([]byte(claudeFixture))
	}))
	defer srv.Close()

	r := (&Claude{Home: home, URL: srv.URL}).Fetch(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("status %s: %s", r.Status, r.Message)
	}
	if gotAuth != "Bearer tok-123" {
		t.Errorf("auth header %q", gotAuth)
	}
	if !strings.HasPrefix(gotUA, "claude-cli/") {
		t.Errorf("user agent %q", gotUA)
	}
	if r.Plan != "Pro" {
		t.Errorf("plan %q", r.Plan)
	}
	want := []struct {
		id, label string
		pct       float64
		window    int64
	}{
		{"session", "5-hour", 41.2, 5 * 3600},
		{"weekly_all", "Weekly", 12.4, 7 * 24 * 3600},
		{"weekly_scoped:Fable", "Fable", 9.6, 7 * 24 * 3600},
	}
	if len(r.Limits) != len(want) {
		t.Fatalf("limits %+v", r.Limits)
	}
	for i, w := range want {
		l := r.Limits[i]
		if l.ID != w.id || l.Label != w.label || *l.Percent != w.pct || l.WindowSeconds != w.window || l.ResetsAt == nil {
			t.Errorf("limit %d = %+v, want %+v", i, l, w)
		}
		if wantKind := map[bool]string{true: WindowFiveHour, false: WindowWeekly}[i == 0]; l.Window != wantKind {
			t.Errorf("limit %d window %q, want %q", i, l.Window, wantKind)
		}
	}
	if r.Resets == nil || !r.Resets.Eligible || len(r.Resets.Grants) != 1 || r.Resets.Grants[0].Left != 0 || r.Resets.Grants[0].EndsAt == nil {
		t.Errorf("resets %+v", r.Resets)
	}
	if r.Meter.Warning != 75 || r.Meter.Critical != 90 {
		t.Errorf("meter %+v", r.Meter)
	}
}

func TestClaudeExpiredTokenDoesNotCallServer(t *testing.T) {
	home := t.TempDir()
	writeCreds(t, home, time.Now().Add(-time.Minute))
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()

	r := (&Claude{Home: home, URL: srv.URL}).Fetch(context.Background())
	if r.Status != StatusError || called {
		t.Fatalf("status %s, called %v", r.Status, called)
	}
}

func TestClaudeRateLimitBacksOff(t *testing.T) {
	home := t.TempDir()
	writeCreds(t, home, time.Now().Add(time.Hour))
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := &Claude{Home: home, URL: srv.URL}
	c.Fetch(context.Background())
	r := c.Fetch(context.Background())
	if calls != 1 || r.Status != StatusError {
		t.Fatalf("calls %d, status %s", calls, r.Status)
	}
}

func TestClaudeNotInstalled(t *testing.T) {
	r := (&Claude{Home: t.TempDir(), URL: "http://127.0.0.1:1"}).Fetch(context.Background())
	if r.Status != StatusNotInstalled {
		t.Fatalf("status %s, want not installed (no ~/.claude)", r.Status)
	}
}

func TestClaudeInstalledButNotSignedIn(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := (&Claude{Home: home, URL: "http://127.0.0.1:1"}).Fetch(context.Background())
	if r.Status != StatusUnconfigured || r.Message == "" {
		t.Fatalf("status %s message %q", r.Status, r.Message)
	}
}

func TestPlanName(t *testing.T) {
	for in, want := range map[string]string{
		"default_claude_max_5x":  "Max 5x",
		"default_claude_max_20x": "Max 20x",
		"default_claude_pro":     "Pro",
		"":                       "Max",
	} {
		if got := planName(in, "max"); got != want {
			t.Errorf("planName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClaudeRateLimitWaitGrows(t *testing.T) {
	home := t.TempDir()
	writeCreds(t, home, time.Now().Add(time.Hour))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := &Claude{Home: home, URL: srv.URL}
	var waits []time.Duration
	for range 6 {
		c.mu.Lock()
		c.backoffUntil = time.Time{} // let the next fetch through
		c.mu.Unlock()
		start := time.Now()
		c.Fetch(context.Background())
		waits = append(waits, c.NotBefore().Sub(start).Round(time.Minute))
	}
	want := []time.Duration{2, 4, 8, 16, 30, 30}
	for i, w := range want {
		if waits[i] != w*time.Minute {
			t.Fatalf("waits %v, want minutes %v", waits, want)
		}
	}
}
