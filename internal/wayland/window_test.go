package wayland

import (
	"image"
	"testing"
	"time"
)

func TestWishedSizes(t *testing.T) {
	w := &Window{width: 360, height: 300}
	w.SetSize(360, 246)
	if w.wished(image.Pt(360, 300)) {
		t.Error("the size from before SetSize counts as a wish")
	}
	if !w.wished(image.Pt(500, 400)) {
		t.Error("a new size right after SetSize doesn't count")
	}
	w.ownAt = time.Now().Add(-time.Minute)
	if !w.wished(image.Pt(360, 300)) {
		t.Error("an old size doesn't count much later")
	}
	for _, size := range []image.Point{{360, 247}, {358, 246}} {
		if w.wished(size) {
			t.Errorf("%v, a rounded size, counts as a wish", size)
		}
	}
}
