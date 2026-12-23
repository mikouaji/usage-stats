package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// stillDesktop reports whether animations are turned off in the KDE system
// settings.
func stillDesktop() bool {
	dir, err := os.UserConfigDir()
	if err != nil {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dir, "kdeglobals"))
	return err == nil && animationsOff(string(raw))
}

// animationsOff looks for a zero AnimationDurationFactor in a kdeglobals
// file.
func animationsOff(kdeglobals string) bool {
	group := ""
	for line := range strings.Lines(kdeglobals) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			group = line
		}
		if key, value, _ := strings.Cut(line, "="); group == "[KDE]" && key == "AnimationDurationFactor" {
			factor, err := strconv.ParseFloat(value, 64)
			return err == nil && factor == 0
		}
	}
	return false
}

// tween moves a value from one place to another.
type tween struct {
	from, to float64
	start    time.Time
}

// ease follows a value: when it changes, the result moves there over a time.
// The first value is taken as it is.
func (v *View) ease(id string, value float64, over time.Duration, now time.Time) float64 {
	t := v.tweens[id]
	if t == nil || v.still {
		v.tweens[id] = &tween{from: value, to: value}
		return value
	}
	at := func() float64 {
		left := 1 - min(float64(now.Sub(t.start))/float64(over), 1)
		return t.to + (t.from-t.to)*left*left
	}
	if value != t.to {
		t.from, t.to, t.start = at(), value, now
	}
	if now.Sub(t.start) < over {
		v.animating = true
	}
	return at()
}
