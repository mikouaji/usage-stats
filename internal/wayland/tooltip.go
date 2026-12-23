package wayland

// Values of xdg_positioner used by tooltips.
const (
	bottom uint32 = 2 // of anchor and gravity
	slideX uint32 = 1
	flipY  uint32 = 8
)

// pointerSize keeps a tooltip clear of the mouse pointer.
const pointerSize = 20

// ShowTooltip opens a tooltip of the given size under the point x, y of the
// window. It may reach outside the window. Clicks go through it.
func (w *Window) ShowTooltip(x, y, width, height int, draw DrawFunc) {
	w.HideTooltip()
	if w.top == nil || !w.top.ready {
		return
	}
	c := w.conn
	s := w.newSurface(width, height, formatARGB, draw)

	place := c.newID(nil)
	c.send(w.wmBase, 1, place)                    // create_positioner
	c.send(place, 1, int32(width), int32(height)) // set_size
	x, y = min(max(x, 0), w.width-1), min(max(y, 0), w.height-1)
	c.send(place, 2, int32(x), int32(y), int32(1), int32(1)) // set_anchor_rect
	c.send(place, 6, int32(0), int32(pointerSize))           // set_offset
	c.send(place, 3, bottom)                                 // set_anchor
	c.send(place, 4, bottom)                                 // set_gravity
	c.send(place, 5, slideX|flipY)                           // set_constraint_adjustment
	s.role = c.newID(func(opcode uint16, _ *args) {
		if opcode == 1 { // popup_done
			w.HideTooltip()
		}
	})
	c.send(s.xdg, 2, s.role, w.top.xdg, place) // get_popup
	c.send(place, 0)                           // destroy

	none := c.newID(nil)
	c.send(w.compositor, 1, none) // create_region
	c.send(s.id, 5, none)         // set_input_region
	c.send(none, 0)               // destroy
	w.tip = s
	s.commit()
}

// HideTooltip closes the tooltip, if there is one.
func (w *Window) HideTooltip() {
	if w.tip != nil {
		w.tip.destroy()
		w.tip = nil
	}
}
