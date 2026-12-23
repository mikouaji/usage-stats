// Package wayland shows one frameless window, with tooltips, on a Wayland
// compositor. It talks to the compositor directly, without cgo or a toolkit,
// and the caller draws the content on the CPU.
//
// Everything runs on one goroutine: receive from Messages and pass each
// message to Handle, which returns what happened.
package wayland

import (
	"image"
	"slices"
	"time"
)

// Options describe the window.
type Options struct {
	AppID, Title        string
	MinWidth, MinHeight int
}

// An Event is something that happened to the window.
type Event interface{ event() }

type (
	// Resize says that the user, or the window manager, gave the window a
	// new size. Sizes set with SetSize are not reported.
	Resize struct{ Width, Height int }
	// Motion is the pointer entering or moving over the window.
	Motion struct{ X, Y float64 }
	// Leave is the pointer leaving the window.
	Leave struct{}
	// Button is the left mouse button.
	Button struct{ Pressed bool }
	// Scroll is a turn of the wheel or a swipe, down when positive.
	Scroll struct{ Y float64 }
	// Key is a key press.
	Key struct {
		Code  KeyCode
		Shift bool
	}
	// Close asks to close the window, for example with Alt+F4.
	Close struct{}
)

func (Resize) event() {}
func (Motion) event() {}
func (Leave) event()  {}
func (Button) event() {}
func (Scroll) event() {}
func (Key) event()    {}
func (Close) event()  {}

// Edge is the side or corner of the window that a resize pulls on.
type Edge uint32

// Values of xdg_toplevel.resize_edge.
const (
	EdgeTop         Edge = 1
	EdgeBottom      Edge = 2
	EdgeLeft        Edge = 4
	EdgeTopLeft     Edge = 5
	EdgeBottomLeft  Edge = 6
	EdgeRight       Edge = 8
	EdgeTopRight    Edge = 9
	EdgeBottomRight Edge = 10
)

// echoTime is how long after SetSize the compositor may still repeat a size
// from before it.
const echoTime = 1500 * time.Millisecond

// rounding is how far off the compositor's sizes may be. KWin rounds the
// window to whole device pixels when the scale of its screen changes.
const rounding = 2

// Window is the app's window. It starts hidden.
type Window struct {
	conn *conn
	opts Options
	draw DrawFunc
	out  []Event // collected while one message is handled

	globals                                                    map[string]global
	compositor, shm, wmBase, seat, viewporter, scales, cursors uint32

	input input
	top   *surface // nil while the window is hidden
	tip   *surface

	width, height int
	// asked is the size in the last configure event. resizing says that the
	// user is dragging an edge.
	asked    image.Point
	resizing bool
	// own holds the sizes set by SetSize lately, see configured.
	own   []image.Point
	ownAt time.Time
}

// DrawFunc draws the content. img is in device pixels: scale of them make up
// one pixel of the window's size.
type DrawFunc func(img *image.RGBA, scale float64)

type global struct{ name, version uint32 }

// Open connects to the compositor. draw is called when the window needs new
// content.
func Open(o Options, draw DrawFunc) (*Window, error) {
	c, err := dial()
	if err != nil {
		return nil, err
	}
	w := &Window{conn: c, opts: o, draw: draw, globals: map[string]global{}}
	registry := c.newID(func(opcode uint16, a *args) {
		if opcode == 0 { // global
			name, iface, version := a.uint(), a.string(), a.uint()
			w.globals[iface] = global{name, version}
		}
	})
	c.send(displayID, 1, registry) // get_registry
	if err := c.roundtrip(); err != nil {
		return nil, err
	}
	for _, b := range []struct {
		id       *uint32
		iface    string
		version  uint32
		events   func(uint16, *args)
		optional bool
	}{
		{&w.compositor, "wl_compositor", 4, nil, false},
		{&w.shm, "wl_shm", 1, nil, false},
		{&w.wmBase, "xdg_wm_base", 1, w.wmBaseEvent, false},
		{&w.seat, "wl_seat", 5, w.seatEvent, true},
		// Together these two give sharp content at scales such as 175%.
		{&w.viewporter, "wp_viewporter", 1, nil, true},
		{&w.scales, "wp_fractional_scale_manager_v1", 1, nil, true},
		{&w.cursors, "wp_cursor_shape_manager_v1", 1, nil, true},
	} {
		g, ok := w.globals[b.iface]
		if !ok || g.version < b.version {
			if b.optional {
				continue
			}
			return nil, &MissingError{Interface: b.iface}
		}
		*b.id = c.newID(b.events)
		c.send(registry, 0, g.name, b.iface, b.version, *b.id) // bind
	}
	return w, c.roundtrip()
}

