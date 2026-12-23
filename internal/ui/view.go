// Package ui is the content of the window: what it says, where everything
// sits, and what the mouse and the keyboard do. Nothing in it is safe for
// concurrent use; the app runs it on the goroutine that owns the window.
package ui

import (
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"usage-stats/internal/config"
	"usage-stats/internal/draw"
	"usage-stats/internal/usage"
	"usage-stats/internal/wayland"
)

const (
	// noticeTime is how long a note stays in the title bar.
	noticeTime = 6 * time.Second
	// tipDelay is how long the pointer rests before a tooltip opens.
	tipDelay = 500 * time.Millisecond
	// tipWidth is the widest a line in a tooltip gets.
	tipWidth = 376
	// edgeWidth is the border of the window that resizes it.
	edgeWidth = 5
	// spinTime is one turn of the refresh icon.
	spinTime = 900 * time.Millisecond
)

// Window is what the view needs of the window it is in.
type Window interface {
	Redraw()
	StartMove()
	StartResize(wayland.Edge)
	SetCursor(wayland.Cursor)
	ShowTooltip(x, y, width, height int, draw wayland.DrawFunc)
	HideTooltip()
}

// Actions are what the user can do in the window.
type Actions struct {
	// Refresh reads the services now and returns the ids it skipped.
	Refresh      func() []string
	SetCompact   func(bool)
	SaveSettings func(config.Settings) error
	Open         func(url string)
	Hide         func()
	Quit         func()
}

// View is the content of the window.
type View struct {
	win    Window
	act    Actions
	styles styles
	canvas draw.Canvas

	snap     usage.Snapshot
	settings config.Settings
	form     *form // nil unless the settings are open

	notice      string // shown in the title bar for a while
	noticeTimer *time.Timer

	areas         []area // what is on the screen, back to front
	width, height float64
	scroll        float64 // how far the content is scrolled down
	overflow      float64 // how far it can be

	inside   bool // the pointer is over the window
	x, y     float64
	over     string // the area under the pointer
	pressed  string // the area the button went down on
	focus    string // the area that the keyboard uses
	marked   bool   // the focus is visible: it came from the keyboard
	tipTimer *time.Timer

	tweens    map[string]*tween
	animating bool
	still     bool // the user doesn't want animations
}

// area is a part of the window that reacts to the mouse or the keyboard.
type area struct {
	id     string
	box    draw.Rect
	tip    string
	cursor wayland.Cursor
	click  func()
	drag   bool // a press moves the window
	tab    bool // the Tab key stops here
	// stop is the area with tab set that a press moves the focus to. It is
	// the area itself when empty.
	stop string
}

// New makes the view and loads its fonts.
func New(act Actions) (*View, error) {
	s, err := loadStyles()
	if err != nil {
		return nil, err
	}
	return &View{act: act, styles: s, noticeTimer: stopped(), tipTimer: stopped(), tweens: map[string]*tween{}, still: stillDesktop()}, nil
}

// stopped is a timer that isn't running yet.
func stopped() *time.Timer {
	t := time.NewTimer(time.Hour)
	t.Stop()
	return t
}

// Attach puts the view in its window.
func (v *View) Attach(w Window) { v.win = w }

// SetSnapshot shows new numbers.
func (v *View) SetSnapshot(s usage.Snapshot) {
	v.snap = s
	v.win.Redraw()
}

// SetSettings shows changed settings. An open form takes them over, so that
// saving it doesn't undo them. A switch between the layouts closes it.
func (v *View) SetSettings(s config.Settings) {
	if v.form != nil {
		v.form.merge(v.settings, s)
	}
	if s.Compact != v.settings.Compact {
		v.closeForm()
	}
	v.settings = s
	v.win.Redraw()
}

// Animating reports whether the last frame is part of an animation, and the
// next one is due as soon as the screen is ready.
func (v *View) Animating() bool { return v.animating }

