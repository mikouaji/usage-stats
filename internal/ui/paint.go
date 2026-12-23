package ui

import (
	"image/color"
	"math"
	"time"

	"usage-stats/internal/draw"
	"usage-stats/internal/wayland"
)

// Sizes, in window pixels.
const (
	pad       = 12.0 // left and right of the content
	gap       = 8.0  // between columns
	barHeight = 28.0 // the title bar with its line
	meterSize = 6.0
	// A narrower window puts each bar under its texts.
	narrow = 252.0
)

// painter goes over the window once, to paint it or, with a blank canvas, to
// measure it. The methods that paint something with a height return it.
type painter struct {
	*View
	c     *draw.Canvas
	now   time.Time
	areas []area
	// view cuts off areas that are scrolled out of sight.
	view draw.Rect
	// dim fades texts and bars into the background.
	dim bool
}

// add makes a part of the window react to the mouse or the keyboard, and
// marks it when the keyboard is on it.
func (p *painter) add(a area) {
	if p.c.Blank() {
		return
	}
	if a.tab && a.id == p.focus && (p.marked || a.id == fieldID) {
		p.c.Ring(a.box.Grow(3), 7, 2, text)
	}
	a.box = a.box.Intersect(p.view)
	p.areas = append(p.areas, a)
}

func (p *painter) hovered(box draw.Rect) bool {
	return p.inside && box.Intersect(p.view).Contains(p.x, p.y)
}

func (p *painter) ink(col color.RGBA) color.RGBA {
	if p.dim {
		return mix(background, col, 0.65)
	}
	return col
}

func (p *painter) left(s draw.Style, t string, x, y float64, col color.RGBA) {
	p.c.Text(s, t, x, y, p.ink(col))
}

// right paints a text that ends at x.
func (p *painter) right(s draw.Style, t string, x, y float64, col color.RGBA) {
	if !p.c.Blank() {
		p.left(s, t, x-s.Width(t), y, col)
	}
}

// lines paints a text over as many lines as it needs.
func (p *painter) lines(s draw.Style, t string, x, y, width float64, col color.RGBA) float64 {
	all := s.Wrap(t, width)
	for i, line := range all {
		p.left(s, line, x, y+float64(i)*s.LineHeight(), col)
	}
	return float64(len(all)) * s.LineHeight()
}

// window paints everything. It returns the height that the window needs, and
// makes do with the height it has.
func (p *painter) window(width, height float64) float64 {
	p.c.Clear(background)
	p.view = draw.Rect{X: 1, Y: 1, W: width - 2, H: height - 2}
	now := newContent(p.snap, p.notice, p.now)
	var need float64
	if p.compact() {
		need = p.compactPage(now, width, height)
	} else {
		p.titleBar(now.status, width)
		body := draw.Rect{X: 1, Y: 1 + barHeight, W: width - 2, H: height - barHeight - 2}
		p.view = body
		p.c.Clip(body, func() { need = p.page(now, width, body.Y-p.scroll) })
		if !p.c.Blank() {
			p.scrollbar(body, need)
		}
		need += barHeight + 2
	}
	p.c.Border(draw.Rect{W: width, H: height}, edge)
	return need
}

// page paints what is under the title bar.
func (p *painter) page(now content, width, y float64) float64 {
	switch {
	case p.form != nil:
		return p.formPage(width, y)
	case len(now.cards) == 0:
		return 12 + p.lines(p.styles.body, now.empty, 1+pad, y+12, width-2-2*pad, muted) + 12
	}
	var all []row
	for _, c := range now.cards {
		all = append(all, c.rows...)
	}
	cols := p.columns(all, 1+pad, width-1-pad, width <= narrow)
	top := y
	for i, c := range now.cards {
		if i > 0 {
			p.c.Fill(draw.Rect{X: 1, Y: y, W: width - 2, H: p.c.Line()}, edge)
			y++
		}
		y += p.card(c, cols, y)
	}
	return y - top
}

