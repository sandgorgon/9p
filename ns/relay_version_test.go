package ns

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/examples/dirfs"
	"github.com/sandgorgon/9p/server"
)

// serveOver serves fs on a pipe and returns a client that negotiated
// 9P2000.u or plain 9P2000.
func serveOver(t *testing.T, fs server.FileSystem, unix bool) *client.Client {
	t.Helper()
	cc, sc := net.Pipe()
	go func() {
		defer sc.Close()
		(&server.Server{FS: fs}).ServeConn(sc)
	}()
	var opts []client.Option
	if unix {
		opts = append(opts, client.WithUnixExtensions())
	}
	c, err := client.NewClient(cc, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// TestRelayedDirectoryListingsMatchTheReader: a directory listing read
// through a remote fid (FromFid) is encoded for whoever reads it, not
// passed through in the remote connection's version. Every pairing of
// 9P2000 and 9P2000.u, upstream and downstream, must list the same
// names.
func TestRelayedDirectoryListingsMatchTheReader(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644)
	}
	backend, err := dirfs.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a", "b", "c"}

	for _, up := range []bool{false, true} {
		upstream := serveOver(t, backend, up)
		root, err := upstream.Attach("u", "")
		if err != nil {
			t.Fatal(err)
		}
		n := New()
		if err := n.BindFS(FromFid(root), "", "/r", Replace); err != nil {
			t.Fatal(err)
		}

		// In process, with no 9P2000.u in the context.
		r := mustWalk(t, context.Background(), attach(t, n), "r")
		entries, err := ReadDirEntries(context.Background(), r)
		if got := names(entries); err != nil || !slices.Equal(got, want) {
			t.Errorf("upstream .u=%v, in process: %v, %v; want %v", up, got, err, want)
		}

		// Served again, to readers of either version.
		for _, down := range []bool{false, true} {
			c := serveOver(t, n, down)
			if _, err := c.Attach("u", ""); err != nil {
				t.Fatal(err)
			}
			f, err := c.Open("/r", p9.OREAD)
			if err != nil {
				t.Fatal(err)
			}
			entries, err := f.ReadDir()
			f.Close()
			if got := names(entries); err != nil || !slices.Equal(got, want) {
				t.Errorf("upstream .u=%v, downstream .u=%v: %v, %v; want %v", up, down, got, err, want)
			}
		}
	}
}

func names(entries []p9.Stat) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Name)
	}
	slices.Sort(out)
	return out
}
