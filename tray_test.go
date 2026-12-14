package main

import (
	"testing"
	"time"

	"usage-stats/internal/icon"
	"usage-stats/internal/usage"
)

func TestTrayTooltip(t *testing.T) {
	at := time.Date(2026, 12, 14, 15, 13, 0, 0, time.Local)
	p := func(v float64) *float64 { return &v }
	snap := usage.Snapshot{Reports: []usage.Report{
		{ID: "claude", ShortName: "Claude", Status: usage.StatusOK, Limits: []usage.Limit{
			{ID: "session", Window: usage.WindowFiveHour, Percent: p(33.8), ResetsAt: &at},
			{ID: "weekly_all", Window: usage.WindowWeekly, Percent: p(6)}}},
		{ID: "opencode", ShortName: "OpenCode", Status: usage.StatusOK, Limits: []usage.Limit{
			{ID: "rolling", Window: usage.WindowFiveHour, Percent: p(0), Note: "not started"}}},
	}}
	want := "Claude 33%, resets 15:13\nOpenCode 0%, not started"
	if got := trayTooltip(snap); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	snap.Reports[0] = usage.Report{ID: "claude", ShortName: "Claude", Status: usage.StatusError}
	snap.Reports[1].Status = usage.StatusError
	snap.Reports[1].UpdatedAt = time.Date(2026, 12, 14, 12, 5, 0, 0, time.Local)
	want = "Claude: no data\nOpenCode 0%, not started (as of 12:05)"
	if got := trayTooltip(snap); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTrayRings(t *testing.T) {
	p := func(v float64) *float64 { return &v }
	snap := usage.Snapshot{Reports: []usage.Report{
		{ID: "claude", Limits: []usage.Limit{{Window: usage.WindowFiveHour, Percent: p(80), Level: usage.LevelWarning}}},
		{ID: "opencode", Limits: []usage.Limit{{Window: usage.WindowWeekly, Percent: p(10)}}},
	}}
	outer, inner := trayRings(snap)
	if outer.Fraction != 0.8 || outer.Level != icon.LevelWarning {
		t.Errorf("outer %+v", outer)
	}
	if inner != icon.NoData {
		t.Errorf("inner %+v, want no data (no 5-hour limit)", inner)
	}

	// Once checked, a service that isn't installed has no ring.
	snap.Checked = true
	snap.Reports = snap.Reports[:1]
	if _, inner := trayRings(snap); inner != icon.Hidden {
		t.Errorf("inner %+v, want hidden (OpenCode not installed)", inner)
	}
}

func TestTrayTooltipNotSignedInAndNothingFound(t *testing.T) {
	snap := usage.Snapshot{Checked: true, Reports: []usage.Report{
		{ID: "opencode", ShortName: "OpenCode", Status: usage.StatusUnconfigured},
	}}
	if got := trayTooltip(snap); got != "OpenCode: not signed in" {
		t.Errorf("got %q", got)
	}
	if got := trayTooltip(usage.Snapshot{Checked: true}); got != "Neither Claude Code nor OpenCode found" {
		t.Errorf("got %q", got)
	}
}
