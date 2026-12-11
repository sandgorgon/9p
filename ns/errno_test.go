package ns

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"syscall"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/server"
)

// TestNamespaceErrorsCarryErrno: the namespace's own errors and the
// errors of what is bound in it keep an errno, so a 9P2000.u client
// of a served namespace can tell them apart without matching text.
func TestNamespaceErrorsCarryErrno(t *testing.T) {
	ctx := context.Background()
	n := subtreeNS(t)

	root := attach(t, n)
	if _, err := root.Walk(ctx, "nothing-here"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("walk to an unbound name: %v, want ENOENT", err)
	}
	ro := attach(t, n.Subtree("/work", true))
	if _, err := ro.Create(ctx, "new.txt", 0o644, p9.OWRITE); !errors.Is(err, syscall.EROFS) {
		t.Errorf("create in a read-only subtree: %v, want EROFS", err)
	}

	// Served over 9P2000.u, the errno of a bound filesystem's error
	// (dirfs's EEXIST for a name that exists) reaches the client.
	cc, sc := net.Pipe()
	go func() {
		defer sc.Close()
		(&server.Server{FS: n}).ServeConn(sc)
	}()
	c, err := client.NewClient(cc, client.WithUnixExtensions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Attach("u", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create("/work/top.txt", 0o644, p9.OWRITE); !errors.Is(err, fs.ErrExist) {
		t.Errorf("creating an existing file through the namespace: %v, want EEXIST", err)
	}
	if _, err := c.Open("/nothing-here", p9.OREAD); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("opening an unbound name through the namespace: %v, want ENOENT", err)
	}
}
