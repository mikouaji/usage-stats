// Package draw paints shapes, icons and text into an image. Coordinates are
// in window pixels; the canvas scales them to device pixels.
package draw

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// Rect is a box: its top left corner and its size.
type Rect struct{ X, Y, W, H float64 }

// Contains reports whether the point is in the box.
func (r Rect) Contains(x, y float64) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Intersect is the part of r that is in s.
func (r Rect) Intersect(s Rect) Rect {
	x, y := max(r.X, s.X), max(r.Y, s.Y)
	return Rect{x, y, max(min(r.X+r.W, s.X+s.W)-x, 0), max(min(r.Y+r.H, s.Y+s.H)-y, 0)}
}

// Grow moves every side out by d.
func (r Rect) Grow(d float64) Rect { return Rect{r.X - d, r.Y - d, r.W + 2*d, r.H + 2*d} }

// Canvas is what the app draws on. The zero Canvas draws nothing, for code
// that only wants to know how much room something takes.
type Canvas struct {
	img   *image.RGBA
	dst   *image.RGBA // img, cut to the clip
	scale float64

	raster vector.Rasterizer
	mask   []uint8
}

// SetImage makes the canvas draw on img, which has scale device pixels to
// the window pixel.
func (c *Canvas) SetImage(img *image.RGBA, scale float64) { c.img, c.dst, c.scale = img, img, scale }

// Blank reports whether the canvas draws nothing.
func (c *Canvas) Blank() bool { return c.dst == nil }

// Clip limits drawing to r while f runs.
func (c *Canvas) Clip(r Rect, f func()) {
	if c.Blank() {
		f()
		return
	}
	before := c.dst
	c.dst = c.dst.SubImage(c.device(r)).(*image.RGBA)
	f()
	c.dst = before
}

// device is the box in device pixels, on whole ones so that edges are sharp.
func (c *Canvas) device(r Rect) image.Rectangle {
	round := func(v float64) int { return int(math.Round(v * c.scale)) }
	return image.Rect(round(r.X), round(r.Y), round(r.X+r.W), round(r.Y+r.H))
}

// Clear replaces everything with one colour.
func (c *Canvas) Clear(col color.RGBA) {
	if !c.Blank() {
		draw.Draw(c.dst, c.dst.Rect, image.NewUniform(col), image.Point{}, draw.Src)
	}
}

// Fill paints a box.
func (c *Canvas) Fill(r Rect, col color.RGBA) {
	if !c.Blank() {
		draw.Draw(c.dst, c.device(r), image.NewUniform(col), image.Point{}, draw.Over)
	}
}

// Line is the thickness of a border: one window pixel, rounded down to
// whole device pixels.
func (c *Canvas) Line() float64 {
	if c.Blank() {
		return 1
	}
	return max(math.Floor(c.scale), 1) / c.scale
}

// Border paints a thin border on the inside of a box.
func (c *Canvas) Border(r Rect, col color.RGBA) {
	d := c.Line()
	c.Fill(Rect{r.X, r.Y, r.W, d}, col)
	c.Fill(Rect{r.X, r.Y + r.H - d, r.W, d}, col)
	c.Fill(Rect{r.X, r.Y + d, d, r.H - 2*d}, col)
	c.Fill(Rect{r.X + r.W - d, r.Y + d, d, r.H - 2*d}, col)
}

// Round paints a box with round corners.
func (c *Canvas) Round(r Rect, radius float64, col color.RGBA) {
	if c.Blank() {
		return
	}
	d := c.device(r)
	c.paint(d, col, func(p *pen) { p.round(d, radius*c.scale, false) })
}

// Ring paints a border of the given width on the inside of a round box.
func (c *Canvas) Ring(r Rect, radius, width float64, col color.RGBA) {
	if c.Blank() {
		return
	}
	d := c.device(r)
	w := max(int(width*c.scale), 1)
	c.paint(d, col, func(p *pen) {
		p.round(d, radius*c.scale, false)
		// The other way around, which cuts a hole.
		p.round(d.Inset(w), max(radius*c.scale-float64(w), 0), true)
	})
}

// Point is a place in the window.
type Point struct{ X, Y float64 }

// Stroke paints a line through the points, with round ends and corners.
func (c *Canvas) Stroke(points []Point, width float64, col color.RGBA) {
	if c.Blank() || len(points) == 0 {
		return
	}
	half := width / 2 * c.scale
	at := make([]Point, len(points))
	lo, hi := Point{math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1)}
	for i, p := range points {
		q := Point{p.X * c.scale, p.Y * c.scale}
		at[i] = q
		lo, hi = Point{min(lo.X, q.X), min(lo.Y, q.Y)}, Point{max(hi.X, q.X), max(hi.Y, q.Y)}
	}
	box := image.Rect(int(lo.X-half)-1, int(lo.Y-half)-1, int(hi.X+half)+2, int(hi.Y+half)+2)
	mask := c.newMask(box)
	for i := range mask.Pix {
		p := Point{float64(box.Min.X+i%mask.Stride) + 0.5, float64(box.Min.Y+i/mask.Stride) + 0.5}
		d := math.Inf(1)
		for n := range at[1:] {
			d = min(d, distance(p, at[n], at[n+1]))
		}
		mask.Pix[i] = uint8(math.Round(255 * min(max(half+0.5-d, 0), 1)))
	}
	c.stamp(mask, box, col)
}

