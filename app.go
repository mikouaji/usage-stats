package main

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"usage-stats/internal/autostart"
	"usage-stats/internal/config"
	"usage-stats/internal/instance"
	"usage-stats/internal/ui"
	"usage-stats/internal/usage"
	"usage-stats/internal/wayland"
	"usage-stats/internal/wm"
)

const (
	appName   = "Usage Stats"
	appID     = "local.usagestats.UsageStats"
	minWidth  = 220
	minHeight = 56
	maxFit    = 900 // tallest height the window grows to on its own

	// sizeSaveDelay waits for a drag-resize to end before writing the size.
	sizeSaveDelay = 500 * time.Millisecond
	// clockTick is how often the times left are worked out again.
	clockTick = 15 * time.Second
)

// Width used until the user resizes the window in that mode.
var defaultWidth = map[string]int{"normal": 360, "compact": 300}

// app connects the window, the tray and the poller. Two goroutines do its
// work: the main one owns the window and never waits, and the desk one does
// what waits for KWin, one job after the other.
type app struct {
	store  *config.Store
	poller *usage.Poller
	ctx    context.Context
	quit   context.CancelFunc

	// Main goroutine.
	main     *queue
	win      *wayland.Window
	view     *ui.View
	tray     *trayIcon
	resized  map[string]config.Size // sizes the user gave, not yet saved
	sizeSave *time.Timer

	// Desk goroutine.
	desk *queue
	// restoreDesktop is set until the first show: the window goes back to
	// the desktop it was pinned to, instead of the one the user is on.
	restoreDesktop bool
}

// runApp runs the app until the user quits it or the session ends.
func runApp(store *config.Store, autostarted bool) error {
	a := &app{store: store, main: newQueue(), desk: newQueue(), resized: map[string]config.Size{}, restoreDesktop: true}
	a.ctx, a.quit = signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer a.quit()

	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("no tray: %v", err)
	} else {
		defer bus.Close()
		// Launching the app again (for example from the launcher) shows the
		// window.
		first, err := instance.Claim(bus, a.showSoon)
		if err != nil {
			log.Printf("single instance: %v", err)
		} else if !first {
			return nil
		}
	}

	providers, cache := newProviders()
	a.poller = usage.NewPoller(
		providers,
		func() time.Duration { return store.Settings().RefreshInterval() },
		cache,
		func(snap usage.Snapshot) { a.main.add(func() { a.onSnapshot(snap) }) },
	)
	if err := a.openWindow(); err != nil {
		return err
	}
	if bus != nil {
		if t, err := newTrayIcon(bus, a); err != nil {
			log.Printf("no tray: %v", err)
		} else {
			a.tray = t
		}
	}
	a.onSnapshot(a.poller.Snapshot())
	if err := autostart.Enable(); err != nil {
		log.Printf("autostart: %v", err)
	}
	go a.poller.Run(a.ctx)
	go a.runDesk()

	// Started at login: come back the way the last session left the window.
	if win := store.Window(); !autostarted || !win.HasState || win.Visible {
		a.showSoon()
	}
	err = a.loop()
	a.savePosition(a.win.Visible())
	a.saveSizes()
	return err
}

func (a *app) openWindow() error {
	var err error
	a.view, err = ui.New(ui.Actions{
		Refresh:      a.poller.Refresh,
		SetCompact:   a.setCompact,
		SaveSettings: a.saveSettings,
		Open:         openURL,
		Hide:         func() { a.desk.add(a.hide) },
		Quit:         a.quitSoon,
	})
	if err != nil {
		return err
	}
	a.win, err = wayland.Open(wayland.Options{AppID: appID, Title: appName, MinWidth: minWidth, MinHeight: minHeight}, a.view.Draw)
	if err != nil {
		return err
	}
	a.view.Attach(a.win)
	a.view.SetSettings(a.store.Settings())
	return nil
}

// loop is the main goroutine's work.
func (a *app) loop() error {
	a.sizeSave = time.NewTimer(time.Hour)
	a.sizeSave.Stop()
	tick := time.NewTicker(clockTick)
	defer tick.Stop()
	for {
		// Whatever happens may change the height of the content, except
		// for the pointer moving and the messages that aren't events.
		changed := true
		select {
		case <-a.ctx.Done():
			return nil
		case m, ok := <-a.win.Messages():
			if !ok {
				return a.win.Err()
			}
			changed = false
			for _, e := range a.win.Handle(m) {
				a.onEvent(e)
				if _, moved := e.(wayland.Motion); !moved {
					changed = true
				}
			}
		case <-a.main.ready:
			a.main.run()
		case <-a.view.TipDue():
			a.view.ShowTip()
		case <-a.view.NoticeOver():
			a.view.EndNotice()
		case <-a.sizeSave.C:
			a.saveSizes()
		case <-tick.C:
			a.win.Redraw()
		}
		if changed {
			a.fit()
		}
		if a.view.Animating() {
			a.win.Redraw()
		}
	}
}

func (a *app) onEvent(e wayland.Event) {
	switch e := e.(type) {
	case wayland.Resize:
		a.resized[a.store.Settings().Mode()] = config.Size{W: e.Width, H: e.Height}
		a.sizeSave.Reset(sizeSaveDelay)
	case wayland.Close:
		// Closing (Alt+F4) hides the window instead of quitting.
		a.desk.add(a.hide)
	default:
		a.view.Handle(e)
	}
}

