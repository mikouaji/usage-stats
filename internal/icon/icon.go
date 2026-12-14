// Package icon draws the tray and app icon: two rings, one per service. The
// outer ring fills with the Claude 5-hour usage, the inner one with the
// OpenCode 5-hour usage, each in the colour of its own level. The ring of a
// service that isn't installed is not drawn.
package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Colours of the Breeze Moss palette (frontend/src/theme.css).
var (
	track    = color.NRGBA{0xA1, 0xA9, 0xB1, 0x70}
	normal   = color.NRGBA{0xA9, 0xD3, 0x7A, 0xFF}
	warning  = color.NRGBA{0xF6, 0x74, 0x00, 0xFF}
	critical = color.NRGBA{0xDA, 0x44, 0x53, 0xFF}
)

// Level picks a ring's fill colour.
type Level int

const (
	LevelNormal Level = iota
	LevelWarning
	LevelCritical
)

var fills = map[Level]color.NRGBA{LevelNormal: normal, LevelWarning: warning, LevelCritical: critical}

// Ring is one ring of the icon. A negative Fraction means no data: the ring
// shows only its track.
type Ring struct {
	Fraction float64 // 0..1 of the ring to fill
	Level    Level
	Hidden   bool // not drawn at all
}

// NoData is a ring without data; Hidden is a ring that isn't drawn.
var (
	NoData = Ring{Fraction: -1}
	Hidden = Ring{Hidden: true}
)

// Rings renders a size×size PNG with the outer and inner ring.
func Rings(size int, outer, inner Ring) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := float64(size) / 2
	bands := []struct {
		ring     Ring
		from, to float64 // radius band, as a share of the half size
	}{
		{outer, 0.70, 0.98},
		{inner, 0.30, 0.58},
	}
	const ss = 4 // supersampling per axis
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var out color.NRGBA
			for _, b := range bands {
				if b.ring.Hidden {
					continue
				}
				var tr, fl int
				for sy := 0; sy < ss; sy++ {
					for sx := 0; sx < ss; sx++ {
						px := float64(x) + (float64(sx)+0.5)/ss - c
						py := float64(y) + (float64(sy)+0.5)/ss - c
						r := math.Hypot(px, py) / c
						if r < b.from || r > b.to {
							continue
						}
						// Angle clockwise from 12 o'clock, 0..1.
						a := math.Atan2(px, -py) / (2 * math.Pi)
						if a < 0 {
							a++
						}
						if b.ring.Fraction > 0 && a <= b.ring.Fraction {
							fl++
						} else {
							tr++
						}
					}
				}
				if tr+fl > 0 {
					total := float64(ss * ss)
					out = blend(track, float64(tr)/total, fills[b.ring.Level], float64(fl)/total)
				}
			}
			img.SetNRGBA(x, y, out)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// blend lays two partially covering colours over transparency.
func blend(a color.NRGBA, ca float64, b color.NRGBA, cb float64) color.NRGBA {
	aa := float64(a.A) / 255 * ca
	ba := float64(b.A) / 255 * cb
	outA := ba + aa*(1-ba)
	if outA <= 0 {
		return color.NRGBA{}
	}
	mix := func(av, bv uint8) uint8 {
		return uint8(math.Round((float64(bv)*ba + float64(av)*aa*(1-ba)) / outA))
	}
	return color.NRGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), uint8(math.Round(outA * 255))}
}
