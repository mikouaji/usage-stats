package draw

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// Font is a font in one weight. It is not safe for concurrent use.
type Font struct {
	face            *font.Face
	unit            float64 // the size of a font unit at one pixel
	ascent, descent float64 // at one pixel
	shaper          shaping.HarfbuzzShaper
}

// weightNames are the fontconfig names of the weights.
var weightNames = map[int]string{400: "regular", 600: "semibold"}

// LoadFonts finds the font family in the given weights, 400 or 600. When the
// family isn't installed, fontconfig picks the closest one.
func LoadFonts(family string, weights ...int) ([]*Font, error) {
	type match struct {
		file  string
		index int
	}
	found := make([]match, len(weights))
	errs := make([]error, len(weights))
	var wg sync.WaitGroup
	for i, weight := range weights {
		wg.Go(func() {
			pattern := family + ",sans-serif:" + weightNames[weight]
			out, err := exec.Command("fc-match", "-f", "%{index} %{file}", pattern).Output()
			index, file, _ := strings.Cut(string(out), " ")
			n, _ := strconv.Atoi(index)
			// The high bits name a style of a variable font.
			found[i], errs[i] = match{file, n & 0xffff}, err
		})
	}
	wg.Wait()

	parsed := map[match]*font.Font{}
	fonts := make([]*Font, len(weights))
	for i, m := range found {
		if errs[i] != nil {
			return nil, fmt.Errorf("fc-match: %w", errs[i])
		}
		if parsed[m] == nil {
			data, err := os.ReadFile(m.file)
			if err != nil {
				return nil, err
			}
			faces, err := font.ParseTTC(bytes.NewReader(data))
			if err != nil || m.index >= len(faces) {
				return nil, fmt.Errorf("font %s: unreadable: %w", m.file, err)
			}
			parsed[m] = faces[m.index].Font
		}
		face := font.NewFace(parsed[m])
		face.SetVariations([]font.Variation{{Tag: opentype.MustNewTag("wght"), Value: float32(weights[i])}})
		f := &Font{face: face, unit: 1 / float64(face.Upem())}
		f.ascent, f.descent = 1.07, 0.29
		if e, ok := face.FontHExtents(); ok {
			f.ascent, f.descent = float64(e.Ascender)*f.unit, -float64(e.Descender)*f.unit
		}
		fonts[i] = f
	}
	return fonts, nil
}

// tabular makes every digit equally wide, so that numbers don't jump.
var tabular = []shaping.FontFeature{{Tag: opentype.MustNewTag("tnum"), Value: 1}}

// shape places the letters of a text. The result is in font units, because
// the shaper only works with whole pixel sizes.
func (f *Font) shape(s string) shaping.Output {
	runes := []rune(s)
	return f.shaper.Shape(shaping.Input{
		Text: runes, RunEnd: len(runes), Direction: di.DirectionLTR, Face: f.face,
		Size: fixed.I(int(f.face.Upem())), Script: language.Latin, Language: "en", FontFeatures: tabular,
	})
}

// Style is how a text looks. Height is the line height, as a multiple of
// the size.
type Style struct {
	Font   *Font
	Size   float64
	Height float64
}

// LineHeight is the height of one line.
func (s Style) LineHeight() float64 { return s.Size * s.Height }

// Baseline is how far the letters' base is below the top of the line.
func (s Style) Baseline() float64 {
	up, down := math.Round(s.Font.ascent*s.Size), math.Round(s.Font.descent*s.Size)
	return (s.LineHeight()-up-down)/2 + up
}

func units(v fixed.Int26_6) float64 { return float64(v) / 64 }

// Width is how wide the text is on one line.
func (s Style) Width(text string) float64 {
	if text == "" {
		return 0
	}
	return units(s.Font.shape(text).Advance) * s.Font.unit * s.Size
}

// Fit cuts the text to a width, with an ellipsis when it is too long.
func (s Style) Fit(text string, width float64) string {
	if s.Width(text) <= width {
		return text
	}
	runes := []rune(text)
	for n := len(runes) - 1; n > 0; n-- {
		if cut := strings.TrimRight(string(runes[:n]), " ") + "…"; s.Width(cut) <= width {
			return cut
		}
	}
	return ""
}

// Wrap breaks the text into lines of at most this width, at spaces and line
// breaks. A longer word gets a line of its own.
func (s Style) Wrap(text string, width float64) []string {
	var lines []string
	for part := range strings.SplitSeq(text, "\n") {
		line := ""
		for word := range strings.FieldsSeq(part) {
			switch {
			case line == "":
				line = word
			case s.Width(line+" "+word) <= width:
				line += " " + word
			default:
				lines = append(lines, line)
				line = word
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// Text paints one line, with its top left corner at x, y.
func (c *Canvas) Text(s Style, text string, x, y float64, col color.RGBA) {
	if c.Blank() || text == "" {
		return
	}
	size := s.Size * c.scale
	unit := size * s.Font.unit
	out := s.Font.shape(text)
	left := x * c.scale
	// On a whole pixel, so that the letters stand sharp.
	base := math.Round((y + s.Baseline()) * c.scale)
	box := image.Rect(int(left)-2, int(base-size*1.3), int(left+units(out.Advance)*unit)+3, int(base+size*0.5)+1)
	c.paint(box, col, func(p *pen) {
		for _, g := range out.Glyphs {
			gx, gy := left+units(g.XOffset)*unit, base-units(g.YOffset)*unit
			if o, ok := s.Font.face.GlyphData(g.GlyphID).(font.GlyphOutline); ok {
				p.outline(o.Segments, gx, gy, unit)
			}
			left += units(g.Advance) * unit
		}
	})
}

// outline adds a letter with its origin at x, y.
func (p *pen) outline(segments []opentype.Segment, x, y, unit float64) {
	at := func(q opentype.SegmentPoint) (float64, float64) { return x + float64(q.X)*unit, y - float64(q.Y)*unit }
	for i, s := range segments {
		ax, ay := at(s.Args[0])
		bx, by := at(s.Args[1])
		cx, cy := at(s.Args[2])
		switch s.Op {
		case opentype.SegmentOpMoveTo:
			if i > 0 {
				p.close()
			}
			p.move(ax, ay)
		case opentype.SegmentOpLineTo:
			p.line(ax, ay)
		case opentype.SegmentOpQuadTo:
			p.quad(ax, ay, bx, by)
		case opentype.SegmentOpCubeTo:
			p.cube(ax, ay, bx, by, cx, cy)
		}
	}
	if len(segments) > 0 {
		p.close()
	}
}
