package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCLIStatusJSON(t *testing.T) {
	t.Setenv("USAGE_STATS_FAKE", "1")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out, errOut bytes.Buffer
	handled, code := runCLI([]string{"status", "--json"}, &out, &errOut)
	if !handled || code != 0 {
		t.Fatalf("handled %v code %d stderr %s", handled, code, errOut.String())
	}
	var s cliSnapshot
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.Schema != 1 || len(s.Providers) != 2 {
		t.Fatalf("snapshot %+v", s)
	}
	claude := s.Providers[0]
	if claude.ID != "claude" || claude.LimitResets == nil || len(claude.Limits) != 3 {
		t.Errorf("claude %+v", claude)
	}
	if l := claude.Limits[0]; l.Window != "five_hour" || l.PercentUsed == nil || l.ResetsInSeconds == nil || *l.ResetsInSeconds <= 0 {
		t.Errorf("5-hour limit %+v", l)
	}
	if oc := s.Providers[1]; len(oc.Balances) != 1 || oc.Balances[0].Amount != 12.40 {
		t.Errorf("opencode %+v", oc)
	}
}

func TestCLIStaleText(t *testing.T) {
	t.Setenv("USAGE_STATS_FAKE", "ratelimited")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out bytes.Buffer
	_, code := runCLI([]string{"status"}, &out, &out)
	text := out.String()
	if code != 0 || !strings.Contains(text, "as of") || !strings.Contains(text, "Rate limited") {
		t.Errorf("code %d text:\n%s", code, text)
	}
	// The weekly window that reset since the read shows its next reset.
	if !strings.Contains(text, "Weekly") || strings.Contains(strings.SplitN(text[strings.Index(text, "Weekly"):], "\n", 2)[0], "reset at") {
		t.Errorf("weekly line not rolled forward:\n%s", text)
	}
}

func TestCLIArgs(t *testing.T) {
	var out bytes.Buffer
	if handled, _ := runCLI(nil, &out, &out); handled {
		t.Error("no args must start the app")
	}
	if handled, _ := runCLI([]string{"--autostart"}, &out, &out); handled {
		t.Error("--autostart must start the app")
	}
	if _, code := runCLI([]string{"status", "--nope"}, &out, &out); code != 2 {
		t.Errorf("bad flag exit %d", code)
	}
	if _, code := runCLI([]string{"frob"}, &out, &out); code != 2 {
		t.Errorf("unknown command exit %d", code)
	}
	if _, code := runCLI([]string{"status", "--help"}, &out, &out); code != 0 {
		t.Errorf("status --help exit %d, want 0", code)
	}
}

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		amount   float64
		currency string
		want     string
	}{{12.4, "USD", "$12.40"}, {-1, "USD", "-$1.00"}, {3, "EUR", "3.00 EUR"}} {
		if got := money(c.amount, c.currency); got != c.want {
			t.Errorf("money(%v, %q) = %q, want %q", c.amount, c.currency, got, c.want)
		}
	}
}

func TestCLIHidesNotInstalled(t *testing.T) {
	t.Setenv("USAGE_STATS_FAKE", "claudeonly")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out bytes.Buffer
	_, code := runCLI([]string{"status", "--json"}, &out, &out)
	var s cliSnapshot
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if code != 0 || len(s.Providers) != 1 || s.Providers[0].ID != "claude" {
		t.Errorf("code %d providers %+v", code, s.Providers)
	}
}