// scrollbar shows where the content is when it doesn't fit. When the content
// got shorter, it also brings the end of it back into view.
func (p *painter) scrollbar(body draw.Rect, need float64) {
	p.overflow = max(math.Ceil(need-body.H), 0)
	if p.scroll > p.overflow {
		p.scroll = p.overflow
		p.animating = true // draw again
	}
	if p.overflow == 0 || !p.inside {
		return
	}
	size := max(body.H*body.H/need, 20)
	at := body.Y + (body.H-size)*p.scroll/p.overflow
	p.c.Round(draw.Rect{X: body.X + body.W - 6, Y: at + 2, W: 4, H: size - 4}, 2, mix(background, muted, 0.6))
}

// ---- Title bar ----

func (p *painter) titleBar(status string, width float64) {
	const size = 24.0
	x := width - 1 - 4 - 4*size
	p.add(area{id: "bar", box: draw.Rect{X: 1, Y: 1, W: width - 2, H: barHeight}, drag: true})
	if !p.c.Blank() {
		s := p.styles.small
		p.left(s, s.Fit(status, x-1-pad), 1+pad, 1+(barHeight-1-s.LineHeight())/2, muted)
	}
	turn := 0.0
	if p.snap.Refreshing && !p.still {
		turn = float64(p.now.UnixNano()%int64(spinTime)) / float64(spinTime) * 2 * math.Pi
		p.animating = p.animating || !p.c.Blank()
	}
	y := 1 + (barHeight-1-size)/2
	const refreshTip = "Refresh now (a service waiting after a rate limit, or read in the last minute, is skipped)"
	p.tool("refresh", refreshTip, iconRefresh, turn, x, y, size, false, p.refresh)
	p.tool("compact", "Compact", iconLess, 0, x+size, y, size, false, func() { p.act.SetCompact(true) })
	p.tool("settings", "Settings", iconSliders, 0, x+2*size, y, size, p.form != nil, p.toggleForm)
	p.tool("hide", "Hide (Esc)", iconClose, 0, x+3*size, y, size, false, p.act.Hide)
	p.c.Fill(draw.Rect{X: 1, Y: barHeight, W: width - 2, H: p.c.Line()}, edge)
}

// tool paints a square button with an icon.
func (p *painter) tool(id, tip string, i icon, turn, x, y, size float64, on bool, click func()) {
	box := draw.Rect{X: x, Y: y, W: size, H: size}
	col := muted
	if on || p.hovered(box) {
		col = text
		p.c.Round(box, 5, track)
	}
	i.paint(p.c, x+(size-iconSize)/2, y+(size-iconSize)/2, turn, col)
	p.add(area{id: id, box: box, tip: tip, cursor: wayland.CursorPointer, click: click, tab: true})
}

// ---- Limits ----

func (p *painter) card(c card, cols columns, y float64) float64 {
	top := y
	y += 9
	y += p.cardHead(c, cols, y) + 6
	if c.message != "" {
		col := muted
		if c.failed {
			col = critical
		}
		y += p.lines(p.styles.small, c.message, cols.left, y-2, cols.right-cols.left, col) - 2 + 6
	}
	y += p.rows(c.rows, cols, y, cols.rowGap())
	return y + 10 - top
}

func (p *painter) cardHead(c card, cols columns, y float64) float64 {
	name, small := p.styles.name, p.styles.small
	nameWidth := name.Width(c.name)
	box := draw.Rect{X: cols.left, Y: y, W: nameWidth, H: name.LineHeight()}
	p.left(name, c.name, box.X, y, text)
	if c.link != "" {
		if p.hovered(box) {
			p.c.Fill(draw.Rect{X: box.X, Y: y + name.Baseline() + 3, W: nameWidth, H: p.c.Line()}, text)
		}
		p.add(area{id: "link/" + c.name, box: box, tip: "Open " + c.link, cursor: wayland.CursorPointer,
			click: func() { p.act.Open(c.link) }, tab: true})
	}

	col := muted
	if c.noteGood {
		col = good
	}
	lines := small.Wrap(c.note, cols.right-cols.left-nameWidth-gap)
	// On one line with the name.
	noteTop := y + name.Baseline() - small.Baseline()
	widest := 0.0
	for i, line := range lines {
		p.right(small, line, cols.right, noteTop+float64(i)*small.LineHeight(), col)
		widest = max(widest, small.Width(line))
	}
	height := float64(len(lines)) * small.LineHeight()
	p.add(area{id: "note/" + c.name, box: draw.Rect{X: cols.right - widest, Y: noteTop, W: widest, H: height}, tip: c.noteTip})
	return max(name.LineHeight(), noteTop+height-y)
}

