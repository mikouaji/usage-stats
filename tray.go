package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/godbus/dbus/v5"

	"usage-stats/internal/config"
	"usage-stats/internal/icon"
	"usage-stats/internal/tray"
	"usage-stats/internal/usage"
)

// Menu entries with a check mark.
const (
	menuCompact     = "Compact"
	menuOnTop       = "Always on top"
	menuAllDesktops = "Show on all desktops"
)

const trayIconSize = 64

// trayIcon is the system tray icon, its menu and its tooltip.
type trayIcon struct {
	*tray.Tray
	lastIcon [2]icon.Ring
	lastTip  string
}

func newTrayIcon(bus *dbus.Conn, a *app) (*trayIcon, error) {
	settings := a.store.Settings()
	t := &trayIcon{lastIcon: [2]icon.Ring{icon.NoData, icon.NoData}, lastTip: trayTooltip(usage.Snapshot{})}
	// The tray calls from its own goroutines.
	flip := func(setting func(*config.Settings) *bool) func() {
		return func() {
			a.main.add(func() {
				a.updateSettings(func(c *config.Settings) { on := setting(c); *on = !*on })
			})
		}
	}
	var err error
	t.Tray, err = tray.New(bus, tray.Options{
		ID: "usage-stats", Title: appName, Tooltip: t.lastTip,
		Icon:     icon.Rings(trayIconSize, icon.NoData, icon.NoData),
		Activate: a.toggleSoon,
		Menu: []tray.Entry{
			{Label: "Toggle", Click: a.toggleSoon},
			{Label: "Refresh now", Click: func() { a.poller.Refresh() }},
			{Label: "Reset window size", Click: func() { a.main.add(a.resetSize) }},
			{},
			{Label: menuCompact, Checkable: true, Checked: settings.Compact, Click: flip(func(c *config.Settings) *bool { return &c.Compact })},
			{Label: menuOnTop, Checkable: true, Checked: settings.AlwaysOnTop, Click: flip(func(c *config.Settings) *bool { return &c.AlwaysOnTop })},
			{Label: menuAllDesktops, Checkable: true, Checked: settings.AllDesktops, Click: flip(func(c *config.Settings) *bool { return &c.AllDesktops })},
			{},
			{Label: "Quit", Click: func() { a.main.add(a.quitSoon) }},
		},
	})
	return t, err
}

// syncChecks shows the settings in the menu's check marks.
func (t *trayIcon) syncChecks(settings config.Settings) {
	t.SetChecked(menuCompact, settings.Compact)
	t.SetChecked(menuOnTop, settings.AlwaysOnTop)
	t.SetChecked(menuAllDesktops, settings.AllDesktops)
}

// update shows new numbers in the icon and the tooltip.
func (t *trayIcon) update(snap usage.Snapshot) {
	outer, inner := trayRings(snap)
	if rings := [2]icon.Ring{outer, inner}; rings != t.lastIcon {
		t.lastIcon = rings
		t.SetIcon(icon.Rings(trayIconSize, outer, inner))
	}
	if tip := trayTooltip(snap); tip != t.lastTip {
		t.lastTip = tip
		t.SetTooltip(tip)
	}
}

// trayRings is the icon: the outer ring is the Claude 5-hour usage, the
// inner ring the OpenCode 5-hour usage. A service that isn't installed
// (not in the snapshot once it is checked) has no ring.
func trayRings(snap usage.Snapshot) (outer, inner icon.Ring) {
	outer, inner = icon.NoData, icon.NoData
	if snap.Checked {
		outer, inner = icon.Hidden, icon.Hidden
	}
	for _, r := range snap.Reports {
		ring := icon.NoData
		if l := r.FiveHour(); l != nil && l.Percent != nil {
			ring = icon.Ring{Fraction: math.Min(*l.Percent/100, 1), Level: iconLevel[l.Level]}
		}
		switch r.ID {
		case "claude":
			outer = ring
		case "opencode":
			inner = ring
		}
	}
	return outer, inner
}

var iconLevel = map[string]icon.Level{
	usage.LevelNormal:   icon.LevelNormal,
	usage.LevelWarning:  icon.LevelWarning,
	usage.LevelCritical: icon.LevelCritical,
}

// trayTooltip is one line per provider with its 5-hour usage, shown under
// the app name when the pointer rests on the tray icon:
//
//	Claude 33%, resets 15:13
//	OpenCode 12%, resets 15:44
func trayTooltip(snap usage.Snapshot) string {
	var lines []string
	for _, r := range snap.Reports {
		l := r.FiveHour()
		switch {
		case l != nil && l.Percent != nil:
			line := fmt.Sprintf("%s %.0f%%", r.ShortName, math.Floor(*l.Percent))
			if l.ResetsAt != nil {
				line += ", resets " + l.ResetsAt.Local().Format("15:04")
			} else if l.Note != "" {
				line += ", " + l.Note
			}
			if r.Stale() {
				line += " (as of " + r.UpdatedAt.Local().Format("15:04") + ")"
			}
			lines = append(lines, line)
		case r.Status == usage.StatusUnconfigured:
			lines = append(lines, r.ShortName+": not signed in")
		case r.Status != usage.StatusOK:
			lines = append(lines, r.ShortName+": no data")
		default:
			lines = append(lines, r.ShortName+": no 5-hour limit")
		}
	}
	if len(lines) == 0 && snap.Checked {
		return "Neither Claude Code nor OpenCode found"
	}
	if len(lines) == 0 {
		return "Reading your limits"
	}
	return strings.Join(lines, "\n")
}
