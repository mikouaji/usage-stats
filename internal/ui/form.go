package ui

import (
	"strconv"

	"usage-stats/internal/config"
	"usage-stats/internal/wayland"
)

// form is the settings page: the settings as they will be after Save.
type form struct {
	draft config.Settings
	err   string // why saving failed

	minutes string // the refresh interval, as typed
	caret   int    // where the next digit goes
	all     bool   // everything is selected
}

func newForm(s config.Settings) *form {
	f := &form{draft: s, minutes: strconv.Itoa(s.RefreshMinutes)}
	f.toEnd()
	return f
}

// merge takes over what changed elsewhere, such as in the tray menu.
func (f *form) merge(before, after config.Settings) {
	if before.AlwaysOnTop != after.AlwaysOnTop {
		f.draft.AlwaysOnTop = after.AlwaysOnTop
	}
	if before.AllDesktops != after.AllDesktops {
		f.draft.AllDesktops = after.AllDesktops
	}
}

// settings is what the form says. An empty interval stays as it was.
func (f *form) settings(now config.Settings) config.Settings {
	out := f.draft
	out.RefreshMinutes = now.RefreshMinutes
	if n, err := strconv.Atoi(f.minutes); err == nil {
		out.RefreshMinutes = max(n, config.MinRefreshMinutes)
	}
	return config.Normalize(out)
}

func (f *form) toEnd()     { f.caret, f.all = len(f.minutes), false }
func (f *form) selectAll() { f.caret, f.all = len(f.minutes), true }

// key edits the refresh interval.
func (f *form) key(k wayland.KeyCode) {
	if d, ok := k.Digit(); ok {
		f.erase()
		if len(f.minutes) < 2 {
			f.minutes = f.minutes[:f.caret] + string(d) + f.minutes[f.caret:]
			f.caret++
		}
		return
	}
	switch k {
	case wayland.KeyBackspace:
		if !f.erase() && f.caret > 0 {
			f.minutes = f.minutes[:f.caret-1] + f.minutes[f.caret:]
			f.caret--
		}
	case wayland.KeyDelete:
		if !f.erase() && f.caret < len(f.minutes) {
			f.minutes = f.minutes[:f.caret] + f.minutes[f.caret+1:]
		}
	case wayland.KeyLeft:
		f.caret, f.all = max(f.caret-1, 0), false
	case wayland.KeyRight:
		f.caret, f.all = min(f.caret+1, len(f.minutes)), false
	case wayland.KeyUp:
		f.step(1)
	case wayland.KeyDown:
		f.step(-1)
	}
}

// erase empties the field when everything in it is selected.
func (f *form) erase() bool {
	if !f.all {
		return false
	}
	f.minutes, f.caret, f.all = "", 0, false
	return true
}

func (f *form) step(by int) {
	n, _ := strconv.Atoi(f.minutes)
	f.minutes = strconv.Itoa(min(max(n+by, config.MinRefreshMinutes), config.MaxRefreshMinutes))
	f.toEnd()
}
