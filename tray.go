package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"usage-stats/internal/config"
	"usage-stats/internal/icon"
	"usage-stats/internal/usage"
)

// tray is the system tray icon, its menu and its tooltip.
type tray struct {
	item        *application.SystemTray
	onTop       *application.MenuItem
	allDesktops *application.MenuItem
	compact     *application.MenuItem

	lastIcon string
	lastTip  string
}

// newTray builds the tray. Its actions run off the GTK main loop, because
// some of them wait for KWin.
func newTray(app *application.App, s *AppService) *tray {
	settings := s.store.Settings()
	t := &tray{}
	menu := application.NewMenu()
	menu.Add("Toggle").OnClick(func(*application.Context) { go s.toggle() })
	menu.Add("Refresh now").OnClick(func(*application.Context) { s.poller.Refresh() })
	menu.Add("Reset window size").OnClick(func(*application.Context) { s.resetSize() })
	menu.AddSeparator()
	t.compact = menu.AddCheckbox("Compact", settings.Compact).OnClick(func(ctx *application.Context) {
		s.SetCompact(ctx.ClickedMenuItem().Checked())
	})
	t.onTop = menu.AddCheckbox("Always on top", settings.AlwaysOnTop).OnClick(func(ctx *application.Context) {
		on := ctx.ClickedMenuItem().Checked()
		s.updateSettings(func(c *config.Settings) { c.AlwaysOnTop = on })
	})
	t.allDesktops = menu.AddCheckbox("Show on all desktops", settings.AllDesktops).OnClick(func(ctx *application.Context) {
		on := ctx.ClickedMenuItem().Checked()
		s.updateSettings(func(c *config.Settings) { c.AllDesktops = on })
	})
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { go s.quit() })

	t.item = app.SystemTray.New()
	t.item.SetLabel(appName)
	t.item.SetIcon(icon.Rings(64, icon.NoData, icon.NoData))
	t.item.SetTooltip(appName)
	t.item.SetMenu(menu)
	t.item.OnClick(func() { go s.toggle() })
	return t
}

// syncChecks shows the settings in the menu checkboxes.
func (t *tray) syncChecks(settings config.Settings) {
	t.onTop.SetChecked(settings.AlwaysOnTop)
	t.allDesktops.SetChecked(settings.AllDesktops)
	t.compact.SetChecked(settings.Compact)
}

// update redraws the icon and the tooltip. Called from the poller only, so
// it needs no lock.
func (t *tray) update(snap usage.Snapshot) {
	outer, inner := trayRings(snap)
	tip := trayTooltip(snap)
	iconKey := fmt.Sprintf("%v/%v", outer, inner)
	if tip != t.lastTip {
		t.lastTip = tip
		t.item.SetTooltip(tip)
		// Wails publishes a new tooltip without the NewToolTip signal, which
		// is what makes Plasma read it again. Setting the label sends
		// NewTitle, and Plasma then re-reads the whole item, tooltip too.
		t.item.SetLabel(appName)
	}
	if iconKey != t.lastIcon {
		t.lastIcon = iconKey
		t.item.SetIcon(icon.Rings(64, outer, inner))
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
