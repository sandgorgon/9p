package hellofs_test

import (
	"io"
	"net"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/examples/hellofs"
	"github.com/sandgorgon/9p/server"
)

// TestGuide runs the client half of docs/GUIDE.md against hellofs.
func TestGuide(t *testing.T) {
	for _, unix := range []bool{false, true} {
		cconn, sconn := net.Pipe()
		srv := &server.Server{FS: &hellofs.FS{Greeting: "hello, world\n"}}
		go srv.ServeConn(sconn)

		var opts []client.Option
		if unix {
			opts = append(opts, client.WithUnixExtensions())
		}
		c, err := client.NewClient(cconn, opts...)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Attach("glenda", ""); err != nil {
			t.Fatal(err)
		}

		f, err := c.Open("/hello", p9.OREAD)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(b) != "hello, world\n" {
			t.Errorf("unix=%v: read /hello = %q, %v", unix, b, err)
		}

		d, err := c.Open("/", p9.OREAD)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := d.ReadDir()
		d.Close()
		if err != nil || len(entries) != 1 || entries[0].Name != "hello" || entries[0].Length != 13 {
			t.Errorf("unix=%v: ls / = %+v, %v", unix, entries, err)
		}

		if g, err := c.Open("/hello/../hello", p9.OREAD); err != nil {
			t.Errorf("unix=%v: open /hello/../hello: %v", unix, err)
		} else {
			g.Close()
		}
		if _, err := c.Open("/hello", p9.OWRITE); err == nil {
			t.Errorf("unix=%v: opening /hello for writing succeeded", unix)
		}
		if _, err := c.Open("/nope", p9.OREAD); err == nil {
			t.Errorf("unix=%v: opening /nope succeeded", unix)
		}
		c.Close()
	}
}