func (v *View) compact() bool { return v.settings.Compact && v.form == nil }

// Height is how high the window must be to show everything at this width.
func (v *View) Height(width int) int {
	p := painter{View: v, c: &draw.Canvas{}, now: time.Now()}
	return int(math.Ceil(p.window(float64(width), 0)))
}

// Draw paints the window. It is the window's wayland.DrawFunc.
func (v *View) Draw(img *image.RGBA, scale float64) {
	v.width = math.Round(float64(img.Rect.Dx()) / scale)
	v.height = math.Round(float64(img.Rect.Dy()) / scale)
	v.animating = false
	v.canvas.SetImage(img, scale)
	p := painter{View: v, c: &v.canvas, now: time.Now()}
	p.window(v.width, v.height)
	v.areas = p.areas
	v.over = v.at().id
}

// ---- Mouse ----

// Handle reacts to the mouse and the keyboard.
func (v *View) Handle(e wayland.Event) {
	switch e := e.(type) {
	case wayland.Motion:
		v.inside, v.x, v.y = true, e.X, e.Y
		v.hover()
	case wayland.Leave:
		v.inside, v.pressed = false, ""
		v.hover()
	case wayland.Button:
		v.button(e.Pressed)
	case wayland.Scroll:
		if to := min(max(v.scroll+e.Y*3, 0), v.overflow); to != v.scroll {
			v.scroll = to
			v.dismissTip()
			v.win.Redraw()
		}
	case wayland.Key:
		v.key(e)
	}
}

// at is the area under the pointer, or a zero one.
func (v *View) at() area {
	if v.inside {
		for i := len(v.areas) - 1; i >= 0; i-- {
			if v.areas[i].box.Contains(v.x, v.y) {
				return v.areas[i]
			}
		}
	}
	return area{}
}

// edge is the resize edge under the pointer, 0 for none.
func (v *View) edge() wayland.Edge {
	var e wayland.Edge
	if !v.inside {
		return 0
	}
	if v.y < edgeWidth {
		e |= wayland.EdgeTop
	} else if v.y >= v.height-edgeWidth {
		e |= wayland.EdgeBottom
	}
	if v.x < edgeWidth {
		e |= wayland.EdgeLeft
	} else if v.x >= v.width-edgeWidth {
		e |= wayland.EdgeRight
	}
	return e
}

func (v *View) hover() {
	a := v.at()
	switch e := v.edge(); {
	case e != 0:
		v.win.SetCursor(e.Cursor())
	case a.cursor != 0:
		v.win.SetCursor(a.cursor)
	default:
		v.win.SetCursor(wayland.CursorDefault)
	}
	if a.id != v.over {
		v.over = a.id
		v.dismissTip()
		v.win.Redraw()
	}
	// A tooltip opens where the pointer comes to rest.
	if a.tip != "" {
		v.tipTimer.Reset(tipDelay)
	}
}

func (v *View) button(down bool) {
	v.dismissTip()
	a := v.at()
	if !down {
		clicked := v.pressed != "" && v.pressed == a.id
		v.pressed = ""
		if clicked && a.click != nil {
			a.click()
		}
		return
	}
	v.setFocus("", false)
	if e := v.edge(); e != 0 {
		v.win.StartResize(e)
		return
	}
	if a.drag {
		v.win.StartMove()
		return
	}
	v.pressed = a.id
	if a.stop != "" {
		v.setFocus(a.stop, false)
	} else if a.tab {
		v.setFocus(a.id, false)
	}
}

// ---- Tooltips ----

// TipDue delivers when it is time to call ShowTip.
func (v *View) TipDue() <-chan time.Time { return v.tipTimer.C }