// columns are where the parts of a row go: the label, the bar, the percentage
// and the time. The label column is as wide as the longest label, so that all
// bars line up.
type columns struct {
	left, right float64
	bar, barEnd float64
	percentEnd  float64 // where the percentage ends
	whenEnd     float64
	stacked     bool // the bar is under the texts, and the time comes before the percentage
}

func (p *painter) columns(rows []row, left, right float64, stacked bool) columns {
	var label, percent, when float64
	for _, r := range rows {
		label = max(label, p.styles.body.Width(r.label))
		if r.note != "" {
			when = max(when, p.styles.number.Width(unknown))
			continue
		}
		// Room for two digits at least, so that the bars don't jump at 10%.
		percent = max(percent, 2.6*p.styles.number.Size, p.styles.number.Width(r.percent))
		when = max(when, p.styles.small.Width(r.when))
	}
	if stacked {
		return columns{left: left, right: right, bar: left, barEnd: right, percentEnd: right, whenEnd: right - percent - gap, stacked: true}
	}
	c := columns{left: left, right: right, bar: left + label + gap, whenEnd: right, percentEnd: right - when - gap}
	c.barEnd = max(c.percentEnd-percent-gap, c.bar+36)
	return c
}

func (c columns) rowGap() float64 {
	if c.stacked {
		return 8
	}
	return 7
}

func (p *painter) rows(rows []row, cols columns, y, between float64) float64 {
	top := y
	for i, r := range rows {
		if i > 0 {
			y += between
		}
		p.dim = r.stale
		if r.note != "" {
			y += p.noteRow(r, cols, y)
		} else {
			y += p.limitRow(r, cols, y)
		}
		p.dim = false
	}
	return y - top
}

func (p *painter) limitRow(r row, cols columns, y float64) float64 {
	st := p.styles
	height := st.body.LineHeight()
	textTop := func(s draw.Style) float64 { return y + (height-s.LineHeight())/2 }
	labelEnd := cols.bar - gap
	if cols.stacked {
		labelEnd = cols.whenEnd - st.small.Width(r.when) - gap
	}

	label := r.label
	if !p.c.Blank() {
		label = st.body.Fit(r.label, labelEnd-cols.left+0.1)
	}
	p.left(st.body, label, cols.left, y, text)
	p.right(st.number, r.percent, cols.percentEnd, textTop(st.number), levelColor(r.level))
	p.right(st.small, r.when, cols.whenEnd, textTop(st.small), muted)

	meterTop := y + (height-meterSize)/2
	total := height
	if cols.stacked {
		meterTop = y + height + 3
		total += 3 + meterSize
	}
	meter := draw.Rect{X: cols.bar, Y: meterTop, W: cols.barEnd - cols.bar, H: meterSize}
	p.meter(r, meter)

	whenWidth := st.small.Width(r.when)
	p.add(area{id: "label/" + r.id, box: draw.Rect{X: cols.left, Y: y, W: labelEnd - cols.left, H: height}, tip: r.labelTip, drag: p.compact()})
	p.add(area{id: "meter/" + r.id, box: draw.Rect{X: meter.X, Y: meterTop - 3, W: meter.W, H: 12}, tip: r.meterTip, drag: p.compact()})
	p.add(area{id: "when/" + r.id, box: draw.Rect{X: cols.whenEnd - whenWidth, Y: y, W: whenWidth, H: height}, tip: r.whenTip, drag: p.compact()})
	return total
}

