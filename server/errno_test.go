package server_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"syscall"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/server"
)

// errFS's root fails every walk with err.
type errFS struct{ err error }

func (e errFS) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	return errFile{e.err}, nil
}

type errFile struct{ err error }

func (f errFile) Qid() p9.Qid                                       { return p9.Qid{Type: p9.QTDIR} }
func (f errFile) Stat(context.Context) (p9.Stat, error)             { return p9.Stat{Mode: p9.DMDIR}, nil }
func (f errFile) WStat(context.Context, p9.Stat) error              { return f.err }
func (f errFile) Walk(context.Context, string) (server.File, error) { return nil, f.err }
func (f errFile) Open(context.Context, p9.Mode) error               { return nil }
func (f errFile) Create(context.Context, string, p9.Mode, p9.Mode) (server.File, error) {
	return nil, f.err
}
func (f errFile) Read(context.Context, int64, []byte) (int, error)  { return 0, f.err }
func (f errFile) Write(context.Context, int64, []byte) (int, error) { return 0, f.err }
func (f errFile) Remove(context.Context) error                      { return f.err }
func (f errFile) Close() error                                      { return nil }

func dialErrFS(t *testing.T, backendErr error, opts ...client.Option) *client.Fid {
	t.Helper()
	cc, sc := net.Pipe()
	go func() {
		defer sc.Close()
		(&server.Server{FS: errFS{backendErr}}).ServeConn(sc)
	}()
	c, err := client.NewClient(cc, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	root, err := c.Attach("u", "")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// TestErrnoOverTheWire: a backend error that wraps a syscall.Errno
// reaches a 9P2000.u client as its message and its errno; a plain
// 9P2000 client gets the message only.
func TestErrnoOverTheWire(t *testing.T) {
	backend := fmt.Errorf("lock held: %w", syscall.EEXIST)

	_, err := dialErrFS(t, backend, client.WithUnixExtensions()).Walk("x")
	if err == nil || err.Error() != "lock held: "+syscall.EEXIST.Error() {
		t.Fatalf("9P2000.u walk error = %v, want the backend's message", err)
	}
	if !errors.Is(err, fs.ErrExist) || !errors.Is(err, syscall.EEXIST) {
		t.Errorf("9P2000.u error %v does not match EEXIST / fs.ErrExist", err)
	}

	_, err = dialErrFS(t, backend).Walk("x")
	if err == nil || err.Error() != "lock held: "+syscall.EEXIST.Error() {
		t.Fatalf("9P2000 walk error = %v, want the backend's message", err)
	}
	if errors.Is(err, fs.ErrExist) {
		t.Error("a plain 9P2000 error carried an errno")
	}
}

// TestErrnoRelayed: a backend that returns another server's Rerror (as
// a namespace relaying a remote server does) passes its errno on.
func TestErrnoRelayed(t *testing.T) {
	upstream := &p9.RerrorFcall{Ename: "directory not empty", Errno: p9.ErrnoToWire(syscall.ENOTEMPTY)}
	_, err := dialErrFS(t, upstream, client.WithUnixExtensions()).Walk("x")
	if !errors.Is(err, syscall.ENOTEMPTY) || err.Error() != "directory not empty" {
		t.Errorf("relayed error = %v, want ENOTEMPTY with its message", err)
	}
}

// TestUnknownFidIsEBADF checks the server's own error for an unknown
// fid carries EBADF.
func TestUnknownFidIsEBADF(t *testing.T) {
	cc, sc := net.Pipe()
	go func() {
		defer sc.Close()
		(&server.Server{FS: errFS{nil}}).ServeConn(sc)
	}()
	defer cc.Close()
	send := func(m p9.Message) p9.Message {
		t.Helper()
		if _, err := cc.Write(p9.MarshalVersion(1, m, true)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 8192)
		n, err := cc.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		_, reply, err := p9.UnmarshalVersion(buf[:n], true)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	if _, err := cc.Write(p9.Marshal(p9.NoTag, &p9.TversionFcall{Msize: 8192, Version: p9.VersionU})); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8192)
	if _, err := cc.Read(buf); err != nil {
		t.Fatal(err)
	}
	reply := send(&p9.TstatFcall{Fid: 42})
	re, ok := reply.(*p9.RerrorFcall)
	if !ok || !errors.Is(re, syscall.EBADF) {
		t.Errorf("Tstat of an unknown fid = %#v, want an Rerror with EBADF", reply)
	}
}
