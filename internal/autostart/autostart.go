// Package autostart keeps an XDG autostart entry while the app runs, so that
// a session that ends with the app open starts it again at the next login.
// Quitting the app from its menu removes the entry.
package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

const fileName = "usage-stats.desktop"

func path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "autostart", fileName), nil
}

// Enable writes the autostart entry for the running binary.
func Enable() error {
	p, err := path()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Usage Stats
Comment=Usage limits and resets for Claude Code and OpenCode
Exec=%q --autostart
Icon=usage-stats
Terminal=false
X-GNOME-Autostart-enabled=true
`, exe)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(entry), 0o644)
}

// Disable removes the autostart entry.
func Disable() error {
	p, err := path()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
