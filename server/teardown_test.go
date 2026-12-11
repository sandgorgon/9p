package server_test

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
	"github.com/sandgorgon/9p/server"
)

// trackFS hands out a fresh trackFile for every Attach, Walk and
// Clone, and records how many of them have been closed, so a test can
// check that the server released every fid it was holding.
type trackFS struct {
	mu      sync.Mutex
	made    int
	closed  int
	readLen int // len(p) passed to the last Read

	// statStarted and statRelease, when non-nil, make Stat block: it
	// signals on statStarted, then waits for statRelease or for ctx.
	statStarted chan struct{}
	statRelease chan struct{}
	// statDone is closed when a blocking Stat returns.
	statDone chan struct{}
	// closedBeforeStatDone records whether any Close ran before a blocking
	// Stat returned; it must stay false.
	closedBeforeStatDone bool
}

func (fs *trackFS) newFile() *trackFile {
	fs.mu.Lock()
	fs.made++
	fs.mu.Unlock()
	return &trackFile{fs: fs}
}

func (fs *trackFS) counts() (made, closed int) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.made, fs.closed
}

func (fs *trackFS) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	return fs.newFile(), nil
}

type trackFile struct {
	fs     *trackFS
	closed bool
}

func (f *trackFile) Qid() p9.Qid { return p9.Qid{Type: p9.QTDIR, Path: 1} }

func (f *trackFile) Stat(ctx context.Context) (p9.Stat, error) {
	fs := f.fs
	if fs.statStarted == nil {
		return p9.Stat{Qid: f.Qid(), Mode: p9.DMDIR | 0o755, Name: "/"}, nil
	}
	defer close(fs.statDone)
	fs.statStarted <- struct{}{}
	select {
	case <-fs.statRelease:
	case <-ctx.Done():
	}
	// Give a teardown that doesn't wait for handlers time to run
	// Close before this Stat finishes.
	time.Sleep(50 * time.Millisecond)
	return p9.Stat{}, ctx.Err()
}

func (f *trackFile) WStat(ctx context.Context, st p9.Stat) error { return nil }

func (f *trackFile) Walk(ctx context.Context, name string) (server.File, error) {
	return f.fs.newFile(), nil
}

func (f *trackFile) Clone(ctx context.Context) (server.File, error) {
	return f.fs.newFile(), nil
}

func (f *trackFile) Open(ctx context.Context, mode p9.Mode) error { return nil }

func (f *trackFile) Create(ctx context.Context, name string, perm, mode p9.Mode) (server.File, error) {
	return nil, errors.New("trackFile: cannot create")
}

func (f *trackFile) Read(ctx context.Context, offset int64, p []byte) (int, error) {
	f.fs.mu.Lock()
	f.fs.readLen = len(p)
	f.fs.mu.Unlock()
	return 0, io.EOF
}

func (f *trackFile) Write(ctx context.Context, offset int64, p []byte) (int, error) {
	return len(p), nil
}

func (f *trackFile) Remove(ctx context.Context) error { return nil }

func (f *trackFile) Close() error {
	fs := f.fs
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if f.closed {
		return errors.New("trackFile: closed twice")
	}
	f.closed = true
	fs.closed++
	if fs.statDone != nil {
		select {
		case <-fs.statDone:
		default:
			fs.closedBeforeStatDone = true
		}
	}
	return nil
}

// serveTrack serves fs over a net.Pipe and returns the client end and
// a channel that receives ServeConn's result when it returns.
func serveTrack(t *testing.T, fs *trackFS, msize uint32) (net.Conn, <-chan error) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	done := make(chan error, 1)
	srv := &server.Server{FS: fs, Msize: msize}
	go func() {
		defer serverConn.Close()
		done <- srv.ServeConn(serverConn)
	}()
	t.Cleanup(func() { clientConn.Close() })
	return clientConn, done
}

func awaitServeDone(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ServeConn did not return after the client hung up")
	}
}