// distance is how far p is from the line between a and b.
func distance(p, a, b Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	t := 0.0
	if length := dx*dx + dy*dy; length > 0 {
		t = min(max(((p.X-a.X)*dx+(p.Y-a.Y)*dy)/length, 0), 1)
	}
	return math.Hypot(p.X-a.X-t*dx, p.Y-a.Y-t*dy)
}

// Arc returns points on a circle, from and to in radians, clockwise from
// the right.
func Arc(center Point, radius, from, to float64) []Point {
	const step = math.Pi / 24
	n := int(math.Ceil((to - from) / step))
	out := make([]Point, n+1)
	for i := range out {
		sin, cos := math.Sincos(from + (to-from)*float64(i)/float64(n))
		out[i] = Point{center.X + radius*cos, center.Y + radius*sin}
	}
	return out
}

// paint fills the path that build makes. box is where it is, in device
// pixels.
func (c *Canvas) paint(box image.Rectangle, col color.RGBA, build func(*pen)) {
	if box.Empty() || !box.Overlaps(c.dst.Rect) {
		return
	}
	c.raster.Reset(box.Dx(), box.Dy())
	c.raster.DrawOp = draw.Src
	build(&pen{z: &c.raster, x: float64(box.Min.X), y: float64(box.Min.Y)})
	mask := c.newMask(box)
	c.raster.Draw(mask, mask.Rect, image.Opaque, image.Point{})
	c.stamp(mask, box, col)
}

// newMask is a mask for the box. The next one uses the same memory.
func (c *Canvas) newMask(box image.Rectangle) *image.Alpha {
	size := box.Dx() * box.Dy()
	if cap(c.mask) < size {
		c.mask = make([]uint8, size)
	}
	return &image.Alpha{Pix: c.mask[:size], Stride: box.Dx(), Rect: image.Rect(0, 0, box.Dx(), box.Dy())}
}

// stamp paints a colour through a mask.
func (c *Canvas) stamp(mask *image.Alpha, box image.Rectangle, col color.RGBA) {
	draw.DrawMask(c.dst, box, image.NewUniform(col), image.Point{}, mask, image.Point{}, draw.Over)
}

// pen adds to a path, in device pixels.
type pen struct {
	z    *vector.Rasterizer
	x, y float64 // the top left corner of the path's box
}

func (p *pen) move(x, y float64) { p.z.MoveTo(float32(x-p.x), float32(y-p.y)) }
func (p *pen) line(x, y float64) { p.z.LineTo(float32(x-p.x), float32(y-p.y)) }
func (p *pen) quad(bx, by, x, y float64) {
	p.z.QuadTo(float32(bx-p.x), float32(by-p.y), float32(x-p.x), float32(y-p.y))
}
func (p *pen) cube(bx, by, cx, cy, x, y float64) {
	p.z.CubeTo(float32(bx-p.x), float32(by-p.y), float32(cx-p.x), float32(cy-p.y), float32(x-p.x), float32(y-p.y))
}
func (p *pen) close() { p.z.ClosePath() }

// bend is where the control points of a quarter circle sit, as a share of
// its radius from the corner.
const bend = 0.4477

func (p *pen) round(box image.Rectangle, r float64, reverse bool) {
	x0, y0, x1, y1 := float64(box.Min.X), float64(box.Min.Y), float64(box.Max.X), float64(box.Max.Y)
	r = min(r, (x1-x0)/2, (y1-y0)/2)
	k := r * bend
	if reverse {
		p.move(x0+r, y0)
		p.cube(x0+k, y0, x0, y0+k, x0, y0+r)
		p.line(x0, y1-r)
		p.cube(x0, y1-k, x0+k, y1, x0+r, y1)
		p.line(x1-r, y1)
		p.cube(x1-k, y1, x1, y1-k, x1, y1-r)
		p.line(x1, y0+r)
		p.cube(x1, y0+k, x1-k, y0, x1-r, y0)
	} else {
		p.move(x0+r, y0)
		p.line(x1-r, y0)
		p.cube(x1-k, y0, x1, y0+k, x1, y0+r)
		p.line(x1, y1-r)
		p.cube(x1, y1-k, x1-k, y1, x1-r, y1)
		p.line(x0+r, y1)
		p.cube(x0+k, y1, x0, y1-k, x0, y1-r)
		p.line(x0, y0+r)
		p.cube(x0, y0+k, x0+k, y0, x0+r, y0)
	}
	p.close()
}
