package ui

import (
	"errors"
	"image"
	"os/exec"
	"strings"
	"testing"

	"usage-stats/internal/config"
	"usage-stats/internal/usage"
	"usage-stats/internal/wayland"
)

// fakeWindow notes what the view asks of its window.
type fakeWindow struct {
	moved   bool
	resized wayland.Edge
	cursor  wayland.Cursor
	tip     image.Point // the size of the open tooltip
}

func (w *fakeWindow) Redraw()                    {}
func (w *fakeWindow) StartMove()                 { w.moved = true }
func (w *fakeWindow) StartResize(e wayland.Edge) { w.resized = e }
func (w *fakeWindow) SetCursor(c wayland.Cursor) { w.cursor = c }
func (w *fakeWindow) HideTooltip()               { w.tip = image.Point{} }
func (w *fakeWindow) ShowTooltip(_, _, width, height int, draw wayland.DrawFunc) {
	w.tip = image.Pt(width, height)
	draw(image.NewRGBA(image.Rect(0, 0, width, height)), 1)
}

// screen is a view in a fake window, with the settings the user would have.
type screen struct {
	*View
	t        *testing.T
	win      *fakeWindow
	settings config.Settings
	opened   string
	hidden   bool
	saveErr  error
}

func newScreen(t *testing.T, fake ...usage.Fake) *screen {
	t.Helper()
	if _, err := exec.LookPath("fc-match"); err != nil {
		t.Skip("needs fontconfig")
	}
	s := &screen{t: t, win: &fakeWindow{}, settings: config.Defaults().Settings}
	apply := func(in config.Settings) {
		s.settings = in
		s.SetSettings(in)
	}
	v, err := New(Actions{
		Refresh:    func() []string { return []string{"claude"} },
		SetCompact: func(on bool) { in := s.settings; in.Compact = on; apply(in) },
		SaveSettings: func(in config.Settings) error {
			if s.saveErr == nil {
				apply(in)
			}
			return s.saveErr
		},
		Open: func(url string) { s.opened = url },
		Hide: func() { s.hidden = true },
		Quit: func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.View = v
	v.Attach(s.win)
	v.SetSettings(s.settings)
	snap := usage.Snapshot{Checked: true}
	for _, f := range fake {
		snap.Reports = append(snap.Reports, f.Fetch(t.Context()))
	}
	v.SetSnapshot(snap)
	s.paint(360)
	return s
}

// paint draws the window at its natural height, as the app would.
func (s *screen) paint(width int) {
	s.Draw(image.NewRGBA(image.Rect(0, 0, width, s.Height(width))), 1)
}

func (s *screen) point(id string) {
	s.t.Helper()
	for _, a := range s.areas {
		if a.id == id {
			s.Handle(wayland.Motion{X: a.box.X + a.box.W/2, Y: a.box.Y + a.box.H/2})
			return
		}
	}
	s.t.Fatalf("nothing called %q on the screen", id)
}

func (s *screen) click(id string) {
	s.t.Helper()
	s.point(id)
	s.Handle(wayland.Button{Pressed: true})
	s.Handle(wayland.Button{Pressed: false})
	s.paint(360)
}

func (s *screen) press(keys ...wayland.KeyCode) {
	for _, k := range keys {
		s.Handle(wayland.Key{Code: k})
		s.paint(360)
	}
}

var both = []usage.Fake{{Provider: "claude"}, {Provider: "opencode"}}

// The heights are those of the web version this window was modelled on.
func TestHeights(t *testing.T) {
	if out, _ := exec.Command("fc-match", "-f", "%{family}", "Noto Sans").Output(); !strings.HasPrefix(string(out), "Noto Sans") {
		t.Skip("needs the Noto Sans font")
	}
	s := newScreen(t, both...)
	if got := s.Height(360); got != 246 {
		t.Errorf("full view: %d, want 246", got)
	}
	s.click("settings")
	if got := s.Height(360); got != 279 {
		t.Errorf("settings: %d, want 279", got)
	}
	s.act.SetCompact(true)
	if got := s.Height(300); got != 58 {
		t.Errorf("compact: %d, want 58", got)
	}
	s = newScreen(t, usage.Fake{Provider: "claude", RateLimited: true}, both[1])
	if got := s.Height(360); got != 241 {
		t.Errorf("rate limited: %d, want 241", got)
	}
}

func TestClicks(t *testing.T) {
	s := newScreen(t, both...)
	s.click("link/OpenCode")
	if s.opened != "https://opencode.ai/console" {
		t.Errorf("opened %q", s.opened)
	}
	s.click("compact")
	if !s.settings.Compact {
		t.Error("the Compact button does nothing")
	}
	s.paint(300)
	s.click("full")
	if s.settings.Compact {
		t.Error("the button in compact mode does nothing")
	}
	s.click("hide")
	if !s.hidden {
		t.Error("the Hide button does nothing")
	}
	// Released somewhere else: not a click.
	s.opened = ""
	s.point("link/OpenCode")
	s.Handle(wayland.Button{Pressed: true})
	s.point("settings")
	s.Handle(wayland.Button{Pressed: false})
	if s.opened != "" || s.form != nil {
		t.Error("a press and a release on different buttons made a click")
	}
}

func TestMoveAndResize(t *testing.T) {
	s := newScreen(t, both...)
	s.Handle(wayland.Motion{X: 150, Y: 15})
	s.Handle(wayland.Button{Pressed: true})
	if !s.win.moved {
		t.Error("a press on the title bar doesn't move the window")
	}
	s.Handle(wayland.Motion{X: 358, Y: 244})
	s.Handle(wayland.Button{Pressed: true})
	if s.win.resized != wayland.EdgeBottomRight || s.win.cursor != wayland.EdgeBottomRight.Cursor() {
		t.Errorf("edge %v, cursor %v", s.win.resized, s.win.cursor)
	}
}

func TestSettingsForm(t *testing.T) {
	s := newScreen(t, both...)
	s.click("settings")
	s.click("row/Always on top")
	s.click(fieldID)
	s.press(wayland.KeyBackspace, wayland.Key1, wayland.Key0)
	s.click("button/Save")
	want := config.Settings{RefreshMinutes: 10, AllDesktops: true}
	if s.settings != want || s.form != nil {
		t.Errorf("saved %+v, want %+v; form still open: %v", s.settings, want, s.form != nil)
	}

	s.click("settings")
	s.click("switch/All desktops")
	s.press(wayland.KeyEsc)
	if s.settings != want || s.form != nil || s.hidden {
		t.Error("Esc doesn't just leave the settings")
	}

	// Changed in the tray menu while the form is open: saving keeps it.
	s.click("settings")
	in := s.settings
	in.AlwaysOnTop = true
	s.SetSettings(in)
	s.click("button/Save")
	if !s.settings.AlwaysOnTop {
		t.Error("saving undid a change from the tray menu")
	}

	s.click("settings")
	s.saveErr = errors.New("disk full")
	s.click("button/Save")
	if s.form == nil || s.form.err != "disk full" {
		t.Error("a failed save isn't shown")
	}
}

func TestCompactClosesTheSettings(t *testing.T) {
	s := newScreen(t, both...)
	s.click("settings")
	s.click("compact")
	if s.form != nil || !s.compact() {
		t.Error("the settings stay open")
	}
}

func TestKeyboard(t *testing.T) {
	s := newScreen(t, both...)
	s.press(wayland.KeyTab, wayland.KeyTab, wayland.KeyTab, wayland.KeyEnter)
	if s.form == nil {
		t.Fatal("Tab and Enter don't open the settings")
	}
	// From what was clicked last on to the next stop.
	s.click("row/Compact")
	s.press(wayland.KeyTab, wayland.KeySpace)
	if s.form.draft.AlwaysOnTop {
		t.Error("Space doesn't flip the switch after the clicked one")
	}
	s.Handle(wayland.Key{Code: wayland.KeyTab, Shift: true})
	s.Handle(wayland.Key{Code: wayland.KeyTab, Shift: true})
	s.press(wayland.Key1+3, wayland.KeyEnter)
	if s.settings.RefreshMinutes != 4 {
		t.Errorf("%d minutes, want 4: Tab selects the field and Enter saves", s.settings.RefreshMinutes)
	}
}

func TestTooltips(t *testing.T) {
	s := newScreen(t, both...)
	s.point("meter/claude/session")
	s.ShowTip()
	if s.win.tip.Y == 0 {
		t.Error("no tooltip on a bar")
	}
	s.Handle(wayland.Button{Pressed: true})
	if s.win.tip.Y != 0 {
		t.Error("a click doesn't dismiss the tooltip")
	}
}

func TestScroll(t *testing.T) {
	s := newScreen(t, both...)
	s.Draw(image.NewRGBA(image.Rect(0, 0, 360, 146)), 1)
	s.Handle(wayland.Scroll{Y: 500})
	if s.scroll != 100 {
		t.Errorf("scrolled to %v, want the end at 100", s.scroll)
	}
	s.paint(360)
	if s.scroll != 0 {
		t.Errorf("still scrolled by %v after everything fits", s.scroll)
	}
}

func TestSmallAndEmptyWindows(t *testing.T) {
	s := newScreen(t)
	s.Draw(image.NewRGBA(image.Rect(0, 0, 220, 56)), 1)
	s = newScreen(t, both...)
	for _, scale := range []float64{1, 1.25, 1.75, 2} {
		s.Draw(image.NewRGBA(image.Rect(0, 0, int(220*scale), int(56*scale))), scale)
	}
	s.act.SetCompact(true)
	s.Draw(image.NewRGBA(image.Rect(0, 0, 220, 56)), 1)
}

func TestAnimationsOff(t *testing.T) {
	for file, want := range map[string]bool{
		"":                                     false,
		"[KDE]\nAnimationDurationFactor=0":     true,
		"[KDE]\nAnimationDurationFactor=0.5\n": false,
		"[Other]\nAnimationDurationFactor=0\n[KDE]\nSingleClick=true\n": false,
	} {
		if got := animationsOff(file); got != want {
			t.Errorf("%q: got %v", file, got)
		}
	}
}
