package ui

import (
	"testing"
	"time"

	"usage-stats/internal/usage"
)

var now = time.Date(2030, 1, 7, 12, 0, 0, 0, time.Local)

func in(d time.Duration) *time.Time { t := now.Add(d); return &t }

func percent(p float64) *float64 { return &p }

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second:                  "<1m",
		12*time.Minute + 59*time.Second:   "12m",
		3 * time.Hour:                     "3h",
		3*time.Hour + 57*time.Minute:      "3h 57m",
		24*time.Hour + 5*time.Minute:      "1d",
		6*24*time.Hour + 23*time.Hour + 1: "6d 23h",
	} {
		if got := span(d); got != want {
			t.Errorf("span(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		amount         float64
		currency, want string
	}{
		{12.4, "USD", "$12.40"}, {0, "", "$0.00"}, {1234567.891, "USD", "$1,234,567.89"},
		{-123.456, "USD", "-$123.46"}, {1000, "EUR", "EUR 1,000.00"},
	} {
		if got := money(c.amount, c.currency); got != c.want {
			t.Errorf("money(%v, %q) = %q, want %q", c.amount, c.currency, got, c.want)
		}
	}
}

func TestLimitRow(t *testing.T) {
	r := &usage.Report{ID: "claude"}
	fiveHour := usage.Limit{ID: "s", Window: usage.WindowFiveHour, Percent: percent(33.9), ResetsAt: in(150 * time.Minute), WindowSeconds: 5 * 3600}

	got := limitRow(r, fiveHour, "5-hour", false, now)
	if got.percent != "33%" || got.when != "2h 30m" || got.elapsed != 0.5 {
		t.Errorf("got %+v", got)
	}
	if want := "50% of this window has passed. You're within pace."; got.meterTip != want {
		t.Errorf("meter tip %q, want %q", got.meterTip, want)
	}
	if want := "Resets 2030-01-07 14:30"; got.whenTip != want {
		t.Errorf("time tip %q, want %q", got.whenTip, want)
	}

	fiveHour.Percent = percent(80)
	if got := limitRow(r, fiveHour, "5-hour", false, now); got.meterTip != "50% of this window has passed. You're using it faster than it refills." {
		t.Errorf("meter tip %q", got.meterTip)
	}

	// A 5-hour window that has reset waits for the next request.
	fiveHour.ResetsAt = in(-5 * time.Minute)
	got = limitRow(r, fiveHour, "5-hour", true, now)
	if got.when != "11:55" || got.elapsed != -1 || got.whenTip != "Reset at 2030-01-07 11:55. The next window starts with your next request." {
		t.Errorf("after the reset: %+v", got)
	}

	got = limitRow(r, usage.Limit{ID: "w", Note: "not started"}, "Weekly", false, now)
	if got.percent != unknown || got.when != "not started" || got.elapsed != -1 {
		t.Errorf("without data: %+v", got)
	}
}

func TestCardNote(t *testing.T) {
	grants := []usage.ResetGrant{
		{Label: "Launch", Left: 1, Total: 1, EndsAt: in(48 * time.Hour)},
		{Label: "Gone", Left: 1, Total: 2, EndsAt: in(-time.Hour)},
	}
	limits := []usage.Limit{{ID: "s"}}
	for _, c := range []struct {
		name, want string
		good       bool
		report     usage.Report
	}{
		{"plan and balance", "Zen $12.40, Go", false, usage.Report{Plan: "Go", Balances: []usage.Balance{{Label: "Zen", Amount: 12.4, Currency: "USD"}}}},
		{"no resets", "no resets", false, usage.Report{Plan: "Pro", Resets: &usage.Resets{Eligible: true}}},
		{"a reset", "1 reset, use by 2030-01-09", true, usage.Report{Plan: "Pro", Resets: &usage.Resets{Eligible: true, Grants: grants}}},
		{"cooldown", "1 reset, next after 13:00", true, usage.Report{Resets: &usage.Resets{Eligible: true, Grants: grants, CooldownUntil: in(time.Hour)}}},
		{"not eligible", "Pro", false, usage.Report{Plan: "Pro", Resets: &usage.Resets{}}},
		{"stale", "Pro, as of 11:40", false, usage.Report{Plan: "Pro", Status: usage.StatusError, Limits: limits, UpdatedAt: *in(-20 * time.Minute)}},
	} {
		if c.report.Status == "" {
			c.report.Status = usage.StatusOK
		}
		got := newCard(&c.report, now)
		if got.note != c.want || got.noteGood != c.good {
			t.Errorf("%s: got %q (%v), want %q (%v)", c.name, got.note, got.noteGood, c.want, c.good)
		}
	}
}

func TestCompactRowWithoutLimit(t *testing.T) {
	for want, r := range map[string]usage.Report{
		"not signed in":           {Status: usage.StatusUnconfigured},
		"no data, next try 12:04": {Status: usage.StatusError, NextAt: *in(4 * time.Minute)},
		"no Go plan":              {Status: usage.StatusOK, Message: "no Go plan"},
		"no 5-hour limit":         {Status: usage.StatusOK},
	} {
		if got := compactRow(&r, now); got.note != want {
			t.Errorf("got %q, want %q", got.note, want)
		}
	}
}

func TestStatusLine(t *testing.T) {
	s := usage.Snapshot{Reports: []usage.Report{{UpdatedAt: *in(-time.Hour)}, {UpdatedAt: *in(-time.Minute)}}, NextRefresh: *in(2 * time.Minute)}
	if got := statusLine(s, "", now); got != "Updated 11:59, next 12:02" {
		t.Errorf("got %q", got)
	}
	if got := statusLine(s, "Next read: Claude at 12:01", now); got != "Next read: Claude at 12:01" {
		t.Errorf("with a notice: %q", got)
	}
	s.Refreshing = true
	if got := statusLine(s, "", now); got != "Refreshing" {
		t.Errorf("while refreshing: %q", got)
	}
	if got := statusLine(usage.Snapshot{}, "", now); got != "" {
		t.Errorf("before the first read: %q", got)
	}
}
