package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"usage-stats/internal/autostart"
	"usage-stats/internal/config"
	"usage-stats/internal/usage"
	"usage-stats/internal/wm"
)

const (
	appName   = "Usage Stats"
	minWidth  = 220
	minHeight = 56
	maxFit    = 900 // tallest height the window grows to on its own

	// Events sent to the frontend.
	eventUsage    = "usage:update"
	eventSettings = "settings:update"
	eventFit      = "window:fit"

	// resizeGrace is how long after setting a size the window may still
	// report older sizes while GTK and KWin settle.
	resizeGrace = 1500 * time.Millisecond
	// sizeSaveDelay waits for a drag-resize to end before writing the size.
	sizeSaveDelay = 500 * time.Millisecond
)

// Width used until the user resizes the window in that mode.
var defaultWidth = map[string]int{"normal": 360, "compact": 300}

// AppService is bound to the frontend. It owns the window, the tray and the
// poller.
type AppService struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *tray
	store  *config.Store
	poller *usage.Poller

	mu       sync.Mutex
	visible  bool
	quitting bool
	// restoreDesktop is set until the first show: the window goes back to
	// the desktop it was pinned to, instead of the one the user is on.
	restoreDesktop bool
	// ownSize is the last size this app set, and ownSizeAt when. A size
	// change soon after is the app's own, not the user's.
	ownSize   config.Size
	ownSizeAt time.Time
	sizeSave  *time.Timer
	// userSized holds the modes the user has resized, before the size is
	// written to the config.
	userSized map[string]bool
}

func NewAppService(store *config.Store) *AppService {
	s := &AppService{store: store, restoreDesktop: true, userSized: map[string]bool{}}
	providers := []usage.Provider{&usage.Claude{}, &usage.OpenCode{}}
	cache := usage.DefaultCachePath()
	if fake := os.Getenv("USAGE_STATS_FAKE"); fake != "" && fake != "0" {
		providers = []usage.Provider{usage.Fake{Provider: "claude", RateLimited: fake == "ratelimited"}, usage.Fake{Provider: "opencode"}}
		cache = ""
	}
	s.poller = usage.NewPoller(
		providers,
		func() time.Duration { return time.Duration(store.Settings().RefreshMinutes) * time.Minute },
		cache,
		s.onSnapshot,
	)
	return s
}

// ---- Bound methods (called from the frontend) ----

// Snapshot returns the latest usage data.
func (s *AppService) Snapshot() usage.Snapshot { return s.poller.Snapshot() }

// Refresh reads now every service that may be read: not backing off after a
// rate limit and not read in the last minute. It returns the ids it skipped.
func (s *AppService) Refresh() []string { return s.poller.Refresh() }

// Settings returns the current settings.
func (s *AppService) Settings() config.Settings { return s.store.Settings() }

// SaveSettings stores the settings and applies them.
func (s *AppService) SaveSettings(in config.Settings) (config.Settings, error) {
	before := s.store.Settings()
	out, err := s.store.UpdateSettings(func(cur *config.Settings) { *cur = in })
	if err != nil {
		return out, fmt.Errorf("saving settings failed: %w", err)
	}
	s.afterSettings(before, out)
	return out, nil
}

// SetCompact switches between the full view and the two 5-hour bars.
func (s *AppService) SetCompact(on bool) {
	s.updateSettings(func(c *config.Settings) { c.Compact = on })
}

// Hide hides the window. The tray icon shows it again.
func (s *AppService) Hide() { s.hide() }

// FitHeight sizes the window to its content (CSS pixels) until the user
// resizes it in the current mode.
func (s *AppService) FitHeight(height int) {
	if s.window == nil || height <= 0 {
		return
	}
	mode := s.store.Settings().Mode()
	if _, ok := s.store.Window().Sizes[mode]; ok {
		return
	}
	// A resize by the user reflows the content and lands here first.
	if s.userResized() {
		return
	}
	s.mu.Lock()
	sized := s.userSized[mode]
	s.mu.Unlock()
	if sized {
		return
	}
	s.setSize(config.Size{W: defaultWidth[mode], H: min(max(height, minHeight), maxFit)})
}

