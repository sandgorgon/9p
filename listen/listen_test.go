package listen_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/examples/memfs"
	"github.com/sandgorgon/9p/listen"
	"github.com/sandgorgon/9p/server"
)

// sockPath returns a socket path in a fresh directory short enough to
// stay under MaxUnixPathLen (t.TempDir can be too long).
func sockPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "listen")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "s")
}

// uidFS is memfs that records the PeerUID seen by Attach.
type uidFS struct {
	*memfs.FS
	uid chan uint32
}

func (fs *uidFS) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	uid, ok := listen.PeerUID(ctx)
	if !ok {
		uid = ^uint32(0)
	}
	fs.uid <- uid
	return fs.FS.Attach(ctx, uname, aname)
}

func TestUnixServesAndReportsPeerUID(t *testing.T) {
	path := sockPath(t)
	l, err := listen.Unix(path)
	if err != nil {
		t.Fatalf("Unix: %v", err)
	}
	defer l.Close()

	fs := &uidFS{FS: memfs.New(), uid: make(chan uint32, 1)}
	srv := &server.Server{FS: fs, ConnContext: listen.ConnContext}
	go srv.Serve(l)

	c, err := client.Dial("unix", path)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	root, err := c.Attach("glenda", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if _, err := root.Stat(); err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got, want := <-fs.uid, uint32(os.Getuid()); got != want {
		t.Errorf("PeerUID = %d, want %d", got, want)
	}
}

func TestUnixSocketMode(t *testing.T) {
	path := sockPath(t)
	l, err := listen.Unix(path)
	if err != nil {
		t.Fatalf("Unix: %v", err)
	}
	defer l.Close()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Type() != os.ModeSocket {
		t.Fatalf("%s is %v, want a socket", path, fi.Mode().Type())
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("socket mode %#o, want 0600", perm)
	}
}

func TestUnixCloseRemovesSocket(t *testing.T) {
	path := sockPath(t)
	l, err := listen.Unix(path)
	if err != nil {
		t.Fatalf("Unix: %v", err)
	}
	l.Close()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("socket still present after Close (err %v)", err)
	}
}

func TestUnixReplacesStaleSocket(t *testing.T) {
	path := sockPath(t)
	// Leave a dead socket behind, as a crashed server would.
	ul, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ul.SetUnlinkOnClose(false)
	ul.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("setup: stale socket missing: %v", err)
	}

	l, err := listen.Unix(path)
	if err != nil {
		t.Fatalf("Unix over a stale socket: %v", err)
	}
	l.Close()
}

func TestUnixRefusesLiveListener(t *testing.T) {
	path := sockPath(t)
	l, err := listen.Unix(path)
	if err != nil {
		t.Fatalf("Unix: %v", err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	if l2, err := listen.Unix(path); err == nil {
		l2.Close()
		t.Fatal("second Unix on a live socket succeeded, want an error")
	}
}

func TestUnixKeepsNonSocketFile(t *testing.T) {
	path := sockPath(t)
	if err := os.WriteFile(path, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := listen.Unix(path); err == nil {
		l.Close()
		t.Fatal("Unix over a regular file succeeded, want an error")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "precious" {
		t.Errorf("regular file was disturbed: %q, %v", data, err)
	}
}

func TestUnixRejectsLongPath(t *testing.T) {
	path := "/tmp/" + strings.Repeat("x", listen.MaxUnixPathLen)
	if _, err := listen.Unix(path); err == nil {
		t.Fatal("Unix with an over-long path succeeded, want an error")
	}
}

func TestPeerUIDWithoutListener(t *testing.T) {
	if _, ok := listen.PeerUID(context.Background()); ok {
		t.Error("PeerUID on a bare context reported ok")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if _, ok := listen.PeerUID(listen.ConnContext(context.Background(), a)); ok {
		t.Error("PeerUID for a non-listen connection reported ok")
	}
}
