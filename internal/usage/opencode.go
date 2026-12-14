package usage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OpenCode reads OpenCode Go limits and the Zen balance with the OAuth token
// of the CLI's OpenCode Console sign-in, stored in opencode.db. It never
// refreshes the token: the refresh rotates the refresh token and would sign
// the CLI out. opencode refreshes and saves it whenever it runs.
//
// See docs/research/opencode-usage.md.
type OpenCode struct {
	HTTP *http.Client
	// DBPath overrides ~/.local/share/opencode/opencode.db (tests).
	DBPath string
	// Base overrides https://opencode.ai (tests).
	Base string

	mu          sync.Mutex
	balance     *Balance
	balanceRead time.Time
}

const balanceEvery = 55 * time.Second

func (o *OpenCode) ID() string { return "opencode" }

type opencodeCredential struct {
	Access   string `json:"access"`
	Expires  int64  `json:"expires"`
	Metadata struct {
		OrgID   string `json:"orgID"`
		OrgName string `json:"orgName"`
	} `json:"metadata"`
}

type goWindow struct {
	Status   string     `json:"status"`
	Percent  float64    `json:"percent"`
	ResetsAt *time.Time `json:"resetsAt"`
}

type goUsage struct {
	Usage struct {
		Rolling *goWindow `json:"rolling"`
		Weekly  *goWindow `json:"weekly"`
		Monthly *goWindow `json:"monthly"`
	} `json:"usage"`
}

type billingStatus struct {
	AvailableMicroCents *string `json:"availableMicroCents"`
	BalanceMicroCents   *string `json:"balanceMicroCents"`
}

var (
	errNoGoPlan     = errors.New("no Go plan")
	errNotInstalled = errors.New("OpenCode is not installed")
	errNoSqlite     = errors.New("sqlite3 not found")
	errNotSignedIn  = errors.New("no OpenCode Console sign-in")
)

func (o *OpenCode) Fetch(ctx context.Context) Report {
	r := Report{ID: "opencode", Name: "OpenCode", ShortName: "OpenCode", Status: StatusOK, Meter: DefaultMeter(), UpdatedAt: time.Now()}

	cred, err := o.readCredential(ctx)
	switch {
	case errors.Is(err, errNotInstalled):
		r.Status = StatusNotInstalled
		return r
	case errors.Is(err, errNoSqlite):
		r.Status = StatusUnconfigured
		r.Message = "Install sqlite3 so the app can read the OpenCode sign-in."
		return r
	case errors.Is(err, errNotSignedIn):
		r.Status = StatusUnconfigured
		r.Message = "Sign in to the OpenCode Console in the CLI: opencode auth login, then pick OpenCode."
		return r
	case err != nil:
		r.Status = StatusError
		r.Message = "Can't read the OpenCode sign-in: " + err.Error()
		return r
	}
	if cred.Metadata.OrgID != "" {
		r.Link = o.base() + "/console/" + cred.Metadata.OrgID + "/go"
	}
	if cred.Expires > 0 && time.Now().After(time.UnixMilli(cred.Expires)) {
		r.Status = StatusError
		r.Message = "Your OpenCode sign-in expired. Run opencode once to renew it, or sign in again with opencode auth login."
		return r
	}

	var (
		wg               sync.WaitGroup
		usage            *goUsage
		usageErr, balErr error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		usage, usageErr = o.goUsage(ctx, cred.Access)
	}()
	if o.balanceDue() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			balErr = o.readBalance(ctx, cred.Access)
		}()
	}
	wg.Wait()

	switch {
	case errors.Is(usageErr, errNoGoPlan):
		r.Message = "This workspace has no OpenCode Go plan."
	case usageErr != nil:
		r.Status = StatusError
		r.Message = usageErr.Error()
	default:
		r.Plan = "Go"
		r.Limits = goLimits(usage, time.Now())
	}

	o.mu.Lock()
	if o.balance != nil {
		r.Balances = []Balance{*o.balance}
	}
	o.mu.Unlock()
	if balErr != nil && r.Status == StatusOK && len(r.Balances) == 0 {
		r.Message = strings.TrimSpace(r.Message + " The Zen balance could not be read: " + balErr.Error())
	}
	return r
}

func (o *OpenCode) base() string {
	if o.Base != "" {
		return o.Base
	}
	return "https://opencode.ai"
}

func (o *OpenCode) dbPath() string {
	if o.DBPath != "" {
		return o.DBPath
	}
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "opencode", "opencode.db")
}

