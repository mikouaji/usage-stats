package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"usage-stats/internal/config"
	"usage-stats/internal/usage"
)

const cliHelp = `usage-stats: Claude Code and OpenCode usage limits.

Usage:
  usage-stats                     start the tray app
  usage-stats status [flags]      print the limits and exit (no window)

Flags for status:
  --json             print JSON (schema below) instead of text
  --max-age DURATION reuse numbers younger than this (default: the app's
                     refresh interval; minimum 1m)
  --cached           never contact the services; print what is cached

status shares its cache and rate-limit back-off with the running app
(~/.cache/usage-stats/state.json), so calling it often does not add
requests: numbers younger than --max-age, or a service waiting after a
rate limit, come from the cache.

Exit codes: 0 numbers printed, 1 no numbers for any service, 2 bad
arguments.

A service whose CLI isn't installed is left out; one that is installed
but not signed in has "status": "unconfigured" and a "message".

JSON: {"schema":1, "generatedAt", "providers":[{"id", "name", "plan"?,
"status": "ok"|"error"|"unconfigured", "message"?, "stale", "asOf",
"nextReadAt", "limits":[{"id", "label", "window":
"five_hour"|"weekly"|"monthly", "percentUsed", "level":
"normal"|"warning"|"critical", "resetsAt", "resetsInSeconds", "note"?}],
"limitResets"?:{"available", "firstExpiry"}, "balances"?:[{"label",
"amount", "currency"}]}]}   (? = left out when empty)
See llms.txt for what each field means.
`

// cliSchema is the version of the JSON shape. Bump it on breaking changes.
const cliSchema = 1

// runCLI handles the command line before the app starts. It reports
// whether it handled it, and the exit code.
func runCLI(args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "status":
		return true, runStatus(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, cliHelp)
		return true, 0
	case "--autostart":
		return false, 0
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], cliHelp)
	return true, 2
}

func runStatus(args []string, stdout, stderr io.Writer) int {
	store, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "usage-stats: config: %v (using defaults)\n", err)
	}
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "")
	cachedOnly := fs.Bool("cached", false, "")
	maxAge := fs.Duration("max-age", store.Settings().RefreshInterval(), "")
	fs.Usage = func() { fmt.Fprint(stdout, cliHelp) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	providers, cache := newProviders()
	poller := usage.NewPoller(providers, func() time.Duration { return store.Settings().RefreshInterval() }, cache, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	snap := poller.Collect(ctx, max(*maxAge, usage.ManualGap), *cachedOnly)

	out := cliOutput(snap, time.Now())
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	} else {
		printText(stdout, out, snap.Checked)
	}
	for _, p := range out.Providers {
		if len(p.Limits) > 0 || len(p.Balances) > 0 {
			return 0
		}
	}
	return 1
}

// ---- The JSON shape: a stable contract for scripts and agents ----

type cliSnapshot struct {
	Schema      int           `json:"schema"`
	GeneratedAt time.Time     `json:"generatedAt"`
	Providers   []cliProvider `json:"providers"`
}

