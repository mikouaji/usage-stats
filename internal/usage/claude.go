package usage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Claude reads Claude Code subscription limits from the endpoint behind the
// /usage command. It reads the OAuth token that Claude Code keeps in
// ~/.claude/.credentials.json and never refreshes it: a refresh rotates the
// refresh token and could sign Claude Code out.
//
// The endpoint is internal and undocumented, so its shape can change.
type Claude struct {
	HTTP *http.Client
	// Home overrides the home directory (tests).
	Home string
	// URL overrides the usage endpoint (tests).
	URL string

	mu           sync.Mutex
	backoffUntil time.Time
	// rateLimited counts 429 answers in a row; each one doubles the wait.
	rateLimited int
}

type claudeState struct {
	BackoffUntil time.Time `json:"backoffUntil"`
	RateLimited  int       `json:"rateLimited"`
}

// NotBefore is when the back-off after a 429 ends.
func (c *Claude) NotBefore() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.backoffUntil
}

func (c *Claude) SaveState() json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, _ := json.Marshal(claudeState{BackoffUntil: c.backoffUntil, RateLimited: c.rateLimited})
	return raw
}

func (c *Claude) LoadState(raw json.RawMessage) {
	var st claudeState
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	c.mu.Lock()
	c.backoffUntil, c.rateLimited = st.BackoffUntil, st.RateLimited
	c.mu.Unlock()
}

const claudeUsageURL = "https://api.anthropic.com/api/oauth/usage?cedar_ember=1&skip_spend=1"

func (c *Claude) ID() string { return "claude" }

type claudeCredentials struct {
	ClaudeAiOauth struct {
		AccessToken      string `json:"accessToken"`
		ExpiresAt        int64  `json:"expiresAt"`
		RateLimitTier    string `json:"rateLimitTier"`
		SubscriptionType string `json:"subscriptionType"`
	} `json:"claudeAiOauth"`
}

type claudeWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

type claudeLimit struct {
	Kind           string   `json:"kind"`
	Group          string   `json:"group"`
	Percent        *float64 `json:"percent"`
	PercentPrecise *float64 `json:"percent_precise"`
	ResetsAt       *string  `json:"resets_at"`
	Scope          *struct {
		Model *struct {
			DisplayName *string `json:"display_name"`
		} `json:"model"`
		Surface *struct {
			DisplayName *string `json:"display_name"`
		} `json:"surface"`
	} `json:"scope"`
}

type claudeGrant struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	ResetsTotal int      `json:"resets_total"`
	ResetsLeft  int      `json:"resets_left"`
	EndsAt      *string  `json:"ends_at"`
	Paused      bool     `json:"paused"`
	UsableNow   bool     `json:"usable_now"`
	Clears      []string `json:"clears"`
}

type claudeUsage struct {
	FiveHour   *claudeWindow `json:"five_hour"`
	SevenDay   *claudeWindow `json:"seven_day"`
	Limits     []claudeLimit `json:"limits"`
	CedarEmber *struct {
		Eligible         bool          `json:"eligible"`
		IneligibleReason *string       `json:"ineligible_reason"`
		Grants           []claudeGrant `json:"grants"`
		CooldownUntil    *string       `json:"cooldown_until"`
	} `json:"cedar_ember"`
	Meter *struct {
		Warning  float64 `json:"warning"`
		Critical float64 `json:"critical"`
	} `json:"meter"`
}

