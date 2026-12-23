package wayland

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Message is one event from the compositor, to be passed to Window.Handle.
type Message struct {
	object uint32
	opcode uint16
	body   []byte
	fds    []int // descriptors that arrived with or before this message
}

// fd marks a request argument that is sent as a file descriptor.
type fd int

// conn speaks the Wayland wire format: every message is an object id, an
// opcode with the message size, and arguments of whole 32-bit words.
type conn struct {
	sock     *net.UnixConn
	messages chan Message
	err      error // why messages was closed, set before closing it

	next uint32   // the next unused object id
	free []uint32 // ids the compositor has released
	on   map[uint32]func(opcode uint16, args *args)
	fds  []int
}

const displayID = 1

func dial() (*conn, error) {
	path := os.Getenv("WAYLAND_DISPLAY")
	if path == "" {
		path = "wayland-0"
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), path)
	}
	sock, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("no Wayland session: %w", err)
	}
	c := &conn{
		sock:     sock,
		messages: make(chan Message, 64),
		next:     displayID + 1,
		on:       map[uint32]func(uint16, *args){},
	}
	c.on[displayID] = c.displayEvent
	go c.read()
	return c, nil
}

func (c *conn) displayEvent(opcode uint16, a *args) {
	switch opcode {
	case 0: // error
		object, code, text := a.uint(), a.uint(), a.string()
		c.err = fmt.Errorf("wayland: object %d: error %d: %s", object, code, text)
	case 1: // delete_id
		c.free = append(c.free, a.uint())
	}
}

// read runs on its own goroutine until the connection ends.
func (c *conn) read() {
	defer close(c.messages)
	var pending []byte
	var fds []int
	for {
		chunk, oob := make([]byte, 4096), make([]byte, unix.CmsgSpace(28*4))
		n, oobn, _, _, err := c.sock.ReadMsgUnix(chunk, oob)
		if err != nil || n == 0 {
			return
		}
		if controls, err := unix.ParseSocketControlMessage(oob[:oobn]); err == nil {
			for _, m := range controls {
				if got, err := unix.ParseUnixRights(&m); err == nil {
					fds = append(fds, got...)
				}
			}
		}
		pending = append(pending, chunk[:n]...)
		for len(pending) >= 8 {
			head := binary.NativeEndian.Uint32(pending[4:])
			size := int(head >> 16)
			if size < 8 || len(pending) < size {
				break
			}
			c.messages <- Message{
				object: binary.NativeEndian.Uint32(pending),
				opcode: uint16(head),
				body:   pending[8:size:size],
				fds:    fds,
			}
			fds, pending = nil, pending[size:]
		}
	}
}

// handle passes an event to its object. Events for an object that this side
// has destroyed already are dropped.
func (c *conn) handle(m Message) {
	c.fds = append(c.fds, m.fds...)
	if f := c.on[m.object]; f != nil {
		f(m.opcode, &args{body: m.body})
	}
}

// newID makes an object id and registers its event handler.
func (c *conn) newID(events func(opcode uint16, a *args)) uint32 {
	var id uint32
	if n := len(c.free); n > 0 {
		id, c.free = c.free[n-1], c.free[:n-1]
	} else {
		id = c.next
		c.next++
	}
	if events != nil {
		c.on[id] = events
	}
	return id
}

// forget stops the events of an object. The id is used again once the
// compositor confirms.
func (c *conn) forget(id uint32) { delete(c.on, id) }

// send makes a request. An argument is a uint32 (an object, an enum or an
// unsigned number), an int32, a string or an fd.
func (c *conn) send(object uint32, opcode uint16, arguments ...any) {
	b := make([]byte, 8, 64)
	var oob []byte
	for _, a := range arguments {
		switch a := a.(type) {
		case uint32:
			b = binary.NativeEndian.AppendUint32(b, a)
		case int32:
			b = binary.NativeEndian.AppendUint32(b, uint32(a))
		case string:
			b = binary.NativeEndian.AppendUint32(b, uint32(len(a)+1))
			b = append(b, a...)
			b = append(b, make([]byte, 4-len(a)%4)...) // the NUL and the padding
		case fd:
			oob = unix.UnixRights(int(a))
		default:
			panic(fmt.Sprintf("wayland: argument of type %T", a))
		}
	}
	binary.NativeEndian.PutUint32(b, object)
	binary.NativeEndian.PutUint32(b[4:], uint32(len(b))<<16|uint32(opcode))
	// A failed write means that the connection is gone, which read reports.
	_, _, _ = c.sock.WriteMsgUnix(b, oob, nil)
}

// roundtrip handles events until the compositor has seen every request.
func (c *conn) roundtrip() error {
	done := false
	id := c.newID(func(uint16, *args) { done = true })
	c.send(displayID, 0, id) // wl_display.sync
	for !done {
		m, ok := <-c.messages
		if !ok {
			return c.closed()
		}
		c.handle(m)
	}
	c.forget(id)
	return c.err
}

func (c *conn) closed() error {
	if c.err != nil {
		return c.err
	}
	return errors.New("wayland: the compositor closed the connection")
}

// takeFD returns the oldest descriptor that no event has taken yet.
func (c *conn) takeFD() (int, bool) {
	if len(c.fds) == 0 {
		return -1, false
	}
	f := c.fds[0]
	c.fds = c.fds[1:]
	return f, true
}

// args reads the arguments of an event. Reading past the end gives zeros.
type args struct{ body []byte }

func (a *args) uint() uint32 {
	if len(a.body) < 4 {
		a.body = nil
		return 0
	}
	v := binary.NativeEndian.Uint32(a.body)
	a.body = a.body[4:]
	return v
}

func (a *args) int() int { return int(int32(a.uint())) }

// fixed is a signed number with 8 bits after the point.
func (a *args) fixed() float64 { return float64(int32(a.uint())) / 256 }

func (a *args) bytes() []byte {
	n := a.uint()
	if n > math.MaxInt32 || int(n) > len(a.body) {
		a.body = nil
		return nil
	}
	b := a.body[:n]
	a.body = a.body[min(int(n+3)&^3, len(a.body)):]
	return b
}

func (a *args) string() string {
	b := a.bytes()
	if len(b) == 0 {
		return ""
	}
	return string(b[:len(b)-1]) // without the NUL
}
