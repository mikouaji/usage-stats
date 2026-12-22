// Package wm sets window state that a Wayland client can't set itself: keep
// above, skip taskbar and Alt+Tab, virtual desktops and the position. It loads
// one-shot KWin scripts over D-Bus. Each script reports the window's geometry
// and desktops back to this process over D-Bus.
package wm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	kwinService     = "org.kde.KWin"
	reportPath      = dbus.ObjectPath("/local/usagestats/wm")
	reportInterface = "local.usagestats.WM"
)

// Rect is a window frame in KWin's global logical coordinates.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Options says what a script changes. The zero value only reads the state.
type Options struct {
	// Apply sets keep above, skip taskbar, pager and Alt+Tab, and the desktops.
	Apply       bool
	Above       bool
	AllDesktops bool
	// DesktopID pins the window to that desktop when AllDesktops is false.
	// Empty means the desktop the user is on.
	DesktopID string
	// Move places the window at Position.
	Move     bool
	Position Rect
}

// State is what KWin reports about the window.
type State struct {
	Found          bool     `json:"found"`
	Frame          Rect     `json:"frame"`
	CurrentDesktop string   `json:"current"`
	AllDesktops    bool     `json:"all"`
	Desktops       []string `json:"on"`
}

// OnCurrentDesktop says whether the user can see the window on the desktop
// they are on.
func (s State) OnCurrentDesktop() bool {
	if s.AllDesktops {
		return true
	}
	for _, d := range s.Desktops {
		if d == s.CurrentDesktop {
			return true
		}
	}
	return false
}

var (
	mu       sync.Mutex
	conn     *dbus.Conn
	waiters  = map[string]chan string{}
	waitMu   sync.Mutex
	sequence atomic.Int64
)

type receiver struct{}

// Report is called by the KWin script.
func (receiver) Report(token, payload string) *dbus.Error {
	waitMu.Lock()
	ch := waiters[token]
	waitMu.Unlock()
	if ch != nil {
		select {
		case ch <- payload:
		default:
		}
	}
	return nil
}

func session() (*dbus.Conn, error) {
	mu.Lock()
	defer mu.Unlock()
	if conn != nil {
		return conn, nil
	}
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	if err := c.ExportMethodTable(map[string]any{"Report": receiver{}.Report}, reportPath, reportInterface); err != nil {
		c.Close()
		return nil, err
	}
	conn = c
	return conn, nil
}

const scriptTemplate = `
const pid = %d;
const opts = %s;
let found = null;
for (const w of workspace.windowList()) {
  if (w.pid !== pid || !w.normalWindow) continue;
  if (opts.apply) {
    w.keepAbove = opts.above;
    w.skipTaskbar = true;
    w.skipPager = true;
    w.skipSwitcher = true;
    if (opts.all) {
      w.onAllDesktops = true;
    } else {
      let target = workspace.currentDesktop;
      for (const d of workspace.desktops) if (d.id === opts.desktop) target = d;
      w.desktops = [target];
    }
  }
  if (opts.move) {
    // Only to a place that is on a connected screen (monitors change).
    const f = w.frameGeometry;
    const onScreen = workspace.screens.some(s => {
      const g = s.geometry;
      return opts.pos.x + 40 > g.x && opts.pos.x < g.x + g.width - 40 &&
             opts.pos.y >= g.y && opts.pos.y < g.y + g.height - 20;
    });
    if (onScreen) w.frameGeometry = {x: opts.pos.x, y: opts.pos.y, width: f.width, height: f.height};
  }
  const f = w.frameGeometry;
  found = {found: true, frame: {x: Math.round(f.x), y: Math.round(f.y), w: Math.round(f.width), h: Math.round(f.height)},
           current: workspace.currentDesktop.id, all: w.onAllDesktops, on: w.desktops.map(d => d.id)};
}
if (!found) found = {found: false, current: workspace.currentDesktop.id};
callDBus(%s, %s, %s, "Report", %s, JSON.stringify(found));
`

// Run runs one script and returns the window state KWin reports.
func Run(o Options) (State, error) {
	c, err := session()
	if err != nil {
		return State{}, err
	}
	names := c.Names()
	if len(names) == 0 {
		return State{}, errors.New("no D-Bus name")
	}
	opts, _ := json.Marshal(map[string]any{
		"apply": o.Apply, "above": o.Above, "all": o.AllDesktops, "desktop": o.DesktopID,
		"move": o.Move, "pos": o.Position,
	})
	token := strconv.FormatInt(sequence.Add(1), 10)
	src := fmt.Sprintf(scriptTemplate, os.Getpid(), opts,
		strconv.Quote(names[0]), strconv.Quote(string(reportPath)), strconv.Quote(reportInterface), strconv.Quote(token))

	ch := make(chan string, 1)
	waitMu.Lock()
	waiters[token] = ch
	waitMu.Unlock()
	defer func() {
		waitMu.Lock()
		delete(waiters, token)
		waitMu.Unlock()
	}()

	if err := runScript(c, src, token); err != nil {
		return State{}, err
	}
	select {
	case payload := <-ch:
		var s State
		if err := json.Unmarshal([]byte(payload), &s); err != nil {
			return State{}, err
		}
		return s, nil
	case <-time.After(2 * time.Second):
		return State{}, errors.New("kwin script did not report back")
	}
}

// RunUntilFound retries while the window is not mapped yet, for example
// right after it is shown.
func RunUntilFound(o Options, wait time.Duration) (State, error) {
	deadline := time.Now().Add(wait)
	for {
		s, err := Run(o)
		if err != nil || s.Found || time.Now().After(deadline) {
			return s, err
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func runScript(c *dbus.Conn, source, token string) error {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("usage-stats-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	name := fmt.Sprintf("usage-stats-%d-%s", os.Getpid(), token)
	path := filepath.Join(dir, name+".js")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		return err
	}
	defer os.Remove(path)

	scripting := c.Object(kwinService, "/Scripting")
	var id int32
	if err := scripting.Call("org.kde.kwin.Scripting.loadScript", 0, path, name).Store(&id); err != nil {
		return fmt.Errorf("kwin loadScript: %w", err)
	}
	if id < 0 {
		return errors.New("kwin refused the script")
	}
	defer scripting.Call("org.kde.kwin.Scripting.unloadScript", 0, name)
	obj := c.Object(kwinService, dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", id)))
	if err := obj.Call("org.kde.kwin.Script.run", 0).Err; err != nil {
		return fmt.Errorf("kwin run script: %w", err)
	}
	return nil
}