// MissingError says that the compositor lacks something the window needs.
type MissingError struct{ Interface string }

func (e *MissingError) Error() string { return "wayland: the compositor has no " + e.Interface }

// Messages delivers the compositor's events. It is closed when the
// connection ends; Err then says why.
func (w *Window) Messages() <-chan Message { return w.conn.messages }

// Err is why the connection ended.
func (w *Window) Err() error { return w.conn.closed() }

// Handle takes in one message and returns what it means for the app.
func (w *Window) Handle(m Message) []Event {
	w.out = nil
	w.conn.handle(m)
	return w.out
}

func (w *Window) emit(e Event) { w.out = append(w.out, e) }

// Visible reports whether the window is shown.
func (w *Window) Visible() bool { return w.top != nil }

// Size is the window's size.
func (w *Window) Size() (width, height int) { return w.width, w.height }

// SetSize resizes the window.
func (w *Window) SetSize(width, height int) {
	if width == w.width && height == w.height {
		return
	}
	if time.Since(w.ownAt) > echoTime {
		w.own = w.own[:0]
	}
	w.own = append(w.own, image.Pt(w.width, w.height))
	w.ownAt = time.Now()
	w.width, w.height = width, height
	if w.top != nil {
		w.top.resize(width, height)
	}
}

// Show puts the window on the screen.
func (w *Window) Show() {
	if w.top != nil {
		return
	}
	s := w.newSurface(w.width, w.height, formatXRGB, w.draw)
	c := w.conn
	s.role = c.newID(w.toplevelEvent)
	c.send(s.xdg, 1, s.role)                                           // get_toplevel
	c.send(s.role, 2, w.opts.Title)                                    // set_title
	c.send(s.role, 3, w.opts.AppID)                                    // set_app_id
	c.send(s.role, 8, int32(w.opts.MinWidth), int32(w.opts.MinHeight)) // set_min_size
	s.configured = w.configured
	w.top, w.asked, w.resizing = s, image.Point{}, false
	s.commit() // without content: asks for the first configure event
}

// Hide takes the window off the screen and frees its memory.
func (w *Window) Hide() {
	if w.top == nil {
		return
	}
	w.HideTooltip()
	w.top.destroy()
	w.top = nil
	w.input.leave()
}

// Redraw asks for new content. It is drawn when the compositor is ready for
// the next frame, so calling it often costs nothing.
func (w *Window) Redraw() {
	if w.top != nil {
		w.top.redraw()
	}
}

// StartMove lets the user drag the window. Call it while the button is down.
func (w *Window) StartMove() {
	if w.top != nil && w.seat != 0 {
		w.conn.send(w.top.role, 5, w.seat, w.input.pressSerial)
	}
}

// StartResize lets the user drag an edge. Call it while the button is down.
func (w *Window) StartResize(e Edge) {
	if w.top != nil && w.seat != 0 {
		w.conn.send(w.top.role, 6, w.seat, w.input.pressSerial, uint32(e))
	}
}

func (w *Window) wmBaseEvent(opcode uint16, a *args) {
	if opcode == 0 { // ping
		w.conn.send(w.wmBase, 3, a.uint()) // pong
	}
}

func (w *Window) toplevelEvent(opcode uint16, a *args) {
	switch opcode {
	case 0: // configure, applied by the xdg_surface.configure that follows
		w.asked = image.Pt(a.int(), a.int())
		w.resizing = false
		states := args{body: a.bytes()}
		for len(states.body) > 0 {
			if states.uint() == 3 {
				w.resizing = true
			}
		}
	case 1: // close
		w.emit(Close{})
	}
}

// configured applies the size in the last configure event.
func (w *Window) configured() {
	size := w.asked
	if size.X <= 0 || size.Y <= 0 || size == image.Pt(w.width, w.height) || (!w.resizing && !w.wished(size)) {
		return
	}
	w.width, w.height = size.X, size.Y
	w.top.resize(size.X, size.Y)
	w.emit(Resize{size.X, size.Y})
}

// wished reports whether a size from the compositor is one that the user, or
// the window manager, wants the window to have.
func (w *Window) wished(size image.Point) bool {
	if d := size.Sub(image.Pt(w.width, w.height)); max(d.X, -d.X, d.Y, -d.Y) <= rounding {
		return false
	}
	// Right after SetSize an event may repeat the size from before it.
	// Following that would undo SetSize.
	return time.Since(w.ownAt) >= echoTime || !slices.Contains(w.own, size)
}
