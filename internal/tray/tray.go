// Package tray puts an icon with a tooltip and a menu in the system tray. It
// offers them on the session bus as a StatusNotifierItem and a
// com.canonical.dbusmenu, which is what the Plasma panel reads.
package tray

import (
	"errors"
	"image"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	itemPath      = dbus.ObjectPath("/StatusNotifierItem")
	itemInterface = "org.kde.StatusNotifierItem"

	watcher     = "org.kde.StatusNotifierWatcher"
	watcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
)

// Options describe the tray icon. Its functions run on other goroutines.
type Options struct {
	ID, Title string
	Tooltip   string
	Icon      *image.NRGBA
	Menu      []Entry
	// Activate is a click on the icon.
	Activate func()
}

// pixmap is an icon in the form the panel wants it: ARGB, big endian.
type pixmap struct {
	Width, Height int32
	Pixels        []byte
}

type tooltip struct {
	IconName    string
	Icon        []pixmap
	Title, Text string
}

// Tray is an icon in the system tray. It is safe for concurrent use.
type Tray struct {
	conn  *dbus.Conn
	title string
	props *prop.Properties
	menu  *menu
}

// item answers the panel's calls.
type item struct{ activate func() }

func (i item) Activate(x, y int32) *dbus.Error           { i.activate(); return nil }
func (item) SecondaryActivate(x, y int32) *dbus.Error    { return nil }
func (item) ContextMenu(x, y int32) *dbus.Error          { return nil }
func (item) Scroll(delta int32, axis string) *dbus.Error { return nil }

// New shows the icon. A panel that starts, or restarts, later gets it too.
func New(conn *dbus.Conn, o Options) (*Tray, error) {
	t := &Tray{conn: conn, title: o.Title}
	var err error
	if t.menu, err = exportMenu(conn, o.Menu); err != nil {
		return nil, err
	}
	read := func(v any) *prop.Prop { return &prop.Prop{Value: v, Emit: prop.EmitFalse} }
	t.props, err = prop.Export(conn, itemPath, prop.Map{itemInterface: {
		"Category":   read("ApplicationStatus"),
		"Id":         read(o.ID),
		"Title":      read(o.Title),
		"Status":     read("Active"),
		"IconName":   read(""),
		"IconPixmap": read(pixmaps(o.Icon)),
		"ToolTip":    read(tooltip{Title: o.Title, Text: o.Tooltip}),
		"ItemIsMenu": read(false),
		"Menu":       read(menuPath),
	}})
	if err != nil {
		return nil, err
	}
	i := item{o.Activate}
	if err := conn.Export(i, itemPath, itemInterface); err != nil {
		return nil, err
	}
	if err := describe(conn, itemPath, introspect.Interface{
		Name:       itemInterface,
		Methods:    introspect.Methods(i),
		Properties: t.props.Introspection(itemInterface),
		Signals:    []introspect.Signal{{Name: "NewIcon"}, {Name: "NewToolTip"}, {Name: "NewTitle"}},
	}); err != nil {
		return nil, err
	}
	return t, t.register()
}

// register adds the icon to the panel, now and whenever a panel starts.
func (t *Tray) register() error {
	call := func() {
		t.conn.Object(watcher, watcherPath).Go(watcher+".RegisterStatusNotifierItem", 0, nil, t.conn.Names()[0])
	}
	started := make(chan *dbus.Signal, 4)
	t.conn.Signal(started)
	if err := t.conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, watcher),
	); err != nil {
		return err
	}
	go func() {
		for s := range started {
			if len(s.Body) == 3 && s.Body[0] == watcher && s.Body[2] != "" {
				call()
			}
		}
	}()
	call()
	return nil
}

// SetIcon changes the icon.
func (t *Tray) SetIcon(img *image.NRGBA) {
	t.props.SetMust(itemInterface, "IconPixmap", pixmaps(img))
	t.signal("NewIcon")
}

// SetTooltip changes the text under the title in the tooltip.
func (t *Tray) SetTooltip(text string) {
	t.props.SetMust(itemInterface, "ToolTip", tooltip{Title: t.title, Text: text})
	t.signal("NewToolTip")
	// Plasma reads the tooltip again on this one only.
	t.signal("NewTitle")
}

// SetChecked shows or hides the check mark of a menu entry.
func (t *Tray) SetChecked(label string, on bool) { t.menu.setChecked(label, on) }

func (t *Tray) signal(name string) { _ = t.conn.Emit(itemPath, itemInterface+"."+name) }

func pixmaps(img *image.NRGBA) []pixmap {
	p := make([]byte, 0, len(img.Pix))
	for i := 0; i+3 < len(img.Pix); i += 4 {
		p = append(p, img.Pix[i+3], img.Pix[i], img.Pix[i+1], img.Pix[i+2])
	}
	return []pixmap{{int32(img.Rect.Dx()), int32(img.Rect.Dy()), p}}
}

// describe answers introspection, for tools such as gdbus and qdbus.
func describe(conn *dbus.Conn, path dbus.ObjectPath, i introspect.Interface) error {
	node := &introspect.Node{Interfaces: []introspect.Interface{introspect.IntrospectData, prop.IntrospectData, i}}
	return conn.Export(introspect.NewIntrospectable(node), path, "org.freedesktop.DBus.Introspectable")
}

// ---- Menu ----

