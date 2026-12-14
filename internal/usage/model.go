// Package usage reads usage limits from each service and turns them into one
// shape for the UI.
package usage

import (
	"context"
	"time"
)

// Status of one provider's last read.
const (
	StatusOK           = "ok"
	StatusError        = "error"        // the last read failed; Limits may hold older data
	StatusUnconfigured = "unconfigured" // installed, but needs setup (a sign-in) before it can read anything
	StatusNotInstalled = "not_installed" // the service's CLI isn't on this machine; the report is not shown
)

// Window kinds. The 5-hour window is the one compact mode and the tray show.
const (
	WindowFiveHour = "five_hour"
	WindowWeekly   = "weekly"
	WindowMonthly  = "monthly"
)

// Levels, from the provider's Meter thresholds.
const (
	LevelNormal   = "normal"
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

// Limit is one usage window, such as the 5-hour session or the weekly limit.
type Limit struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Window is the kind of window: WindowFiveHour, WindowWeekly or WindowMonthly.
	Window string `json:"window"`
	// Percent used, 0-100. Nil when unknown.
	Percent *float64 `json:"percent"`
	// Level is how close Percent is to the limit (see Meter.Level).
	Level string `json:"level"`
	// ResetsAt is when the window refills. Nil when unknown.
	ResetsAt *time.Time `json:"resetsAt"`
	// WindowSeconds is the length of the window, used for the pace tick.
	// Zero when unknown.
	WindowSeconds int64 `json:"windowSeconds"`
	// Note replaces the reset line, for example when a window has not started.
	Note string `json:"note,omitempty"`
}

// NextReset is when the window refills next. For numbers read before a
// weekly or monthly reset that has since passed, it rolls on to the next
// reset: a month later for monthly windows, WindowSeconds later for weekly
// ones. A 5-hour window starts again only with the next request, so its
// time stays. frontend/src/lib/format.ts nextReset follows the same rule.
func (l Limit) NextReset(now time.Time) *time.Time {
	if l.ResetsAt == nil || l.ResetsAt.After(now) || l.Window == WindowFiveHour || l.WindowSeconds <= 0 {
		return l.ResetsAt
	}
	t := *l.ResetsAt
	for i := 0; i < 400 && !t.After(now); i++ {
		if l.Window == WindowMonthly {
			t = t.AddDate(0, 1, 0)
		} else {
			t = t.Add(time.Duration(l.WindowSeconds) * time.Second)
		}
	}
	return &t
}

// ResetGrant is one batch of manual limit resets that the account was given.
type ResetGrant struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	Left      int        `json:"left"`
	Total     int        `json:"total"`
	EndsAt    *time.Time `json:"endsAt"`
	UsableNow bool       `json:"usableNow"`
	Paused    bool       `json:"paused"`
	// Clears lists the limit ids a reset refills (for example five_hour).
	Clears []string `json:"clears"`
}

// Resets describes manual limit resets ("Limit resets" in the Claude usage
// screen).
type Resets struct {
	Eligible bool         `json:"eligible"`
	Reason   string       `json:"reason,omitempty"`
	Grants   []ResetGrant `json:"grants"`
	// CooldownUntil is set when a reset was used and the next one must wait.
	CooldownUntil *time.Time `json:"cooldownUntil"`
}

// Available counts the resets that can be used now and returns the soonest
// expiry among them.
func (r *Resets) Available(now time.Time) (left int, firstExpiry *time.Time) {
	if r == nil || !r.Eligible {
		return 0, nil
	}
	for _, g := range r.Grants {
		if g.Paused || g.Left <= 0 || (g.EndsAt != nil && !g.EndsAt.After(now)) {
			continue
		}
		left += g.Left
		if g.EndsAt != nil && (firstExpiry == nil || g.EndsAt.Before(*firstExpiry)) {
			firstExpiry = g.EndsAt
		}
	}
	return left, firstExpiry
}

// Balance is a prepaid credit balance, such as OpenCode Zen.
type Balance struct {
	Label    string  `json:"label"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// Meter holds the thresholds for the warning and critical colours.
type Meter struct {
	Warning  float64 `json:"warning"`
	Critical float64 `json:"critical"`
}

// Level says how close a percentage is to the limit.
func (m Meter) Level(percent float64) string {
	switch {
	case percent >= m.Critical:
		return LevelCritical
	case percent >= m.Warning:
		return LevelWarning
	}
	return LevelNormal
}

// Report is one provider's current state.
type Report struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ShortName is used where space is tight: compact mode and the tray.
	ShortName string    `json:"shortName"`
	Plan      string    `json:"plan"`
	Status    string    `json:"status"`
	Message   string    `json:"message,omitempty"`
	Limits    []Limit   `json:"limits"`
	Resets    *Resets   `json:"resets"`
	Balances  []Balance `json:"balances"`
	Link      string    `json:"link,omitempty"`
	Meter     Meter     `json:"meter"`
	UpdatedAt time.Time `json:"updatedAt"`
	// NextAt is when the poller reads this provider next.
	NextAt time.Time `json:"nextAt"`
}

// FiveHour returns the 5-hour limit, if the report has one.
func (r *Report) FiveHour() *Limit {
	for i := range r.Limits {
		if r.Limits[i].Window == WindowFiveHour {
			return &r.Limits[i]
		}
	}
	return nil
}

// Stale says the numbers are from an earlier read: this one failed.
func (r *Report) Stale() bool { return r.Status != StatusOK && len(r.Limits) > 0 }

// setLevels fills each limit's Level from the meter.
func (r *Report) setLevels() {
	for i, l := range r.Limits {
		r.Limits[i].Level = LevelNormal
		if l.Percent != nil {
			r.Limits[i].Level = r.Meter.Level(*l.Percent)
		}
	}
}

// Provider reads one service.
type Provider interface {
	ID() string
	Fetch(ctx context.Context) Report
}

// Snapshot is everything the UI shows.
type Snapshot struct {
	// Reports of the installed services; a service that isn't installed is
	// left out.
	Reports     []Report  `json:"reports"`
	Refreshing  bool      `json:"refreshing"`
	NextRefresh time.Time `json:"nextRefresh"`
	// Checked is true once every service has been looked at, so an empty
	// Reports means none is installed.
	Checked bool `json:"checked"`
}

func DefaultMeter() Meter { return Meter{Warning: 75, Critical: 90} }

func ptr[T any](v T) *T { return &v }
