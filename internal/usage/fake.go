package usage

import (
	"context"
	"time"
)

// Fake returns fixed sample data without network calls. The app uses it when
// USAGE_STATS_FAKE=1, for tests and design work. With RateLimited, Claude
// looks the way it does after a 429: previous numbers, read 20 minutes ago,
// with a 5-hour window that has reset since.
type Fake struct {
	Provider    string
	RateLimited bool
	// NotInstalled reports the service as not installed (hidden).
	NotInstalled bool
}

func (f Fake) ID() string { return f.Provider }

func (f Fake) Fetch(context.Context) Report {
	now := time.Now()
	if f.NotInstalled {
		return Report{ID: f.Provider, Status: StatusNotInstalled, UpdatedAt: now}
	}
	at := func(d time.Duration) *time.Time { t := now.Add(d).Truncate(time.Minute); return &t }
	if f.Provider == "claude" && f.RateLimited {
		read := now.Add(-20 * time.Minute)
		return Report{
			ID: "claude", Name: "Claude Code", ShortName: "Claude", Plan: "Pro", Status: StatusError, Meter: DefaultMeter(), UpdatedAt: read,
			Message: "Rate limited by Anthropic. Next try at " + now.Add(4*time.Minute).Format("15:04") + ".",
			Limits: []Limit{
				{ID: "session", Label: "5-hour", Window: WindowFiveHour, Percent: ptr(81.0), ResetsAt: at(-5 * time.Minute), WindowSeconds: 5 * 3600},
				{ID: "weekly_all", Label: "Weekly", Window: WindowWeekly, Percent: ptr(6.0), ResetsAt: at(-time.Hour), WindowSeconds: 7 * 24 * 3600},
			},
			Resets: &Resets{Eligible: true},
		}
	}
	if f.Provider == "claude" {
		return Report{
			ID: "claude", Name: "Claude Code", ShortName: "Claude", Plan: "Pro", Status: StatusOK, Meter: DefaultMeter(), UpdatedAt: now,
			Link: "https://claude.ai/settings/usage",
			Limits: []Limit{
				{ID: "session", Label: "5-hour", Window: WindowFiveHour, Percent: ptr(33.0), ResetsAt: at(3*time.Hour + 29*time.Minute), WindowSeconds: 5 * 3600},
				{ID: "weekly_all", Label: "Weekly", Window: WindowWeekly, Percent: ptr(6.0), ResetsAt: at(6*24*time.Hour + 22*time.Hour), WindowSeconds: 7 * 24 * 3600},
				{ID: "weekly_scoped:Fable", Label: "Fable", Window: WindowWeekly, Percent: ptr(78.0), ResetsAt: at(6*24*time.Hour + 22*time.Hour), WindowSeconds: 7 * 24 * 3600},
			},
			Resets: &Resets{Eligible: true, Grants: []ResetGrant{{ID: "a", Label: "New model launch", Left: 0, Total: 1, EndsAt: at(85 * 24 * time.Hour)}}},
		}
	}
	return Report{
		ID: "opencode", Name: "OpenCode", ShortName: "OpenCode", Plan: "Go", Status: StatusOK, Meter: DefaultMeter(), UpdatedAt: now,
		Link: "https://opencode.ai/console",
		Limits: []Limit{
			{ID: "rolling", Label: "5-hour", Window: WindowFiveHour, Percent: ptr(12.0), ResetsAt: at(4 * time.Hour), WindowSeconds: 5 * 3600},
			{ID: "weekly", Label: "Weekly", Window: WindowWeekly, Percent: ptr(0.0), ResetsAt: at(6*24*time.Hour + 13*time.Hour), WindowSeconds: 7 * 24 * 3600},
			{ID: "monthly", Label: "Monthly", Window: WindowMonthly, Percent: ptr(93.0), ResetsAt: at(19*24*time.Hour + 9*time.Hour), WindowSeconds: 31 * 24 * 3600},
		},
		Balances: []Balance{{Label: "Zen", Amount: 12.40, Currency: "USD"}},
	}
}