type cliProvider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Plan    string `json:"plan,omitempty"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// Stale: this read failed and the numbers are from AsOf.
	Stale       bool            `json:"stale"`
	AsOf        time.Time       `json:"asOf"`
	NextReadAt  time.Time       `json:"nextReadAt"`
	Limits      []cliLimit      `json:"limits"`
	LimitResets *cliResets      `json:"limitResets,omitempty"`
	Balances    []usage.Balance `json:"balances,omitempty"`
}

type cliLimit struct {
	ID              string     `json:"id"`
	Label           string     `json:"label"`
	Window          string     `json:"window"`
	PercentUsed     *float64   `json:"percentUsed"`
	Level           string     `json:"level"`
	ResetsAt        *time.Time `json:"resetsAt"`
	ResetsInSeconds *int64     `json:"resetsInSeconds"`
	Note            string     `json:"note,omitempty"`
}

type cliResets struct {
	Available   int        `json:"available"`
	FirstExpiry *time.Time `json:"firstExpiry"`
}

func cliOutput(snap usage.Snapshot, now time.Time) cliSnapshot {
	out := cliSnapshot{Schema: cliSchema, GeneratedAt: now.UTC(), Providers: []cliProvider{}}
	for _, r := range snap.Reports {
		p := cliProvider{
			ID: r.ID, Name: r.Name, Plan: r.Plan, Status: r.Status, Message: r.Message,
			Stale: r.Stale(), AsOf: r.UpdatedAt.UTC(), NextReadAt: r.NextAt.UTC(),
			Limits: []cliLimit{}, Balances: r.Balances,
		}
		for _, l := range r.Limits {
			limit := cliLimit{ID: l.ID, Label: l.Label, Window: l.Window, PercentUsed: l.Percent, Level: l.Level, Note: l.Note}
			if next := l.NextReset(now); next != nil {
				at := next.UTC()
				secondsLeft := max(int64(at.Sub(now).Seconds()), 0)
				limit.ResetsAt, limit.ResetsInSeconds = &at, &secondsLeft
			}
			p.Limits = append(p.Limits, limit)
		}
		if r.Resets != nil && r.Resets.Eligible {
			left, first := r.Resets.Available(now)
			p.LimitResets = &cliResets{Available: left, FirstExpiry: first}
		}
		out.Providers = append(out.Providers, p)
	}
	return out
}

// ---- Text ----

func printText(w io.Writer, s cliSnapshot, checked bool) {
	switch {
	case len(s.Providers) == 0 && checked:
		fmt.Fprintln(w, "Neither Claude Code nor OpenCode was found on this machine.")
		return
	case len(s.Providers) == 0:
		fmt.Fprintln(w, "No usage data yet. Run without --cached, or start the app.")
		return
	}
	for i, p := range s.Providers {
		if i > 0 {
			fmt.Fprintln(w)
		}
		head := p.Name
		if p.Plan != "" {
			head += " (" + p.Plan + ")"
		}
		if p.Stale {
			head += ", as of " + p.AsOf.Local().Format("15:04")
		}
		fmt.Fprintln(w, head)
		if p.Message != "" {
			fmt.Fprintln(w, "  "+p.Message)
		}
		width := 0
		for _, l := range p.Limits {
			width = max(width, len(l.Label))
		}
		for _, l := range p.Limits {
			pct := "   —"
			if l.PercentUsed != nil {
				pct = fmt.Sprintf("%3.0f%%", math.Floor(*l.PercentUsed))
			}
			line := fmt.Sprintf("  %-*s %s", width, l.Label, pct)
			switch {
			case l.ResetsAt != nil && *l.ResetsInSeconds > 0:
				line += fmt.Sprintf("  resets %s (in %s)", l.ResetsAt.Local().Format("2006-01-02 15:04"), humanDuration(*l.ResetsInSeconds))
			case l.ResetsAt != nil:
				line += "  reset at " + l.ResetsAt.Local().Format("2006-01-02 15:04")
			case l.Note != "":
				line += "  " + l.Note
			}
			fmt.Fprintln(w, line)
		}
		if r := p.LimitResets; r != nil {
			line := fmt.Sprintf("  Limit resets: %d", r.Available)
			if r.Available > 0 && r.FirstExpiry != nil {
				line += ", use by " + r.FirstExpiry.Local().Format("2006-01-02")
			}
			fmt.Fprintln(w, line)
		}
		for _, b := range p.Balances {
			fmt.Fprintf(w, "  %s balance: %s\n", b.Label, money(b.Amount, b.Currency))
		}
	}
}

// humanDuration is "3h 29m", "6d 21h", "12m" or "<1m".
func humanDuration(seconds int64) string {
	total := seconds / 60
	days, hours, minutes := total/1440, (total%1440)/60, total%60
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case days > 0:
		return fmt.Sprintf("%dd", days)
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	}
	return "<1m"
}

func money(amount float64, currency string) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	if currency == "" || strings.EqualFold(currency, "USD") {
		return fmt.Sprintf("%s$%.2f", sign, amount)
	}
	return fmt.Sprintf("%s%.2f %s", sign, amount, currency)
}
