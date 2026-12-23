package wayland

import "golang.org/x/sys/unix"

// KeyCode is a key by its place on the keyboard, as in
// linux/input-event-codes.h. The app only needs digits and editing keys,
// which sit in the same place in every layout, so it doesn't read the keymap.
type KeyCode uint32

// The keys the app uses.
const (
	KeyEsc       KeyCode = 1
	Key1         KeyCode = 2
	Key0         KeyCode = 11
	KeyBackspace KeyCode = 14
	KeyTab       KeyCode = 15
	KeyEnter     KeyCode = 28
	KeySpace     KeyCode = 57
	KeyKP7       KeyCode = 71
	KeyKP8       KeyCode = 72
	KeyKP9       KeyCode = 73
	KeyKP4       KeyCode = 75
	KeyKP5       KeyCode = 76
	KeyKP6       KeyCode = 77
	KeyKP1       KeyCode = 79
	KeyKP2       KeyCode = 80
	KeyKP3       KeyCode = 81
	KeyKP0       KeyCode = 82
	KeyKPEnter   KeyCode = 96
	KeyUp        KeyCode = 103
	KeyLeft      KeyCode = 105
	KeyRight     KeyCode = 106
	KeyDown      KeyCode = 108
	KeyDelete    KeyCode = 111
)

var keypad = map[KeyCode]byte{
	KeyKP0: '0', KeyKP1: '1', KeyKP2: '2', KeyKP3: '3', KeyKP4: '4',
	KeyKP5: '5', KeyKP6: '6', KeyKP7: '7', KeyKP8: '8', KeyKP9: '9',
}

// Digit is the digit on the key, if it has one.
func (k KeyCode) Digit() (digit byte, ok bool) {
	switch {
	case k == Key0:
		return '0', true
	case k >= Key1 && k < Key0:
		return '1' + byte(k-Key1), true
	}
	digit, ok = keypad[k]
	return digit, ok
}

// Cursor is the shape of the mouse pointer.
type Cursor uint32

// Values of wp_cursor_shape_device_v1.shape.
const (
	CursorDefault Cursor = 1
	CursorPointer Cursor = 4
	CursorText    Cursor = 9
	cursorE       Cursor = 18
	cursorN       Cursor = 19
	cursorNE      Cursor = 20
	cursorNW      Cursor = 21
	cursorS       Cursor = 22
	cursorSE      Cursor = 23
	cursorSW      Cursor = 24
	cursorW       Cursor = 25
)

// Cursor is the pointer shape over the edge.
func (e Edge) Cursor() Cursor {
	return map[Edge]Cursor{
		EdgeTop: cursorN, EdgeBottom: cursorS, EdgeLeft: cursorW, EdgeRight: cursorE,
		EdgeTopLeft: cursorNW, EdgeTopRight: cursorNE, EdgeBottomLeft: cursorSW, EdgeBottomRight: cursorSE,
	}[e]
}

// buttonLeft is BTN_LEFT in linux/input-event-codes.h.
const buttonLeft = 0x110

// modifierShift is the bit of Shift in every keymap.
const modifierShift = 1

type input struct {
	pointer, keyboard, shapes uint32

	inside      bool   // the pointer is over the window
	enterSerial uint32 // needed to set the cursor
	pressSerial uint32 // needed to move and resize
	cursor      Cursor
	shift       bool
}

func (i *input) leave() { i.inside, i.cursor = false, 0 }

func (w *Window) seatEvent(opcode uint16, a *args) {
	if opcode != 0 { // capabilities
		return
	}
	c, i, has := w.conn, &w.input, a.uint()
	if has&1 != 0 && i.pointer == 0 {
		i.pointer = c.newID(w.pointerEvent)
		c.send(w.seat, 0, i.pointer) // get_pointer
		if w.cursors != 0 {
			i.shapes = c.newID(nil)
			c.send(w.cursors, 1, i.shapes, i.pointer) // get_pointer
		}
	} else if has&1 == 0 && i.pointer != 0 {
		if i.shapes != 0 {
			c.send(i.shapes, 0) // destroy
		}
		c.send(i.pointer, 1) // release
		c.forget(i.pointer)
		i.pointer, i.shapes = 0, 0
		i.leave()
		w.emit(Leave{})
	}
	if has&2 != 0 && i.keyboard == 0 {
		i.keyboard = c.newID(w.keyboardEvent)
		c.send(w.seat, 1, i.keyboard) // get_keyboard
	} else if has&2 == 0 && i.keyboard != 0 {
		c.send(i.keyboard, 0) // release
		c.forget(i.keyboard)
		i.keyboard = 0
	}
}

func (w *Window) pointerEvent(opcode uint16, a *args) {
	i := &w.input
	switch opcode {
	case 0: // enter
		i.enterSerial = a.uint()
		if s := a.uint(); w.top == nil || s != w.top.id {
			return
		}
		i.inside, i.cursor = true, 0
		w.emit(Motion{a.fixed(), a.fixed()})
	case 1: // leave
		if i.inside {
			i.leave()
			w.emit(Leave{})
		}
	case 2: // motion
		a.uint()
		if i.inside {
			w.emit(Motion{a.fixed(), a.fixed()})
		}
	case 3: // button
		serial := a.uint()
		a.uint()
		if button, state := a.uint(), a.uint(); button == buttonLeft && i.inside {
			if state == 1 {
				i.pressSerial = serial
			}
			w.emit(Button{Pressed: state == 1})
		}
	case 4: // axis
		a.uint()
		if axis := a.uint(); axis == 0 && i.inside {
			w.emit(Scroll{a.fixed()})
		}
	}
}

// SetCursor changes the pointer over the window.
func (w *Window) SetCursor(shape Cursor) {
	i := &w.input
	if !i.inside || i.shapes == 0 || shape == i.cursor {
		return
	}
	i.cursor = shape
	w.conn.send(i.shapes, 1, i.enterSerial, uint32(shape)) // set_shape
}

func (w *Window) keyboardEvent(opcode uint16, a *args) {
	switch opcode {
	case 0: // keymap
		if f, ok := w.conn.takeFD(); ok {
			_ = unix.Close(f)
		}
	case 3: // key
		a.uint()
		a.uint()
		if key, state := a.uint(), a.uint(); state == 1 && w.top != nil {
			w.emit(Key{Code: KeyCode(key), Shift: w.input.shift})
		}
	case 4: // modifiers
		a.uint()
		w.input.shift = a.uint()&modifierShift != 0
	}
}