// OpenURL opens a link in the default browser.
func (s *AppService) OpenURL(url string) {
	if err := s.app.Browser.OpenURL(url); err != nil {
		log.Printf("open url: %v", err)
	}
}

// Quit closes the app and removes the login autostart entry.
func (s *AppService) Quit() { s.quit() }

// ---- Setup ----

func (s *AppService) attach(app *application.App, autostarted bool) {
	s.app = app
	win := s.store.Window()
	mode := s.store.Settings().Mode()
	initial := config.Size{W: defaultWidth[mode], H: 300}
	if size, ok := win.Sizes[mode]; ok {
		initial = size
	}
	s.ownSize = initial

	s.window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            appName,
		Width:            initial.W,
		Height:           initial.H,
		MinWidth:         minWidth,
		MinHeight:        minHeight,
		Frameless:        true,
		Hidden:           true,
		BackgroundColour: application.NewRGB(0x20, 0x23, 0x26), // palette background
		URL:              "/",
	})
	// Closing (Alt+F4) hides the window instead of quitting.
	s.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		s.mu.Lock()
		quitting := s.quitting
		s.mu.Unlock()
		if !quitting {
			e.Cancel()
			go s.hide()
		}
	})
	s.window.OnWindowEvent(events.Linux.WindowDidResize, func(*application.WindowEvent) { s.userResized() })

	s.tray = newTray(app, s)

	if err := autostart.Enable(); err != nil {
		log.Printf("autostart: %v", err)
	}

	// Started at login: come back the way the last session left the window.
	if !autostarted || !win.HasState || win.Visible {
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			go s.show()
		})
	}
}

func (s *AppService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go s.poller.Run(ctx)
	return nil
}

func (s *AppService) updateSettings(fn func(*config.Settings)) {
	before := s.store.Settings()
	out, err := s.store.UpdateSettings(fn)
	if err != nil {
		log.Printf("settings: %v", err)
	}
	s.afterSettings(before, out)
	s.app.Event.Emit(eventSettings, out)
}

func (s *AppService) afterSettings(before, out config.Settings) {
	if s.tray != nil {
		s.tray.syncChecks(out)
	}
	if before.AlwaysOnTop != out.AlwaysOnTop || before.AllDesktops != out.AllDesktops {
		go s.place(false)
	}
	if before.RefreshMinutes != out.RefreshMinutes {
		s.poller.Reschedule()
	}
	if before.Compact != out.Compact {
		// Use the size the user gave this mode; otherwise the frontend fits
		// the height to the new content.
		if size, ok := s.store.Window().Sizes[out.Mode()]; ok {
			s.setSize(size)
		} else {
			_, h := s.window.Size()
			s.setSize(config.Size{W: defaultWidth[out.Mode()], H: h})
		}
	}
}

// ---- Window state ----
//
// The methods below may wait up to a few seconds for KWin, so they run off
// the GTK main loop.

func (s *AppService) toggle() {
	s.mu.Lock()
	visible := s.visible
	s.mu.Unlock()
	if !visible {
		s.show()
		return
	}
	// On another desktop: bring it here instead of hiding it.
	if st, err := wm.Run(wm.Options{}); err == nil && st.Found && !st.OnCurrentDesktop() {
		s.place(false)
		return
	}
	s.hide()
}

func (s *AppService) show() {
	if size, ok := s.store.Window().Sizes[s.store.Settings().Mode()]; ok {
		s.setSize(size)
	}
	s.window.Show()
	s.mu.Lock()
	s.visible = true
	s.mu.Unlock()
	_ = s.store.UpdateWindow(func(w *config.WindowState) { w.Visible = true })
	s.place(true)
}