// meter paints a bar, with a tick that shows how far through its window the
// clock is.
func (p *painter) meter(r row, box draw.Rect) {
	if p.c.Blank() {
		return
	}
	p.c.Round(box, 3, p.ink(track))
	if used := p.ease("used/"+r.id, r.used, 400*time.Millisecond, p.now); used > 0 {
		p.c.Round(draw.Rect{X: box.X, Y: box.Y, W: box.W * used, H: box.H}, 3, p.ink(levelColor(r.level)))
	}
	if r.elapsed >= 0 {
		tick := draw.Rect{X: box.X + box.W*r.elapsed - 1, Y: box.Y - 3, W: 2, H: 12}
		p.c.Round(tick.Grow(1.5), 2.5, background)
		p.c.Round(tick, 1, p.ink(text))
	}
}

// noteRow says why there is no limit to show.
func (p *painter) noteRow(r row, cols columns, y float64) float64 {
	st := p.styles
	height, base := st.body.LineHeight(), y+st.body.Baseline()
	p.left(st.body, r.label, cols.left, y, text)
	p.right(st.number, unknown, cols.right, base-st.number.Baseline(), text)
	x := cols.bar
	if cols.stacked {
		x = cols.left + st.body.Width(r.label) + gap
	}
	if !p.c.Blank() {
		end := cols.right - st.number.Width(unknown) - gap
		p.left(st.small, st.small.Fit(r.note, end-x), x, base-st.small.Baseline(), muted)
	}
	p.add(area{id: "none/" + r.id, box: draw.Rect{X: cols.left, Y: y, W: cols.right - cols.left, H: height}, tip: r.noteTip, drag: p.compact()})
	return height
}

// ---- Compact mode ----

func (p *painter) compactPage(now content, width, height float64) float64 {
	const size, toolsWidth = 22.0, 2 + 22 + 7
	p.add(area{id: "grab", box: draw.Rect{X: 0, Y: 0, W: width, H: height}, drag: true})

	left, right := 1.0+10, width-1-toolsWidth-4
	paint := func(y float64) float64 {
		if len(now.compact) == 0 {
			return p.lines(p.styles.body, now.empty, left, y, right-left, muted)
		}
		return p.rows(now.compact, p.columns(now.compact, left, right, width <= narrow), y, 6)
	}
	canvas := p.c
	p.c = &draw.Canvas{} // measure first, to centre it
	need := paint(0)
	p.c = canvas
	if !p.c.Blank() {
		paint((height - need) / 2)
		x, y := width-1-toolsWidth+2, height/2-size-1
		p.tool("full", "Show everything", iconMore, 0, x, y, size, false, func() { p.act.SetCompact(false) })
		p.tool("hide", "Hide (Esc)", iconClose, 0, x, y+size+2, size, false, p.act.Hide)
	}
	return need + 2*8 + 2
}

// ---- Settings ----

const fieldID = "minutes"

func (p *painter) formPage(width, y float64) float64 {
	st, f := p.styles, p.form
	left, right, top := 1+pad, width-1-pad, y
	y += 10
	p.left(st.name, "Settings", left, y, text)
	y += st.name.LineHeight() + 2 + 10

	// The refresh interval.
	const rowHeight = 24.0
	p.left(st.body, "Refresh every", left, y+(rowHeight-st.body.LineHeight())/2, text)
	p.right(st.body, "min", right, y+(rowHeight-st.body.LineHeight())/2, muted)
	field := draw.Rect{X: right - st.body.Width("min") - 6 - 45, Y: y + 0.5, W: 45, H: st.body.LineHeight() + 6}
	p.add(area{id: "minutes-row", box: draw.Rect{X: left, Y: y, W: right - left, H: rowHeight}, click: p.focusField, stop: fieldID})
	p.field(field)
	y += rowHeight + 10

	for _, s := range []struct {
		label, note string
		on          *bool
	}{
		{"Compact", "", &f.draft.Compact},
		{"Always on top", "", &f.draft.AlwaysOnTop},
		{"All desktops", "Off keeps it on the desktop where you open it", &f.draft.AllDesktops},
	} {
		y += p.toggle(s.label, s.note, s.on, left, right, y) + 10
	}
	if f.err != "" {
		y += p.lines(st.small, f.err, left, y, right-left, critical) + 10
	}

	y += 2
	x := left + p.button("Save", st.strong, background, text, text, left, y, p.save) + 6
	p.button("Cancel", st.body, text, background, edge, x, y, p.closeForm)
	y += st.body.LineHeight() + 10 + 10

	quit := draw.Rect{X: left, Y: y, W: st.small.Width("Quit Usage Stats"), H: st.small.LineHeight()}
	p.left(st.small, "Quit Usage Stats", left, y, muted)
	p.c.Fill(draw.Rect{X: left, Y: y + st.small.Baseline() + 3, W: quit.W, H: p.c.Line()}, muted)
	p.add(area{id: "quit", box: quit, cursor: wayland.CursorPointer, click: p.act.Quit, tab: true})
	return y + quit.H + 12 - top
}

