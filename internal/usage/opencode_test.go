package usage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGoLimitsWindowNotStarted(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 3, 0, 0, time.UTC)
	rolling := now.Add(5*time.Hour + 20*time.Second)
	weekly := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	monthly := time.Date(2027, 1, 2, 20, 20, 59, 0, time.UTC)
	u := &goUsage{}
	u.Usage.Rolling = &goWindow{Status: "ok", Percent: 0, ResetsAt: &rolling}
	u.Usage.Weekly = &goWindow{Status: "rate-limited", Percent: 100, ResetsAt: &weekly}
	u.Usage.Monthly = &goWindow{Status: "ok", Percent: 37, ResetsAt: &monthly}

	l := goLimits(u, now)
	if len(l) != 3 {
		t.Fatalf("limits %+v", l)
	}
	if l[0].ResetsAt != nil || l[0].Note == "" {
		t.Errorf("rolling window should read as not started: %+v", l[0])
	}
	if l[1].ResetsAt == nil || *l[1].Percent != 100 {
		t.Errorf("weekly %+v", l[1])
	}
	if want := int64(31 * 24 * 3600); l[2].WindowSeconds != want {
		t.Errorf("monthly window %d, want %d", l[2].WindowSeconds, want)
	}
}

func TestGoLimitsStartedWindowKeepsReset(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	rolling := now.Add(3 * time.Hour)
	u := &goUsage{}
	u.Usage.Rolling = &goWindow{Status: "ok", Percent: 12, ResetsAt: &rolling}
	l := goLimits(u, now)
	if len(l) != 1 || l[0].ResetsAt == nil || l[0].Note != "" {
		t.Fatalf("limits %+v", l)
	}
}

// newOpenCodeDB makes an opencode.db with a credential row, using the sqlite3
// CLI the provider itself uses.
func newOpenCodeDB(t *testing.T, value string) string {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	path := filepath.Join(t.TempDir(), "opencode.db")
	sql := `CREATE TABLE credential (id INTEGER PRIMARY KEY, integration_id TEXT, active INTEGER, value TEXT);
INSERT INTO credential (integration_id, active, value) VALUES ('opencode', 0, '{"access":"old"}');
INSERT INTO credential (integration_id, active, value) VALUES ('opencode', 1, '` + value + `');`
	if out, err := exec.Command("sqlite3", path, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v %s", err, out)
	}
	return path
}

func TestOpenCodeFetch(t *testing.T) {
	exp := time.Now().Add(24 * time.Hour).UnixMilli()
	db := newOpenCodeDB(t, `{"type":"oauth","access":"oc-tok","expires":`+formatMillis(exp)+`,"metadata":{"orgID":"wrk_test","orgName":"Default"}}`)
	var (
		mu    sync.Mutex
		auths []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		switch r.URL.Path {
		case "/zen/go/v1/usage":
			w.Write([]byte(`{"usage":{"rolling":{"status":"ok","percent":20,"resetsAt":"` + time.Now().Add(2*time.Hour).UTC().Format(time.RFC3339) + `"},` +
				`"weekly":{"status":"ok","percent":5,"resetsAt":"2030-01-14T00:00:00.000Z"},` +
				`"monthly":{"status":"ok","percent":42,"resetsAt":"2030-02-05T09:30:00.000Z"}}}`))
		case "/console/api/billing/status":
			w.Write([]byte(`{"billingMode":"prepaid","balanceMicroCents":"1240000000","availableMicroCents":"1240000000"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	o := &OpenCode{DBPath: db, Base: srv.URL}
	r := o.Fetch(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("status %s: %s", r.Status, r.Message)
	}
	for _, a := range auths {
		if a != "Bearer oc-tok" {
			t.Errorf("auth header %q (must use the active credential)", a)
		}
	}
	if len(r.Limits) != 3 || *r.Limits[0].Percent != 20 || r.Limits[0].ResetsAt == nil {
		t.Errorf("limits %+v", r.Limits)
	}
	if len(r.Balances) != 1 || r.Balances[0].Amount != 12.40 {
		t.Errorf("balances %+v", r.Balances)
	}
	if r.Link != srv.URL+"/console/wrk_test/go" {
		t.Errorf("link %q", r.Link)
	}

	// The balance is read at most once a minute.
	before := len(auths)
	o.Fetch(context.Background())
	if got := len(auths) - before; got != 1 {
		t.Errorf("second fetch made %d requests, want 1 (usage only)", got)
	}
}

func TestOpenCodeNoGoPlan(t *testing.T) {
	exp := time.Now().Add(time.Hour).UnixMilli()
	db := newOpenCodeDB(t, `{"access":"oc-tok","expires":`+formatMillis(exp)+`,"metadata":{"orgID":"wrk_test"}}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/zen/go/v1/usage" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"availableMicroCents":"100000000"}`))
	}))
	defer srv.Close()

	r := (&OpenCode{DBPath: db, Base: srv.URL}).Fetch(context.Background())
	if r.Status != StatusOK || len(r.Limits) != 0 || r.Message == "" || len(r.Balances) != 1 {
		t.Fatalf("report %+v", r)
	}
}

func TestOpenCodeExpiredTokenDoesNotCallServer(t *testing.T) {
	db := newOpenCodeDB(t, `{"access":"oc-tok","expires":1000,"metadata":{"orgID":"wrk_test"}}`)
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	r := (&OpenCode{DBPath: db, Base: srv.URL}).Fetch(context.Background())
	if r.Status != StatusError || called {
		t.Fatalf("status %s, called %v", r.Status, called)
	}
}

func formatMillis(ms int64) string { return strconv.FormatInt(ms, 10) }

func TestOpenCodeNotInstalled(t *testing.T) {
	o := &OpenCode{DBPath: filepath.Join(t.TempDir(), "opencode.db"), Base: "http://127.0.0.1:1"}
	if r := o.Fetch(context.Background()); r.Status != StatusNotInstalled {
		t.Fatalf("status %s, want not installed (no opencode.db)", r.Status)
	}
}

func TestOpenCodeInstalledButNotSignedIn(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	path := filepath.Join(t.TempDir(), "opencode.db")
	sql := `CREATE TABLE credential (id INTEGER PRIMARY KEY, integration_id TEXT, active INTEGER, value TEXT);`
	if out, err := exec.Command("sqlite3", path, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v %s", err, out)
	}
	r := (&OpenCode{DBPath: path, Base: "http://127.0.0.1:1"}).Fetch(context.Background())
	if r.Status != StatusUnconfigured || !strings.Contains(r.Message, "opencode auth login") {
		t.Fatalf("status %s message %q", r.Status, r.Message)
	}
}

func TestOpenCodeWithoutSqlite(t *testing.T) {
	db := newOpenCodeDB(t, `{"access":"oc-tok"}`)
	t.Setenv("PATH", t.TempDir()) // no sqlite3 on the PATH
	r := (&OpenCode{DBPath: db, Base: "http://127.0.0.1:1"}).Fetch(context.Background())
	if r.Status != StatusUnconfigured || !strings.Contains(r.Message, "sqlite3") {
		t.Fatalf("status %s message %q", r.Status, r.Message)
	}
}
