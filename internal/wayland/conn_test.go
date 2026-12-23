package wayland

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// pair is a connection to a fake compositor, and the compositor's end.
func pair(t *testing.T) (*conn, *net.UnixConn) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wl")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	t.Setenv("WAYLAND_DISPLAY", path)
	c, err := dial()
	if err != nil {
		t.Fatal(err)
	}
	server, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close(); c.sock.Close() })
	return c, server
}

func TestSendAndReceive(t *testing.T) {
	c, server := pair(t)
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	var gotInt int
	var gotText, gotEmpty string
	var gotFD bool
	id := c.newID(func(opcode uint16, a *args) {
		if opcode != 7 {
			t.Errorf("opcode %d, want 7", opcode)
		}
		gotInt, gotText, gotEmpty = a.int(), a.string(), a.string()
		var f int
		if f, gotFD = c.takeFD(); gotFD {
			_ = unix.Close(f)
		}
		if a.uint() != 0 {
			t.Error("reading past the end gives something")
		}
	})
	// The compositor sends back what it gets, in two parts.
	c.send(id, 7, int32(-5), "four", "", fd(file.Fd()))
	buf, oob := make([]byte, 256), make([]byte, 64)
	n, oobn, _, _, err := server.ReadMsgUnix(buf, oob)
	if err != nil {
		t.Fatal(err)
	}
	if n != 8+4+(4+8)+(4+4) {
		t.Errorf("the message has %d bytes", n)
	}
	if _, _, err := server.WriteMsgUnix(buf[:10], oob[:oobn], nil); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Write(buf[10:n]); err != nil {
		t.Fatal(err)
	}
	c.handle(<-c.messages)
	if gotInt != -5 || gotText != "four" || gotEmpty != "" || !gotFD {
		t.Errorf("got %d, %q, %q, a descriptor: %v", gotInt, gotText, gotEmpty, gotFD)
	}
}

func TestIDsAreUsedAgainOnceReleased(t *testing.T) {
	c, _ := pair(t)
	a := c.newID(nil)
	c.forget(a)
	if b := c.newID(nil); b == a {
		t.Error("an id is used again before the compositor released it")
	}
	c.displayEvent(1, &args{body: []byte{byte(a), 0, 0, 0}})
	if b := c.newID(nil); b != a {
		t.Errorf("got id %d, want the released %d", b, a)
	}
}

func TestClosedConnection(t *testing.T) {
	c, server := pair(t)
	server.Close()
	if err := c.roundtrip(); err == nil {
		t.Error("no error after the compositor went away")
	}
	_, _ = io.Copy(io.Discard, server)
}