func (v *View) focusField() {
	v.setFocus(fieldID, false)
	v.form.toEnd()
}

// field is where the user types the refresh interval.
func (p *painter) field(box draw.Rect) {
	p.c.Round(box, 5, track)
	p.c.Ring(box, 5, 1, edge)
	st, f := p.styles.body, p.form
	x, y := box.X+box.W-7-st.Width(f.minutes), box.Y+3
	if p.focus == fieldID {
		if f.all {
			p.c.Fill(draw.Rect{X: x, Y: y, W: st.Width(f.minutes), H: st.LineHeight()}, mix(track, good, 0.4))
		} else {
			p.c.Fill(draw.Rect{X: x + st.Width(f.minutes[:f.caret]), Y: y + 1, W: 1, H: st.LineHeight() - 2}, text)
		}
	}
	p.left(st, f.minutes, x, y, muted)
	p.add(area{id: fieldID, box: box, cursor: wayland.CursorText, click: p.focusField, tab: true})
}

// toggle paints a switch with its label. A click on either flips it.
func (p *painter) toggle(label, note string, on *bool, left, right, y float64) float64 {
	st := p.styles
	const width, height = 30.0, 17.0
	textWidth := right - left - width - 10
	need := st.body.LineHeight()
	var notes []string
	if note != "" {
		notes = st.small.Wrap(note, textWidth)
		need += float64(len(notes)) * st.small.LineHeight()
	}
	row := draw.Rect{X: left, Y: y, W: right - left, H: max(need, 24)}
	textTop := y + (row.H-need)/2
	p.left(st.body, label, left, textTop, text)
	for i, line := range notes {
		p.left(st.small, line, left, textTop+st.body.LineHeight()+float64(i)*st.small.LineHeight(), muted)
	}

	at := 0.0
	if *on {
		at = 1
	}
	if !p.c.Blank() {
		at = p.ease("switch/"+label, at, 120*time.Millisecond, p.now)
	}
	rail := draw.Rect{X: right - width, Y: y + (row.H-height)/2, W: width, H: height}
	p.c.Round(rail, height/2, mix(track, good, at))
	p.c.Ring(rail, height/2, 1, edge)
	p.c.Round(draw.Rect{X: rail.X + 2 + 13*at, Y: rail.Y + 2, W: 13, H: 13}, 6.5, mix(muted, background, at))

	flip := func() {
		*on = !*on
		p.win.Redraw()
	}
	p.add(area{id: "row/" + label, box: row, click: flip, stop: "switch/" + label})
	p.add(area{id: "switch/" + label, box: rail, cursor: wayland.CursorPointer, click: flip, tab: true})
	return row.H
}

// button paints a button with a text and returns its width.
func (p *painter) button(label string, s draw.Style, ink, fill, border color.RGBA, x, y float64, click func()) float64 {
	box := draw.Rect{X: x, Y: y, W: s.Width(label) + 22, H: s.LineHeight() + 10}
	p.c.Round(box, 5, fill)
	p.c.Ring(box, 5, 1, border)
	p.left(s, label, x+11, y+5, ink)
	p.add(area{id: "button/" + label, box: box, cursor: wayland.CursorPointer, click: click, tab: true})
	return box.W
}