// readCredential runs one indexed, read-only query with the sqlite3 CLI.
func (o *OpenCode) readCredential(ctx context.Context) (*opencodeCredential, error) {
	path := o.dbPath()
	if _, err := os.Stat(path); err != nil {
		return nil, errNotInstalled
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		return nil, errNoSqlite
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sqlite3", "-readonly", "-noheader", "-list",
		"file:"+path+"?mode=ro",
		"SELECT value FROM credential WHERE integration_id = 'opencode' AND active = 1 LIMIT 1;").Output()
	if err != nil {
		return nil, fmt.Errorf("reading opencode.db: %w", err)
	}
	raw := strings.TrimSpace(string(out))
	if raw == "" {
		return nil, errNotSignedIn
	}
	var c opencodeCredential
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, err
	}
	if c.Access == "" {
		return nil, errNotSignedIn
	}
	return &c, nil
}

func (o *OpenCode) get(ctx context.Context, path, token string) (int, []byte, error) {
	resp, err := get(ctx, o.HTTP, o.base()+path, "opencode.ai", 20*time.Second, map[string]string{
		"Authorization": "Bearer " + token,
		"Accept":        "application/json",
		"User-Agent":    "usage-stats/0.1",
	})
	if err != nil {
		return 0, nil, err
	}
	return resp.Status, resp.Body, nil
}

func (o *OpenCode) goUsage(ctx context.Context, token string) (*goUsage, error) {
	code, body, err := o.get(ctx, "/zen/go/v1/usage", token)
	switch {
	case err != nil:
		return nil, err
	case code == http.StatusForbidden:
		return nil, errNoGoPlan
	case code == http.StatusUnauthorized:
		return nil, errors.New("OpenCode rejected the sign-in token. Run opencode once to renew it.")
	case code >= 300:
		return nil, fmt.Errorf("OpenCode Go usage request failed with HTTP %d.", code)
	}
	var u goUsage
	if err := json.Unmarshal(body, &u); err != nil {
		return nil, errors.New("OpenCode returned usage data this app can't read. The endpoint may have changed.")
	}
	return &u, nil
}

func (o *OpenCode) balanceDue() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return time.Since(o.balanceRead) >= balanceEvery
}

// readBalance reads the Zen balance from an internal Console endpoint (the
// one the Console billing card uses). It changes only with spend, so it is
// read at most once a minute.
func (o *OpenCode) readBalance(ctx context.Context, token string) error {
	code, body, err := o.get(ctx, "/console/api/billing/status", token)
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var b billingStatus
	if err := json.Unmarshal(body, &b); err != nil {
		return errors.New("unreadable response")
	}
	v := b.AvailableMicroCents
	if v == nil {
		v = b.BalanceMicroCents
	}
	if v == nil {
		return errors.New("no balance in the response")
	}
	micro, err := strconv.ParseFloat(*v, 64)
	if err != nil {
		return errors.New("unreadable balance")
	}
	o.mu.Lock()
	o.balance = &Balance{Label: "Zen", Amount: micro / 1e8, Currency: "USD"}
	o.balanceRead = time.Now()
	o.mu.Unlock()
	return nil
}

func goLimits(u *goUsage, now time.Time) []Limit {
	var out []Limit
	add := func(w *goWindow, l Limit) {
		if w == nil {
			return
		}
		l.Percent = ptr(w.Percent)
		l.ResetsAt = w.ResetsAt
		out = append(out, l)
	}

	if w := u.Usage.Rolling; w != nil {
		l := Limit{ID: "rolling", Label: "5-hour", Window: WindowFiveHour, WindowSeconds: 5 * 3600}
		add(w, l)
		// Before first use the window has not started, and the server reports
		// "now + 5h" on every call. That is not a real reset time.
		if w.Percent == 0 && w.ResetsAt != nil && absDuration(w.ResetsAt.Sub(now.Add(5*time.Hour))) < 2*time.Minute {
			out[len(out)-1].ResetsAt = nil
			out[len(out)-1].Note = "not started"
		}
	}
	add(u.Usage.Weekly, Limit{ID: "weekly", Label: "Weekly", Window: WindowWeekly, WindowSeconds: 7 * 24 * 3600})
	if w := u.Usage.Monthly; w != nil {
		l := Limit{ID: "monthly", Label: "Monthly", Window: WindowMonthly}
		if w.ResetsAt != nil {
			// The month runs from the previous billing anniversary.
			l.WindowSeconds = int64(w.ResetsAt.Sub(w.ResetsAt.AddDate(0, -1, 0)).Seconds())
		}
		add(w, l)
	}
	return out
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