// onSnapshot shows new numbers.
func (a *app) onSnapshot(snap usage.Snapshot) {
	a.view.SetSnapshot(snap)
	if a.tray != nil {
		a.tray.update(snap)
	}
	if !snap.Refreshing {
		// A Wayland client is not told when it is moved, so the position is
		// read back from KWin on every refresh.
		a.desk.add(func() { a.savePosition(a.visible()) })
	}
}

// openURL opens a link in the default browser.
func openURL(url string) {
	cmd := exec.Command("xdg-open", url)
	if err := cmd.Start(); err != nil {
		log.Printf("open url: %v", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// ---- Settings (main goroutine) ----

// saveSettings stores the settings and applies them.
func (a *app) saveSettings(in config.Settings) error {
	before := a.store.Settings()
	out, err := a.store.UpdateSettings(func(cur *config.Settings) { *cur = in })
	if err != nil {
		return fmt.Errorf("saving settings failed: %w", err)
	}
	a.applySettings(before, out)
	return nil
}

func (a *app) updateSettings(fn func(*config.Settings)) {
	before := a.store.Settings()
	out, err := a.store.UpdateSettings(fn)
	if err != nil {
		log.Printf("settings: %v", err)
	}
	a.applySettings(before, out)
}

// setCompact switches between the full view and the two 5-hour bars.
func (a *app) setCompact(on bool) {
	a.updateSettings(func(c *config.Settings) { c.Compact = on })
}

func (a *app) applySettings(before, after config.Settings) {
	a.view.SetSettings(after)
	if a.tray != nil {
		a.tray.syncChecks(after)
	}
	if before.AlwaysOnTop != after.AlwaysOnTop || before.AllDesktops != after.AllDesktops {
		a.desk.add(func() { a.place(false) })
	}
	if before.RefreshMinutes != after.RefreshMinutes {
		a.poller.Reschedule()
	}
}

// ---- Size (main goroutine) ----

// fit gives the window the size the user picked for the current mode, or
// else one that shows all of the content.
func (a *app) fit() {
	mode := a.store.Settings().Mode()
	size, ok := a.resized[mode]
	if !ok {
		size, ok = a.store.Window().Sizes[mode]
	}
	if !ok {
		size.W = defaultWidth[mode]
		size.H = min(max(a.view.Height(size.W), minHeight), maxFit)
	}
	a.win.SetSize(size.W, size.H)
}

// resetSize forgets the size the user gave the current mode.
func (a *app) resetSize() {
	mode := a.store.Settings().Mode()
	delete(a.resized, mode)
	_ = a.store.UpdateWindow(func(w *config.WindowState) { delete(w.Sizes, mode) })
}

func (a *app) saveSizes() {
	if len(a.resized) == 0 {
		return
	}
	_ = a.store.UpdateWindow(func(w *config.WindowState) {
		for mode, size := range a.resized {
			w.Sizes[mode] = size
		}
	})
	clear(a.resized)
}

// ---- Showing and hiding (desk goroutine) ----

func (a *app) runDesk() {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.desk.ready:
			a.desk.run()
		}
	}
}

// onMain runs fn on the main goroutine and waits for it. After the main loop
// has ended it does nothing.
func (a *app) onMain(fn func()) {
	done := make(chan struct{})
	a.main.add(func() { fn(); close(done) })
	select {
	case <-done:
	case <-a.ctx.Done():
	}
}

func (a *app) visible() (yes bool) {
	a.onMain(func() { yes = a.win.Visible() })
	return yes
}

func (a *app) showSoon()   { a.desk.add(a.show) }
func (a *app) toggleSoon() { a.desk.add(a.toggle) }

func (a *app) toggle() {
	if !a.visible() {
		a.show()
		return
	}
	// On another desktop: bring it here instead of hiding it.
	if st, err := wm.Run(wm.Options{}); err == nil && st.Found && !st.OnCurrentDesktop() {
		a.place(false)
		return
	}
	a.hide()
}

func (a *app) show() {
	a.onMain(func() {
		a.fit()
		a.win.Show()
	})
	_ = a.store.UpdateWindow(func(w *config.WindowState) { w.Visible = true })
	a.place(true)
}

func (a *app) hide() {
	a.savePosition(a.visible())
	a.onMain(a.win.Hide)
	_ = a.store.UpdateWindow(func(w *config.WindowState) { w.Visible = false })
}

// place applies keep-above and the desktop setting, and with move puts the
// window where the user left it. In single-desktop mode the first show after
// start returns the window to the desktop it was pinned to; later it pins
// the window to the desktop the user is on.
func (a *app) place(move bool) {
	settings, win := a.store.Settings(), a.store.Window()
	o := wm.Options{Apply: true, Above: settings.AlwaysOnTop, AllDesktops: settings.AllDesktops}
	if move && a.restoreDesktop {
		o.DesktopID = win.DesktopID
		a.restoreDesktop = false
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
		_ = a.store.UpdateWindow(func(w *config.WindowState) { w.DesktopID = st.Desktops[0] })
	}
}

func (a *app) savePosition(visible bool) {
	if !visible {
		return
	}
	st, err := wm.Run(wm.Options{})
	if err != nil || !st.Found {
		return
	}
	x, y := st.Frame.X, st.Frame.Y
	_ = a.store.UpdateWindow(func(w *config.WindowState) { w.X, w.Y = &x, &y })
}

// quitSoon closes the app and removes the login autostart entry. Any other
// end, such as the session's, keeps the entry, so that the app comes back at
// the next login.
func (a *app) quitSoon() {
	if err := autostart.Disable(); err != nil {
		log.Printf("autostart: %v", err)
	}
	a.quit()
}
