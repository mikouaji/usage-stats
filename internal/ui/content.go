package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"usage-stats/internal/usage"
)

// content is everything the window says about the limits, worked out from a
// snapshot, so that drawing it takes no decisions.
type content struct {
	status  string // in the title bar
	cards   []card
	compact []row  // the 5-hour limit of each service
	empty   string // shown when there are no cards
}

// card is one service.
type card struct {
	name, link string
	note       string // the right side of the header, such as "Zen $12.40, Go"
	noteTip    string
	noteGood   bool // a limit reset is waiting to be used
	message    string
	failed     bool // message is an error
	rows       []row
}

// row is one limit, or a note in its place.
type row struct {
	id       string
	label    string
	labelTip string

	percent  string  // "33%", or a dash when unknown
	used     float64 // the filled share of the bar
	level    string
	elapsed  float64 // the share of the window that has passed, -1 when unknown
	meterTip string
	when     string // the time left, or a note
	whenTip  string
	stale    bool // the numbers are from an earlier read

	note    string // set when there is no limit to show
	noteTip string
}

const unknown = "—"

func newContent(s usage.Snapshot, notice string, now time.Time) content {
	c := content{status: statusLine(s, notice, now)}
	if len(s.Reports) == 0 {
		c.empty = "Reading your limits"
		if s.Checked {
			c.empty = "Neither Claude Code nor OpenCode was found. Install and sign in to one of them; it shows up here by itself."
		}
	}
	for i := range s.Reports {
		c.cards = append(c.cards, newCard(&s.Reports[i], now))
		c.compact = append(c.compact, compactRow(&s.Reports[i], now))
	}
	return c
}

func statusLine(s usage.Snapshot, notice string, now time.Time) string {
	if s.Refreshing {
		return "Refreshing"
	}
	if notice != "" {
		return notice
	}
	var last time.Time
	for _, r := range s.Reports {
		if r.UpdatedAt.After(last) {
			last = r.UpdatedAt
		}
	}
	if last.IsZero() {
		return ""
	}
	line := "Updated " + clock(last)
	if s.NextRefresh.After(now) {
		line += ", next " + clock(s.NextRefresh)
	}
	return line
}

func newCard(r *usage.Report, now time.Time) card {
	c := card{name: r.Name, link: r.Link, message: r.Message, failed: r.Status == usage.StatusError}

	// Balances, then Claude's limit resets in place of its plan.
	var notes []string
	for _, b := range r.Balances {
		notes = append(notes, b.Label+" "+money(b.Amount, b.Currency))
	}
	if r.Resets != nil && r.Resets.Eligible {
		left, expiry := r.Resets.Available(now)
		notes = append(notes, resetsNote(r.Resets, left, expiry, now))
		c.noteGood = left > 0
	} else if r.Plan != "" {
		notes = append(notes, r.Plan)
	}
	if r.Stale() && !r.UpdatedAt.IsZero() {
		notes = append(notes, "as of "+clock(r.UpdatedAt))
	}
	c.note = strings.Join(notes, ", ")

	var tips []string
	if r.Plan != "" {
		tips = append(tips, "Plan: "+r.Plan)
	}
	if r.Resets != nil {
		for _, g := range r.Resets.Grants {
			tips = append(tips, fmt.Sprintf("%s: %d of %d left", g.Label, g.Left, g.Total))
		}
	}
	c.noteTip = strings.Join(tips, "\n")

	for _, l := range r.Limits {
		c.rows = append(c.rows, limitRow(r, l, l.Label, r.Stale(), now))
	}
	return c
}

// resetsNote is "no resets", or "1 reset, use by 2030-03-01".
func resetsNote(r *usage.Resets, left int, expiry *time.Time, now time.Time) string {
	note := fmt.Sprintf("%d resets", left)
	switch left {
	case 0:
		note = "no resets"
	case 1:
		note = "1 reset"
	}
	if r.CooldownUntil != nil && r.CooldownUntil.After(now) {
		return note + ", next after " + clock(*r.CooldownUntil)
	}
	if expiry != nil {
		return note + ", use by " + expiry.Local().Format(time.DateOnly)
	}
	return note
}

func compactRow(r *usage.Report, now time.Time) row {
	if l := r.FiveHour(); l != nil {
		return limitRow(r, *l, r.ShortName, r.Status != usage.StatusOK, now)
	}
	out := row{id: r.ID, label: r.ShortName, noteTip: r.Message}
	switch {
	case r.Status == usage.StatusUnconfigured:
		out.note = "not signed in"
	case r.Status != usage.StatusOK:
		out.note = "no data, next try " + clock(r.NextAt)
	case r.Message != "":
		out.note = r.Message
	default:
		out.note = "no 5-hour limit"
	}
	return out
}

func limitRow(r *usage.Report, l usage.Limit, label string, stale bool, now time.Time) row {
	out := row{
		id: r.ID + "/" + l.ID, label: label, labelTip: l.Label, percent: unknown,
		level: l.Level, elapsed: -1, when: l.Note, stale: stale,
	}
	if l.Percent != nil {
		out.percent = strconv.Itoa(int(math.Floor(*l.Percent))) + "%"
		out.used = min(max(*l.Percent/100, 0), 1)
	}
	resets := l.NextReset(now)
	if resets == nil {
		return out
	}
	if !resets.After(now) {
		out.when = clock(*resets)
		out.whenTip = "Reset at " + dateTime(*resets) + ". The next window starts with your next request."
		return out
	}
	left := resets.Sub(now)
	out.when = span(left)
	out.whenTip = "Resets " + dateTime(*resets)
	if l.WindowSeconds <= 0 {
		return out
	}
	out.elapsed = max(1-left.Seconds()/float64(l.WindowSeconds), 0)
	pace := "You're within pace."
	if l.Percent != nil && *l.Percent/100 > out.elapsed+0.02 {
		pace = "You're using it faster than it refills."
	}
	out.meterTip = fmt.Sprintf("%.0f%% of this window has passed. %s", math.Round(out.elapsed*100), pace)
	return out
}

// clock is 14:59, in local time.
func clock(t time.Time) string { return t.Local().Format("15:04") }

// dateTime is 2030-01-14 14:59, in local time.
func dateTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

// span is a time left with its two largest units: "6d 23h", "3h 57m", "12m"
// or "<1m".
func span(d time.Duration) string {
	minutes := int(d / time.Minute)
	days, hours, rest := minutes/(24*60), minutes/60%24, minutes%60
	two := func(a int, unitA string, b int, unitB string) string {
		if b == 0 {
			return strconv.Itoa(a) + unitA
		}
		return strconv.Itoa(a) + unitA + " " + strconv.Itoa(b) + unitB
	}
	switch {
	case minutes < 1:
		return "<1m"
	case days > 0:
		return two(days, "d", hours, "h")
	case hours > 0:
		return two(hours, "h", rest, "m")
	}
	return strconv.Itoa(rest) + "m"
}

// money is $1,234.50, or the amount after the code of another currency.
func money(amount float64, currency string) string {
	digits := strconv.FormatFloat(math.Abs(amount), 'f', 2, 64)
	for i := len(digits) - 6; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	sign := ""
	if amount < 0 {
		sign = "-"
	}
	if currency == "" || currency == "USD" {
		return sign + "$" + digits
	}
	return sign + currency + " " + digits
}