func (c *Claude) home() string {
	if c.Home != "" {
		return c.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

func (c *Claude) Fetch(ctx context.Context) Report {
	r := Report{ID: "claude", Name: "Claude Code", ShortName: "Claude", Status: StatusOK, Meter: DefaultMeter(),
		UpdatedAt: time.Now(), Link: "https://claude.ai/settings/usage"}

	if _, err := os.Stat(filepath.Join(c.home(), ".claude")); err != nil {
		r.Status = StatusNotInstalled
		return r
	}
	creds, err := c.readCredentials()
	if err != nil {
		// Claude Code may be rewriting the file right now; try once more.
		time.Sleep(300 * time.Millisecond)
		creds, err = c.readCredentials()
	}
	if err != nil {
		r.Status = StatusUnconfigured
		r.Message = "Sign in to Claude Code to see your limits."
		return r
	}
	r.Plan = planName(creds.ClaudeAiOauth.RateLimitTier, creds.ClaudeAiOauth.SubscriptionType)

	if exp := creds.ClaudeAiOauth.ExpiresAt; exp > 0 && time.Now().After(time.UnixMilli(exp)) {
		r.Status = StatusError
		r.Message = "Your Claude Code login token expired. Open Claude Code and it renews the token."
		return r
	}
	if until := c.NotBefore(); time.Now().Before(until) {
		r.Status = StatusError
		r.Message = rateLimitedMessage(until)
		return r
	}

	body, err := c.get(ctx, creds.ClaudeAiOauth.AccessToken)
	if err != nil {
		r.Status = StatusError
		r.Message = err.Error()
		return r
	}
	var u claudeUsage
	if err := json.Unmarshal(body, &u); err != nil {
		r.Status = StatusError
		r.Message = "Claude returned usage data this app can't read. The endpoint may have changed."
		return r
	}
	if u.Meter != nil && u.Meter.Warning > 0 {
		r.Meter = Meter{Warning: u.Meter.Warning, Critical: u.Meter.Critical}
	}
	r.Limits = claudeLimits(u)
	r.Resets = claudeResets(u)
	return r
}

func (c *Claude) readCredentials() (*claudeCredentials, error) {
	raw, err := os.ReadFile(filepath.Join(c.home(), ".claude", ".credentials.json"))
	if err != nil {
		return nil, err
	}
	var creds claudeCredentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		return nil, err
	}
	if creds.ClaudeAiOauth.AccessToken == "" {
		return nil, errors.New("no OAuth token")
	}
	return &creds, nil
}

func rateLimitedMessage(until time.Time) string {
	return fmt.Sprintf("Rate limited by Anthropic. Next try at %s.", until.Local().Format("15:04"))
}

func (c *Claude) get(ctx context.Context, token string) ([]byte, error) {
	url := claudeUsageURL
	if c.URL != "" {
		url = c.URL
	}
	resp, err := get(ctx, c.HTTP, url, "Anthropic", 15*time.Second, map[string]string{
		"Authorization":  "Bearer " + token,
		"anthropic-beta": "oauth-2025-04-20",
		"Content-Type":   "application/json",
		// The server only reports limit resets to the Claude Code CLI
		// surface, so this read identifies itself the way Claude Code does.
		"User-Agent": "claude-cli/" + c.cliVersion() + " (external, cli)",
	})
	if err != nil {
		return nil, err
	}
	switch {
	case resp.Status == http.StatusUnauthorized:
		return nil, errors.New("Claude rejected the login token. Open Claude Code to renew it.")
	case resp.Status == http.StatusTooManyRequests:
		// The endpoint answers Retry-After: 0, so the wait grows on its own:
		// 2, 4, 8, 16, then 30 minutes. Polling at a fixed pace could keep a
		// sliding limit from ever clearing.
		c.mu.Lock()
		c.rateLimited++
		wait := min(2*time.Minute<<min(c.rateLimited-1, 4), 30*time.Minute)
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && time.Duration(s)*time.Second > wait {
			wait = time.Duration(s) * time.Second
		}
		c.backoffUntil = time.Now().Add(wait)
		until := c.backoffUntil
		c.mu.Unlock()
		return nil, errors.New(rateLimitedMessage(until))
	case resp.Status >= 300:
		return nil, fmt.Errorf("Claude usage request failed with HTTP %d.", resp.Status)
	}
	c.mu.Lock()
	c.rateLimited = 0
	c.mu.Unlock()
	return resp.Body, nil
}

// cliVersion returns the newest installed Claude Code version.
func (c *Claude) cliVersion() string {
	entries, err := os.ReadDir(filepath.Join(c.home(), ".local", "share", "claude", "versions"))
	if err == nil {
		var vs []string
		for _, e := range entries {
			if parseVersion(e.Name()) != nil {
				vs = append(vs, e.Name())
			}
		}
		sort.Slice(vs, func(i, j int) bool { return versionLess(vs[i], vs[j]) })
		if len(vs) > 0 {
			return vs[len(vs)-1]
		}
	}
	return "2.1.332"
}

func parseVersion(s string) []int {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out[i] = n
	}
	return out
}

