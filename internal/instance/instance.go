// Package instance keeps the app to one running copy per session, with a
// name on the session bus.
package instance

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

const (
	name = "local.usagestats.app"
	path = dbus.ObjectPath("/")
)

// Claim makes this process the running copy. When there is one already, it
// returns false after asking that one to show its window. show is what a
// later launch asks of this process; it runs on another goroutine.
func Claim(conn *dbus.Conn, show func()) (first bool, err error) {
	methods := map[string]any{"Show": func() *dbus.Error { show(); return nil }}
	if err := conn.ExportMethodTable(methods, path, name); err != nil {
		return false, err
	}
	reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil {
		return false, err
	}
	if reply == dbus.RequestNameReplyPrimaryOwner {
		return true, nil
	}
	if err := conn.Object(name, path).Call(name+".Show", 0).Err; err != nil {
		return false, fmt.Errorf("the running app doesn't answer: %w", err)
	}
	return false, nil
}
