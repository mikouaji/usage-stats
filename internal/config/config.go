// Package config loads and saves the app settings and window state in
// ~/.config/usage-stats/config.json.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	MinRefreshMinutes     = 1
	MaxRefreshMinutes     = 60
	DefaultRefreshMinutes = 3
)

// Settings are the values the user changes in the settings view and the tray.
type Settings struct {
	RefreshMinutes int `json:"refreshMinutes"`
	// LegacyRefreshSeconds is read from older config files only.
	LegacyRefreshSeconds int  `json:"refreshSeconds,omitempty"`
	AlwaysOnTop          bool `json:"alwaysOnTop"`
	// AllDesktops shows the window on every virtual desktop. When false, the
	// window stays on one desktop (see WindowState.DesktopID).
	AllDesktops bool `json:"allDesktops"`
	// Compact shows only the two 5-hour limits.
	Compact bool `json:"compact"`
}

// RefreshInterval is how often the services are read.
func (s Settings) RefreshInterval() time.Duration {
	return time.Duration(s.RefreshMinutes) * time.Minute
}

// Mode names the window layout, for per-mode sizes.
func (s Settings) Mode() string {
	if s.Compact {
		return "compact"
	}
	return "normal"
}

type Size struct {
	W int `json:"w"`
	H int `json:"h"`
}

// WindowState is remembered between runs. It is not shown in the settings.
type WindowState struct {
	X       *int `json:"x,omitempty"`
	Y       *int `json:"y,omitempty"`
	Visible bool `json:"visible"`
	// Sizes the user picked by resizing, per mode ("normal", "compact").
	Sizes map[string]Size `json:"sizes,omitempty"`
	// DesktopID is the KWin virtual desktop the window is pinned to when
	// AllDesktops is false.
	DesktopID string `json:"desktopId,omitempty"`
	HasState  bool   `json:"hasState"`
}

type File struct {
	Settings Settings    `json:"settings"`
	Window   WindowState `json:"window"`
}

func Defaults() File {
	return File{
		Settings: Settings{RefreshMinutes: DefaultRefreshMinutes, AlwaysOnTop: true, AllDesktops: true},
		Window:   WindowState{Visible: true},
	}
}

// Store is a thread-safe view of the config file.
type Store struct {
	mu   sync.Mutex
	path string
	data File
}

func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "usage-stats", "config.json"), nil
}

// Load reads the config file. It always returns a usable store: a missing
// or broken file gives the defaults, and the error says what went wrong.
// Without a config directory the store works but saves nothing.
func Load() (*Store, error) {
	s := &Store{data: Defaults()}
	p, err := Path()
	if err != nil {
		return s, err
	}
	s.path = p
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		s.data = Defaults()
		return s, err
	}
	s.data.Settings = Normalize(s.data.Settings)
	return s, nil
}

// Normalize clamps values to what the app supports and converts the old
// refresh interval in seconds to minutes.
func Normalize(in Settings) Settings {
	if in.RefreshMinutes == 0 && in.LegacyRefreshSeconds > 0 {
		in.RefreshMinutes = (in.LegacyRefreshSeconds + 59) / 60
	}
	in.LegacyRefreshSeconds = 0
	if in.RefreshMinutes == 0 {
		in.RefreshMinutes = DefaultRefreshMinutes
	}
	in.RefreshMinutes = min(max(in.RefreshMinutes, MinRefreshMinutes), MaxRefreshMinutes)
	return in
}

func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Settings
}

// Window returns a copy of the window state.
func (s *Store) Window() WindowState {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.data.Window
	if w.Sizes != nil {
		sizes := make(map[string]Size, len(w.Sizes))
		for k, v := range w.Sizes {
			sizes[k] = v
		}
		w.Sizes = sizes
	}
	return w
}

func (s *Store) UpdateSettings(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	fn(&s.data.Settings)
	s.data.Settings = Normalize(s.data.Settings)
	out := s.data.Settings
	err := s.saveLocked()
	s.mu.Unlock()
	return out, err
}

func (s *Store) UpdateWindow(fn func(*WindowState)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Window.Sizes == nil {
		s.data.Window.Sizes = map[string]Size{}
	}
	fn(&s.data.Window)
	s.data.Window.HasState = true
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