// place applies keep-above and the desktop setting, and with move puts the
// window where the user left it. In single-desktop mode the first show after
// start returns the window to the desktop it was pinned to; later it pins
// the window to the desktop the user is on.
func (s *AppService) place(move bool) {
	settings := s.store.Settings()
	win := s.store.Window()
	s.mu.Lock()
	restore := s.restoreDesktop && move
	if move {
		s.restoreDesktop = false
	}
	s.mu.Unlock()

	o := wm.Options{Apply: true, Above: settings.AlwaysOnTop, AllDesktops: settings.AllDesktops}
	if restore {
		o.DesktopID = win.DesktopID
	}
	if move && win.X != nil && win.Y != nil {
		o.Move = true
		o.Position = wm.Rect{X: *win.X, Y: *win.Y}
	}
	st, err := wm.RunUntilFound(o, 3*time.Second)
	if err != nil {
		log.Printf("window manager: %v", err)
		return
	}
	if !settings.AllDesktops && st.Found && len(st.Desktops) == 1 {
		_ = s.store.UpdateWindow(func(w *config.WindowState) { w.DesktopID = st.Desktops[0] })
	}
}

func (s *AppService) hide() {
	s.savePosition()
	s.window.Hide()
	s.mu.Lock()
	s.visible = false
	s.mu.Unlock()
	_ = s.store.UpdateWindow(func(w *config.WindowState) { w.Visible = false })
}

func (s *AppService) savePosition() {
	s.mu.Lock()
	visible := s.visible
	s.mu.Unlock()
	if !visible {
		return
	}
	st, err := wm.Run(wm.Options{})
	if err != nil || !st.Found {
		return
	}
	x, y := st.Frame.X, st.Frame.Y
	_ = s.store.UpdateWindow(func(w *config.WindowState) { w.X, w.Y = &x, &y })
}

func (s *AppService) setSize(size config.Size) {
	s.mu.Lock()
	s.ownSize = size
	s.ownSizeAt = time.Now()
	s.mu.Unlock()
	s.window.SetSize(size.W, size.H)
}

// resetSize forgets the size the user gave the current mode and fits the
// window to its content again.
func (s *AppService) resetSize() {
	mode := s.store.Settings().Mode()
	s.mu.Lock()
	delete(s.userSized, mode)
	s.mu.Unlock()
	_ = s.store.UpdateWindow(func(w *config.WindowState) { delete(w.Sizes, mode) })
	_, h := s.window.Size()
	s.setSize(config.Size{W: defaultWidth[mode], H: h})
	s.app.Event.Emit(eventFit)
}

// userResized reports whether the window size differs from the size this app
// set last, which means the user resized it. It then saves the size for the
// current mode, once the drag has settled.
func (s *AppService) userResized() bool {
	w, h := s.window.Size()
	s.mu.Lock()
	defer s.mu.Unlock()
	own := s.ownSize
	if w <= 0 || h <= 0 || time.Since(s.ownSizeAt) < resizeGrace || (abs(w-own.W) <= 2 && abs(h-own.H) <= 2) {
		return false
	}
	s.ownSize = config.Size{W: w, H: h}
	mode := s.store.Settings().Mode()
	s.userSized[mode] = true
	if s.sizeSave != nil {
		s.sizeSave.Stop()
	}
	s.sizeSave = time.AfterFunc(sizeSaveDelay, func() {
		_ = s.store.UpdateWindow(func(win *config.WindowState) { win.Sizes[mode] = config.Size{W: w, H: h} })
	})
	return true
}

func (s *AppService) quit() {
	s.mu.Lock()
	s.quitting = true
	s.mu.Unlock()
	s.savePosition()
	if err := autostart.Disable(); err != nil {
		log.Printf("autostart: %v", err)
	}
	s.app.Quit()
}

// onShutdown runs on every exit, including the session ending. It keeps the
// autostart entry, so the app comes back at the next login.
func (s *AppService) onShutdown() { s.savePosition() }

// ---- Updates ----

func (s *AppService) onSnapshot(snap usage.Snapshot) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit(eventUsage, snap)
	if s.tray != nil {
		s.tray.update(snap)
	}
	if !snap.Refreshing {
		// A Wayland client is not told when it is moved, so the position is
		// read back from KWin on every refresh.
		go s.savePosition()
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