const (
	menuPath      = dbus.ObjectPath("/MenuBar")
	menuInterface = "com.canonical.dbusmenu"
)

// Entry is a line in the menu, or a separator when it has no label.
type Entry struct {
	Label     string
	Checkable bool
	Checked   bool
	Click     func()
}

var errNoEntry = errors.New("no such menu entry")

// menu answers the panel's calls. An entry's id is its index plus one; 0 is
// the menu itself.
type menu struct {
	conn *dbus.Conn

	mu      sync.Mutex
	entries []Entry
}

type (
	properties map[string]dbus.Variant
	// node is a menu entry with the entries under it, each again a node.
	node struct {
		ID         int32
		Properties properties
		Children   []dbus.Variant
	}
	entryProperties struct {
		ID         int32
		Properties properties
	}
	removedProperties struct {
		ID    int32
		Names []string
	}
	event struct {
		ID        int32
		Name      string
		Data      dbus.Variant
		Timestamp uint32
	}
)

func exportMenu(conn *dbus.Conn, entries []Entry) (*menu, error) {
	m := &menu{conn: conn, entries: entries}
	methods := map[string]any{
		"GetLayout": m.getLayout, "GetGroupProperties": m.getGroupProperties, "GetProperty": m.getProperty,
		"Event": m.event, "EventGroup": m.eventGroup, "AboutToShow": m.aboutToShow, "AboutToShowGroup": m.aboutToShowGroup,
	}
	if err := conn.ExportMethodTable(methods, menuPath, menuInterface); err != nil {
		return nil, err
	}
	props, err := prop.Export(conn, menuPath, prop.Map{menuInterface: {
		"Version":       {Value: uint32(3), Emit: prop.EmitFalse},
		"TextDirection": {Value: "ltr", Emit: prop.EmitFalse},
		"Status":        {Value: "normal", Emit: prop.EmitFalse},
		"IconThemePath": {Value: []string{}, Emit: prop.EmitFalse},
	}})
	if err != nil {
		return nil, err
	}
	return m, describe(conn, menuPath, introspect.Interface{
		Name: menuInterface, Properties: props.Introspection(menuInterface),
		Signals: []introspect.Signal{{Name: "ItemsPropertiesUpdated"}},
	})
}

// properties of an entry. The caller holds mu.
func (m *menu) properties(id int32) properties {
	if id == 0 {
		return properties{"children-display": dbus.MakeVariant("submenu")}
	}
	e := m.entries[id-1]
	if e.Label == "" {
		return properties{"type": dbus.MakeVariant("separator")}
	}
	p := properties{"label": dbus.MakeVariant(e.Label)}
	if e.Checkable {
		state := int32(0)
		if e.Checked {
			state = 1
		}
		p["toggle-type"], p["toggle-state"] = dbus.MakeVariant("checkmark"), dbus.MakeVariant(state)
	}
	return p
}

func (m *menu) has(id int32) bool { return id >= 0 && int(id) <= len(m.entries) }

func (m *menu) getLayout(parent, _ int32, _ []string) (revision uint32, layout node, _ *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.has(parent) {
		return 0, node{}, dbus.MakeFailedError(errNoEntry)
	}
	n := node{parent, m.properties(parent), []dbus.Variant{}}
	if parent == 0 {
		for i := range m.entries {
			id := int32(i + 1)
			n.Children = append(n.Children, dbus.MakeVariant(node{id, m.properties(id), []dbus.Variant{}}))
		}
	}
	return 1, n, nil
}

func (m *menu) getGroupProperties(ids []int32, _ []string) ([]entryProperties, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(ids) == 0 {
		for i := range m.entries {
			ids = append(ids, int32(i+1))
		}
	}
	out := []entryProperties{}
	for _, id := range ids {
		if m.has(id) {
			out = append(out, entryProperties{id, m.properties(id)})
		}
	}
	return out, nil
}

func (m *menu) getProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.has(id) {
		if v, ok := m.properties(id)[name]; ok {
			return v, nil
		}
	}
	return dbus.Variant{}, dbus.MakeFailedError(errNoEntry)
}

func (m *menu) event(id int32, name string, _ dbus.Variant, _ uint32) *dbus.Error {
	m.mu.Lock()
	var click func()
	if name == "clicked" && id > 0 && m.has(id) {
		click = m.entries[id-1].Click
	}
	m.mu.Unlock()
	if click != nil {
		click()
	}
	return nil
}

func (m *menu) eventGroup(events []event) ([]int32, *dbus.Error) {
	for _, e := range events {
		_ = m.event(e.ID, e.Name, e.Data, e.Timestamp)
	}
	return []int32{}, nil
}

func (m *menu) aboutToShow(int32) (needUpdate bool, _ *dbus.Error) { return false, nil }

func (m *menu) aboutToShowGroup([]int32) (updates, failed []int32, _ *dbus.Error) {
	return []int32{}, []int32{}, nil
}

func (m *menu) setChecked(label string, on bool) {
	m.mu.Lock()
	var changed []entryProperties
	for i, e := range m.entries {
		if e.Label == label && e.Checked != on {
			m.entries[i].Checked = on
			changed = append(changed, entryProperties{int32(i + 1), m.properties(int32(i + 1))})
		}
	}
	m.mu.Unlock()
	if len(changed) > 0 {
		_ = m.conn.Emit(menuPath, menuInterface+".ItemsPropertiesUpdated", changed, []removedProperties{})
	}
}
