package ui

import (
	"image/color"
	"math"

	"usage-stats/internal/draw"
	"usage-stats/internal/usage"
)

// The palette: Breeze, with a moss green in place of the blue.
var (
	background = color.RGBA{0x20, 0x23, 0x26, 0xff}
	track      = color.RGBA{0x31, 0x36, 0x3b, 0xff}
	edge       = color.RGBA{0x3b, 0x40, 0x45, 0xff}
	text       = color.RGBA{0xfc, 0xfc, 0xfc, 0xff}
	muted      = color.RGBA{0xa1, 0xa9, 0xb1, 0xff}
	good       = color.RGBA{0xa9, 0xd3, 0x7a, 0xff}
	warning    = color.RGBA{0xf6, 0x74, 0x00, 0xff}
	critical   = color.RGBA{0xda, 0x44, 0x53, 0xff}

	// Tooltips look like those of the desktop, Breeze Dark.
	tipBackground = color.RGBA{0x29, 0x2c, 0x30, 0xff}
	tipEdge       = color.RGBA{0x53, 0x56, 0x59, 0xff}
)

func levelColor(level string) color.RGBA {
	switch level {
	case usage.LevelWarning:
		return warning
	case usage.LevelCritical:
		return critical
	}
	return good
}

// mix is a at share 0, b at share 1.
func mix(a, b color.RGBA, share float64) color.RGBA {
	m := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*share)) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 0xff}
}

// styles are the text styles of the window.
type styles struct {
	body, strong draw.Style // strong is for the main button
	small        draw.Style
	number       draw.Style // percentages
	name         draw.Style // services and the settings title
	tip          draw.Style
}

func loadStyles() (styles, error) {
	fonts, err := draw.LoadFonts("Noto Sans", 400, 600)
	if err != nil {
		return styles{}, err
	}
	regular, semibold := fonts[0], fonts[1]
	return styles{
		body:   draw.Style{Font: regular, Size: 12.5, Height: 1.35},
		strong: draw.Style{Font: semibold, Size: 12.5, Height: 1.35},
		small:  draw.Style{Font: regular, Size: 11, Height: 1.35},
		number: draw.Style{Font: semibold, Size: 13.5, Height: 1.1},
		name:   draw.Style{Font: semibold, Size: 13, Height: 1.35},
		tip:    draw.Style{Font: regular, Size: 13.33, Height: 1.35},
	}, nil
}

// iconSize is the size of the button icons, which are drawn on a 16×16 grid.
const iconSize = 14

// icon is a set of lines on the grid.
type icon [][]draw.Point

var (
	iconRefresh = icon{
		draw.Arc(draw.Point{X: 8, Y: 8}, 5.5, 0, 7*math.Pi/4),
		{{X: 13.5, Y: 2.5}, {X: 13.5, Y: 5.5}, {X: 10.5, Y: 5.5}},
	}
	iconLess    = icon{{{X: 3, Y: 6}, {X: 13, Y: 6}}, {{X: 3, Y: 10}, {X: 13, Y: 10}}}
	iconMore    = icon{{{X: 3, Y: 4}, {X: 13, Y: 4}}, {{X: 3, Y: 8}, {X: 13, Y: 8}}, {{X: 3, Y: 12}, {X: 13, Y: 12}}}
	iconSliders = icon{
		{{X: 2.5, Y: 4.5}, {X: 8.5, Y: 4.5}}, {{X: 11.5, Y: 4.5}, {X: 13.5, Y: 4.5}},
		{{X: 2.5, Y: 11.5}, {X: 4.5, Y: 11.5}}, {{X: 7.5, Y: 11.5}, {X: 13.5, Y: 11.5}},
		draw.Arc(draw.Point{X: 10, Y: 4.5}, 1.5, 0, 2*math.Pi),
		draw.Arc(draw.Point{X: 6, Y: 11.5}, 1.5, 0, 2*math.Pi),
	}
	iconClose = icon{{{X: 4, Y: 4}, {X: 12, Y: 12}}, {{X: 12, Y: 4}, {X: 4, Y: 12}}}
)

// paint draws the icon with its top left corner at x, y, turned clockwise by
// an angle in radians.
func (i icon) paint(c *draw.Canvas, x, y, angle float64, col color.RGBA) {
	const unit = iconSize / 16.0
	sin, cos := math.Sincos(angle)
	for _, line := range i {
		points := make([]draw.Point, len(line))
		for n, p := range line {
			dx, dy := p.X-8, p.Y-8
			points[n] = draw.Point{X: x + (8+dx*cos-dy*sin)*unit, Y: y + (8+dx*sin+dy*cos)*unit}
		}
		c.Stroke(points, 1.5*unit, col)
	}
}