// TestHangupClosesEveryFid checks that a client which disconnects
// without clunking anything still has every one of its fids closed.
func TestHangupClosesEveryFid(t *testing.T) {
	fs := &trackFS{}
	conn, done := serveTrack(t, fs, 0)

	c, err := client.NewClient(conn)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	root, err := c.Attach("glenda", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if _, err := root.Walk("a"); err != nil {
		t.Fatalf("Walk: %v", err)
	}
	clone, err := root.Walk()
	if err != nil {
		t.Fatalf("Walk (clone): %v", err)
	}
	if _, _, err := clone.Open(p9.OREAD); err != nil {
		t.Fatalf("Open: %v", err)
	}

	c.Close() // hang up without clunking anything
	awaitServeDone(t, done)

	made, closed := fs.counts()
	if made != 3 {
		t.Fatalf("backend made %d files, want 3 (attach, walk, clone)", made)
	}
	if closed != made {
		t.Errorf("after hangup %d of %d files were closed, want all", closed, made)
	}
}

// TestHangupDoesNotCloseClunkedFidAgain checks that a fid clunked
// before the hangup is not closed a second time by teardown.
func TestHangupDoesNotCloseClunkedFidAgain(t *testing.T) {
	fs := &trackFS{}
	conn, done := serveTrack(t, fs, 0)

	c, err := client.NewClient(conn)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	root, err := c.Attach("glenda", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	f, err := root.Walk("a")
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if err := f.Clunk(); err != nil {
		t.Fatalf("Clunk: %v", err) // trackFile.Close errors on a second close
	}

	c.Close()
	awaitServeDone(t, done)

	made, closed := fs.counts()
	if closed != made {
		t.Errorf("closed %d of %d files, want all exactly once", closed, made)
	}
}

// TestHangupWaitsForInflightRequests checks that teardown cancels an
// in-flight request and waits for it to return before closing the
// fid it is using.
func TestHangupWaitsForInflightRequests(t *testing.T) {
	fs := &trackFS{
		statStarted: make(chan struct{}, 1),
		statRelease: make(chan struct{}),
		statDone:    make(chan struct{}),
	}
	conn, done := serveTrack(t, fs, 0)

	c, err := client.NewClient(conn)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	root, err := c.Attach("glenda", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	go root.Stat() // blocks in the backend until cancelled

	select {
	case <-fs.statStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("Stat never reached the backend")
	}
	c.Close()
	awaitServeDone(t, done)

	select {
	case <-fs.statDone:
	default:
		t.Fatal("ServeConn returned while a request was still running in the backend")
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.closedBeforeStatDone {
		t.Error("a fid was closed while a request on it was still running")
	}
	if fs.closed != fs.made {
		t.Errorf("closed %d of %d files, want all", fs.closed, fs.made)
	}
}

// rawConn speaks 9P message by message, for tests that need requests
// the client package never sends.
type rawConn struct {
	t    *testing.T
	conn net.Conn
}

func (r *rawConn) rpc(tag p9.Tag, m p9.Message) p9.Message {
	r.t.Helper()
	if err := p9.WriteMessage(r.conn, p9.Marshal(tag, m)); err != nil {
		r.t.Fatalf("write %v: %v", m.MsgType(), err)
	}
	raw, err := p9.ReadMessage(r.conn, 1<<20)
	if err != nil {
		r.t.Fatalf("read reply to %v: %v", m.MsgType(), err)
	}
	gotTag, reply, err := p9.Unmarshal(raw)
	if err != nil {
		r.t.Fatalf("unmarshal reply to %v: %v", m.MsgType(), err)
	}
	if gotTag != tag {
		r.t.Fatalf("reply tag %d, want %d", gotTag, tag)
	}
	if re, ok := reply.(*p9.RerrorFcall); ok {
		r.t.Fatalf("%v: Rerror %q", m.MsgType(), re.Ename)
	}
	return reply
}

// TestTversionClosesEveryFid checks that a second Tversion, which
// resets the session, closes every fid the session held.
func TestTversionClosesEveryFid(t *testing.T) {
	fs := &trackFS{}
	conn, _ := serveTrack(t, fs, 0)
	r := &rawConn{t: t, conn: conn}

	r.rpc(p9.NoTag, &p9.TversionFcall{Msize: 8192, Version: p9.Version})
	r.rpc(1, &p9.TattachFcall{Fid: 1, Afid: p9.NoFid, Uname: "glenda"})
	r.rpc(2, &p9.TwalkFcall{Fid: 1, Newfid: 2, Wname: []string{"a"}})

	r.rpc(p9.NoTag, &p9.TversionFcall{Msize: 8192, Version: p9.Version})

	made, closed := fs.counts()
	if made != 2 || closed != 2 {
		t.Errorf("after Tversion: made %d, closed %d; want 2 and 2", made, closed)
	}

	// The old fids are gone: reusing fid 1 is an attach of a new fid.
	r.rpc(3, &p9.TattachFcall{Fid: 1, Afid: p9.NoFid, Uname: "glenda"})
}

// TestReadCountClampedToMsize checks that a Tread asking for more
// than fits in msize is cut down before the server allocates for it,
// and still gets a reply.
func TestReadCountClampedToMsize(t *testing.T) {
	const msize = 8192
	fs := &trackFS{}
	conn, _ := serveTrack(t, fs, msize)
	r := &rawConn{t: t, conn: conn}

	r.rpc(p9.NoTag, &p9.TversionFcall{Msize: msize, Version: p9.Version})
	r.rpc(1, &p9.TattachFcall{Fid: 1, Afid: p9.NoFid, Uname: "glenda"})
	r.rpc(2, &p9.TopenFcall{Fid: 1, Mode: p9.OREAD})
	r.rpc(3, &p9.TreadFcall{Fid: 1, Offset: 0, Count: 0xFFFFFFFF})

	fs.mu.Lock()
	defer fs.mu.Unlock()
	if want := msize - (4 + 1 + 2 + 4); fs.readLen != want {
		t.Errorf("backend Read got a %d-byte buffer, want %d (msize minus the Rread header)", fs.readLen, want)
	}
}