func versionLess(a, b string) bool {
	va, vb := parseVersion(a), parseVersion(b)
	for i := range 3 {
		if va[i] != vb[i] {
			return va[i] < vb[i]
		}
	}
	return false
}

func claudeLimits(u claudeUsage) []Limit {
	const fiveHours = int64(5 * 3600)
	const week = int64(7 * 24 * 3600)
	var out []Limit
	for _, l := range u.Limits {
		lim := Limit{ID: l.Kind, ResetsAt: parseTime(l.ResetsAt), Window: WindowWeekly}
		switch {
		case l.PercentPrecise != nil:
			lim.Percent = ptr(*l.PercentPrecise)
		case l.Percent != nil:
			lim.Percent = ptr(*l.Percent)
		}
		switch l.Group {
		case "session":
			lim.WindowSeconds = fiveHours
			lim.Window = WindowFiveHour
		case "weekly":
			lim.WindowSeconds = week
		}
		switch l.Kind {
		case "session":
			lim.Label = "5-hour"
		case "weekly_all":
			lim.Label = "Weekly"
		default:
			lim.Label = scopeName(l)
			lim.ID = l.Kind + ":" + lim.Label
		}
		out = append(out, lim)
	}
	if len(out) > 0 {
		return out
	}
	// Older response shape without the limits list.
	if w := u.FiveHour; w != nil && w.Utilization != nil {
		out = append(out, Limit{ID: "session", Label: "5-hour", Window: WindowFiveHour, Percent: ptr(*w.Utilization), ResetsAt: parseTime(w.ResetsAt), WindowSeconds: fiveHours})
	}
	if w := u.SevenDay; w != nil && w.Utilization != nil {
		out = append(out, Limit{ID: "weekly_all", Label: "Weekly", Window: WindowWeekly, Percent: ptr(*w.Utilization), ResetsAt: parseTime(w.ResetsAt), WindowSeconds: week})
	}
	return out
}

func scopeName(l claudeLimit) string {
	if l.Scope != nil {
		if l.Scope.Model != nil && l.Scope.Model.DisplayName != nil {
			return *l.Scope.Model.DisplayName
		}
		if l.Scope.Surface != nil && l.Scope.Surface.DisplayName != nil {
			return *l.Scope.Surface.DisplayName
		}
	}
	return strings.ReplaceAll(l.Kind, "_", " ")
}

func claudeResets(u claudeUsage) *Resets {
	ce := u.CedarEmber
	if ce == nil {
		return nil
	}
	r := &Resets{Eligible: ce.Eligible, CooldownUntil: parseTime(ce.CooldownUntil), Grants: []ResetGrant{}}
	if ce.IneligibleReason != nil {
		r.Reason = *ce.IneligibleReason
	}
	for _, g := range ce.Grants {
		r.Grants = append(r.Grants, ResetGrant{
			ID: g.ID, Label: g.Label, Left: g.ResetsLeft, Total: g.ResetsTotal,
			EndsAt: parseTime(g.EndsAt), UsableNow: g.UsableNow, Paused: g.Paused, Clears: g.Clears,
		})
	}
	return r
}

// planName turns "default_claude_max_5x" into "Max 5x".
func planName(tier, subscription string) string {
	t := strings.TrimPrefix(strings.TrimPrefix(tier, "default_"), "claude_")
	switch {
	case strings.HasPrefix(t, "max_"):
		return "Max " + strings.TrimPrefix(t, "max_")
	case t == "pro":
		return "Pro"
	case t != "":
		return strings.ReplaceAll(t, "_", " ")
	case subscription != "":
		return strings.ToUpper(subscription[:1]) + subscription[1:]
	}
	return ""
}

func parseTime(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil {
		return nil
	}
	return &t
}
