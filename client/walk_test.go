package client_test

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/examples/memfs"
	"github.com/sandgorgon/9p/server"
)

// guardedFS refuses every walk to a name "secret" with EACCES, as a
// server enforcing permissions does, and counts the Files it closes.
type guardedFS struct {
	server.FileSystem
	closed atomic.Int64
}

func (g *guardedFS) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	return g.wrap(g.FileSystem.Attach(ctx, uname, aname))
}

func (g *guardedFS) wrap(f server.File, err error) (server.File, error) {
	if err != nil {
		return nil, err
	}
	return &guardedFile{File: f, g: g}, nil
}

type guardedFile struct {
	server.File
	g *guardedFS
}

func (f *guardedFile) Walk(ctx context.Context, name string) (server.File, error) {
	if name == "secret" {
		return nil, &os.PathError{Op: "walk", Path: name, Err: syscall.EACCES}
	}
	return f.g.wrap(f.File.Walk(ctx, name))
}

func (f *guardedFile) Clone(ctx context.Context) (server.File, error) {
	if c, ok := f.File.(server.Cloner); ok {
		return f.g.wrap(c.Clone(ctx))
	}
	return f.g.wrap(f.File, nil)
}

func (f *guardedFile) Close() error {
	f.g.closed.Add(1)
	return f.File.Close()
}

// deep is a path of 20 directories: walking it, and anything under it,
// takes two Twalks of at most p9.MaxWElem names.
var deep = strings.Split("a/b/c/d/e/f/g/h/i/j/k/l/m/n/o/p/q/r/s/t", "/")

// guarded is a client of a guardedFS.
type guarded struct {
	g    *guardedFS
	c    *client.Client
	done chan struct{} // closed when the server has ended the connection
}

// heldAtHangup closes the connection and reports how many fids the
// server still held, which it closes as the connection ends.
func (gd *guarded) heldAtHangup(t *testing.T) int64 {
	t.Helper()
	before := gd.g.closed.Load()
	gd.c.Close()
	<-gd.done
	return gd.g.closed.Load() - before
}

// guardedClient serves a guardedFS holding /d and the deep directories
// over a pipe, and returns a client of it attached at the root.
func guardedClient(t *testing.T, opts ...client.Option) (*guarded, *client.Fid) {
	t.Helper()
	g := &guardedFS{FileSystem: memfs.New()}
	cc, sc := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer sc.Close()
		(&server.Server{FS: g}).ServeConn(sc)
	}()
	c, err := client.NewClient(cc, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	root, err := c.Attach("glenda", "")
	if err != nil {
		t.Fatal(err)
	}
	dirs := append([]string{"/d"}, "")
	for _, name := range deep {
		dirs[len(dirs)-1] += "/" + name
		dirs = append(dirs, dirs[len(dirs)-1])
	}
	for _, dir := range dirs[:len(dirs)-1] {
		f, err := c.Create(dir, p9.DMDIR|0o755, p9.OREAD)
		if err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		f.Close()
	}
	return &guarded{g: g, c: c, done: done}, root
}

// TestShortWalkGivesTheReason: on 9P2000.u, a walk that stops part-way
// reports why the name it stopped at failed, as a walk whose first name
// fails does: EACCES is EACCES, not "not found". Any fids used to find
// out are clunked.
func TestShortWalkGivesTheReason(t *testing.T) {
	gd, root := guardedClient(t, client.WithUnixExtensions())

	for _, names := range [][]string{
		{"secret"},              // first name: an Rerror anyway
		{"d", "secret"},         // a later name: a short Rwalk
		{"d", "secret", "more"}, // not the last name
		append(append([]string{}, deep...), "secret"),           // in the second Twalk
		append(append([]string{}, deep[:15]...), "secret", "x"), // first name of the second Twalk
	} {
		_, err := root.Walk(names...)
		if errors.Is(err, fs.ErrNotExist) || !errors.Is(err, syscall.EACCES) {
			t.Errorf("walk %v = %v; want EACCES, not not-found", names, err)
		}
	}
	// memfs's own "no such file" has no errno, so a short walk stays a
	// "not found" from the client.
	for _, names := range [][]string{{"d", "missing"}, {"d", "missing", "more"}, append(append([]string{}, deep...), "missing")} {
		if _, err := root.Walk(names...); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("walk %v = %v; want fs.ErrNotExist", names, err)
		}
	}
	if f, err := root.Walk(deep...); err != nil {
		t.Errorf("walk of a deep path that exists: %v", err)
	} else {
		f.Clunk()
	}
	if held := gd.heldAtHangup(t); held != 1 {
		t.Errorf("the server held %d fids at hangup, want 1 (the root)", held)
	}
}

// TestShortWalkPlain9P: on plain 9P2000 there is no errno to learn, so
// a short walk is reported as it always was, with no extra requests:
// a "not found" that matches fs.ErrNotExist.
func TestShortWalkPlain9P(t *testing.T) {
	_, root := guardedClient(t)
	_, err := root.Walk("d", "missing")
	if err == nil || err.Error() != `client: walk: "missing" not found` || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("short walk error = %v, want the walk error, matching fs.ErrNotExist", err)
	}
	if _, err := root.Walk("d", "secret"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("short walk at a refused name on plain 9P2000 = %v, want fs.ErrNotExist as before", err)
	}
}