// ShowTip opens the tooltip of what is under the pointer.
func (v *View) ShowTip() {
	a := v.at()
	if a.tip == "" {
		return
	}
	const padding = 5
	s := v.styles.tip
	lines := s.Wrap(a.tip, tipWidth)
	width := 0.0
	for _, l := range lines {
		width = max(width, s.Width(l))
	}
	w, h := math.Ceil(width)+2*padding, math.Ceil(float64(len(lines))*s.LineHeight())+2*padding
	v.win.ShowTooltip(int(v.x), int(v.y), int(w), int(h), func(img *image.RGBA, scale float64) {
		var c draw.Canvas
		c.SetImage(img, scale)
		box := draw.Rect{W: w, H: h}
		c.Clear(color.RGBA{})
		c.Round(box, 4, tipBackground)
		c.Ring(box, 4, 1, tipEdge)
		for i, l := range lines {
			c.Text(s, l, padding, padding+float64(i)*s.LineHeight(), text)
		}
	})
}

func (v *View) dismissTip() {
	v.tipTimer.Stop()
	v.win.HideTooltip()
}

// ---- Keyboard ----

func (v *View) key(k wayland.Key) {
	v.dismissTip()
	switch k.Code {
	case wayland.KeyEsc:
		if v.form != nil {
			v.closeForm()
		} else {
			v.act.Hide()
		}
		return
	case wayland.KeyTab:
		v.moveFocus(k.Shift)
		return
	}
	enter := k.Code == wayland.KeyEnter || k.Code == wayland.KeyKPEnter
	switch {
	case v.focus == fieldID && enter:
		v.save()
	case v.focus == fieldID:
		v.form.key(k.Code)
		v.win.Redraw()
	case enter || k.Code == wayland.KeySpace:
		for _, a := range v.areas {
			if a.tab && a.id == v.focus {
				a.click()
				return
			}
		}
	}
}

func (v *View) setFocus(id string, marked bool) {
	if v.focus != id || v.marked != marked {
		v.focus, v.marked = id, marked
		v.win.Redraw()
	}
}

// moveFocus goes to the next stop of the Tab key, or the one before it.
func (v *View) moveFocus(back bool) {
	var stops []string
	at := -1
	for _, a := range v.areas {
		if a.tab {
			if a.id == v.focus {
				at = len(stops)
			}
			stops = append(stops, a.id)
		}
	}
	if len(stops) == 0 {
		return
	}
	switch {
	case !back:
		at = (at + 1) % len(stops)
	case at <= 0:
		at = len(stops) - 1
	default:
		at--
	}
	v.setFocus(stops[at], true)
	if stops[at] == fieldID {
		v.form.selectAll()
	}
}

// ---- What the buttons do ----

func (v *View) refresh() {
	skipped := v.act.Refresh()
	var names []string
	for _, id := range skipped {
		for _, r := range v.snap.Reports {
			if r.ID == id {
				names = append(names, r.ShortName+" at "+clock(r.NextAt))
			}
		}
	}
	if len(names) > 0 {
		v.notice = "Next read: " + strings.Join(names, ", ")
		v.noticeTimer.Reset(noticeTime)
		v.win.Redraw()
	}
}

// NoticeOver delivers when it is time to call EndNotice.
func (v *View) NoticeOver() <-chan time.Time { return v.noticeTimer.C }

// EndNotice takes the note out of the title bar.
func (v *View) EndNotice() {
	v.notice = ""
	v.win.Redraw()
}

func (v *View) toggleForm() {
	if v.form != nil {
		v.closeForm()
		return
	}
	v.form = newForm(v.settings)
	v.turnPage()
}

func (v *View) closeForm() {
	v.form = nil
	v.turnPage()
}

// turnPage starts the new page afresh: at its top, with nothing in motion.
func (v *View) turnPage() {
	v.scroll, v.focus = 0, ""
	clear(v.tweens)
	v.win.Redraw()
}

func (v *View) save() {
	if err := v.act.SaveSettings(v.form.settings(v.settings)); err != nil {
		v.form.err = err.Error()
		v.win.Redraw()
		return
	}
	if v.form != nil {
		v.closeForm()
	}
}
