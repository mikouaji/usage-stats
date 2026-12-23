package wayland

import (
	"image"
	"math"

	"golang.org/x/sys/unix"
)

// Values of wl_shm.format.
const (
	formatARGB uint32 = 0
	formatXRGB uint32 = 1
)

// surface is something on the screen, the window or a tooltip, with the
// buffers it shows.
type surface struct {
	w                                *Window
	id, xdg, role, viewport, scaling uint32
	frame                            uint32 // the pending frame callback

	width, height int
	scale         float64
	format        uint32
	draw          DrawFunc
	configured    func()

	ready   bool // the compositor has said that it may show content
	dirty   bool // needs new content
	buffers []*buffer
}

func (w *Window) newSurface(width, height int, format uint32, draw DrawFunc) *surface {
	c := w.conn
	s := &surface{w: w, width: width, height: height, scale: 1, format: format, draw: draw}
	s.id = c.newID(nil)
	c.send(w.compositor, 0, s.id) // create_surface
	if w.viewporter != 0 && w.scales != 0 {
		s.viewport = c.newID(nil)
		c.send(w.viewporter, 1, s.viewport, s.id) // get_viewport
		s.scaling = c.newID(func(_ uint16, a *args) {
			s.scale = max(float64(a.uint())/120, 0.5) // preferred_scale
			s.redraw()
		})
		c.send(w.scales, 1, s.scaling, s.id) // get_fractional_scale
	}
	s.xdg = c.newID(func(_ uint16, a *args) { // configure
		c.send(s.xdg, 4, a.uint()) // ack_configure
		if s.configured != nil {
			s.configured()
		}
		s.ready = true
		s.redraw()
	})
	c.send(w.wmBase, 2, s.xdg, s.id) // get_xdg_surface
	return s
}

func (s *surface) destroy() {
	c := s.w.conn
	// The role goes first, as the protocol wants it.
	for _, id := range []uint32{s.role, s.xdg, s.scaling, s.viewport, s.id} {
		if id != 0 {
			c.send(id, 0) // destroy
			c.forget(id)
		}
	}
	c.forget(s.frame)
	for _, b := range s.buffers {
		b.destroy()
	}
	s.buffers, s.draw = nil, nil
}

func (s *surface) commit() { s.w.conn.send(s.id, 6) }

func (s *surface) resize(width, height int) {
	s.width, s.height = width, height
	s.redraw()
}

func (s *surface) redraw() {
	s.dirty = true
	s.present()
}

// present draws and shows a frame, unless the last one isn't on the screen
// yet. A frame callback or a returned buffer then calls it again. So a window
// that nobody can see isn't drawn, and nothing ever waits for the compositor.
func (s *surface) present() {
	if !s.dirty || !s.ready || s.frame != 0 || s.draw == nil {
		return
	}
	pixels := image.Pt(int(math.Round(float64(s.width)*s.scale)), int(math.Round(float64(s.height)*s.scale)))
	b := s.buffer(pixels)
	if b == nil {
		return
	}
	s.dirty = false
	s.draw(b.img, s.scale)
	b.swapRedBlue()

	c := s.w.conn
	if s.viewport != 0 {
		c.send(s.viewport, 2, int32(s.width), int32(s.height)) // set_destination
	}
	s.frame = c.newID(func(uint16, *args) { // done
		c.forget(s.frame)
		s.frame = 0
		s.present()
	})
	c.send(s.id, 3, s.frame)                                              // frame
	c.send(s.id, 1, b.id, int32(0), int32(0))                             // attach
	c.send(s.id, 9, int32(0), int32(0), int32(pixels.X), int32(pixels.Y)) // damage_buffer
	b.busy = true
	s.commit()
}

// buffer returns a free buffer of this size, or nil when both are in use.
func (s *surface) buffer(size image.Point) *buffer {
	keep := s.buffers[:0]
	for _, b := range s.buffers {
		if b.img.Rect.Max != size && !b.busy {
			b.destroy()
			continue
		}
		keep = append(keep, b)
	}
	s.buffers = keep
	inUse := 0
	for _, b := range s.buffers {
		if b.img.Rect.Max != size {
			continue // the compositor still shows it; destroyed later
		}
		if !b.busy {
			return b
		}
		inUse++
	}
	if inUse >= 2 {
		return nil
	}
	b, err := s.newBuffer(size)
	if err != nil {
		return nil // out of memory: the next redraw tries again
	}
	s.buffers = append(s.buffers, b)
	return b
}

// buffer is memory shared with the compositor.
type buffer struct {
	c    *conn
	id   uint32
	mem  []byte
	img  *image.RGBA
	busy bool // the compositor is reading it
}

func (s *surface) newBuffer(size image.Point) (*buffer, error) {
	stride := size.X * 4
	length := stride * size.Y
	file, err := unix.MemfdCreate("usage-stats", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	defer unix.Close(file)
	if err := unix.Ftruncate(file, int64(length)); err != nil {
		return nil, err
	}
	mem, err := unix.Mmap(file, 0, length, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	c := s.w.conn
	b := &buffer{c: c, mem: mem, img: &image.RGBA{Pix: mem, Stride: stride, Rect: image.Rectangle{Max: size}}}
	pool := c.newID(nil)
	c.send(s.w.shm, 0, pool, fd(file), int32(length)) // create_pool
	b.id = c.newID(func(uint16, *args) {              // release
		b.busy = false
		s.present()
	})
	c.send(pool, 0, b.id, int32(0), int32(size.X), int32(size.Y), int32(stride), s.format) // create_buffer
	c.send(pool, 1)                                                                        // destroy
	return b, nil
}

func (b *buffer) destroy() {
	b.c.send(b.id, 0) // destroy
	b.c.forget(b.id)
	_ = unix.Munmap(b.mem)
}

// swapRedBlue turns Go's RGBA into the byte order of wl_shm.
func (b *buffer) swapRedBlue() {
	p := b.mem
	for i := 0; i+3 < len(p); i += 4 {
		p[i], p[i+2] = p[i+2], p[i]
	}
}
