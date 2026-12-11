// Package listen provides the Unix-domain socket listener the 9-family
// servers share: a socket only its own user can connect to, with the
// connecting peer's uid made available to the server.
//
// Unix trusts the same user and nobody else, with two independent
// checks, since net.Listen("unix", ...) alone gives neither:
//
//   - The socket file is chmod'd 0600 right after it is created; its
//     mode would otherwise depend on the process umask.
//   - On Linux, every accepted connection's peer uid is read with
//     SO_PEERCRED and compared with os.Getuid(). A mismatch is closed
//     and the accept loop carries on; it is never returned as an Accept
//     error, which would end server.Server.Serve over one unwelcome
//     connection.
//
// There is no portable standard-library equivalent of SO_PEERCRED, so
// on other platforms the second check is skipped and the file mode
// alone is the boundary; the peer is then reported as the process's own
// uid.
//
// To learn who connected, set server.Server.ConnContext to ConnContext
// and call PeerUID from the backend:
//
//	l, err := listen.Unix(path)
//	...
//	srv := &server.Server{FS: fs, ConnContext: listen.ConnContext}
//	go srv.Serve(l)
//	// in Attach:
//	uid, ok := listen.PeerUID(ctx)
package listen

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
)

// MaxUnixPathLen is the longest socket path Unix accepts: the size of
// sockaddr_un.sun_path on Linux, less its terminating NUL.
const MaxUnixPathLen = 107

// CheckUnixPath reports an error if path is too long to be a Unix
// socket address. Dialers can use it to fail with a clear message
// instead of the kernel's EINVAL.
func CheckUnixPath(path string) error {
	if len(path) > MaxUnixPathLen {
		return fmt.Errorf("listen: socket path %q is %d bytes, over the %d-byte Unix socket limit; use a shorter path, for example under $XDG_RUNTIME_DIR", path, len(path), MaxUnixPathLen)
	}
	return nil
}

// Unix listens on a Unix-domain socket at path that only this
// process's own user can connect to (see the package documentation).
// A leftover socket from a process that exited without cleaning up is
// removed first; a socket with a live listener behind it is an error.
// Closing the returned listener removes the socket file.
//
// Every connection it accepts is a *Conn carrying the peer's uid.
func Unix(path string) (net.Listener, error) {
	if err := CheckUnixPath(path); err != nil {
		return nil, err
	}
	if err := removeStale(path); err != nil {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen: %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, fmt.Errorf("listen: chmod %s: %w", path, err)
	}
	return &unixListener{Listener: l, uid: uint32(os.Getuid())}, nil
}

// removeStale clears a socket file left by a listener that exited
// without removing it, so a new one can bind the same path. It dials
// first instead of unlinking blindly, to tell "nothing here", "a dead
// socket" and "a live listener" apart; only a dead socket is removed.
// Anything else (permission denied, a path that isn't a socket, ...)
// is reported rather than guessed at.
func removeStale(path string) error {
	conn, err := net.Dial("unix", path)
	if err == nil {
		conn.Close()
		return fmt.Errorf("listen: %s: address already in use (another process is listening)", path)
	}
	switch {
	case errors.Is(err, syscall.ENOENT):
		return nil
	case errors.Is(err, syscall.ECONNREFUSED):
		// Linux also refuses a connect to a path that is not a socket
		// at all, such as a regular file: never remove one of those.
		fi, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("listen: checking existing socket %s: %w", path, err)
		}
		if fi.Mode().Type() != os.ModeSocket {
			return fmt.Errorf("listen: %s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("listen: removing stale socket %s: %w", path, err)
		}
		return nil
	default:
		return fmt.Errorf("listen: checking existing socket %s: %w", path, err)
	}
}

// Conn is a connection accepted by a Unix listener.
type Conn struct {
	net.Conn

	// UID is the peer's user id. It always equals the listening
	// process's own uid, since any other peer is refused.
	UID uint32
}

type unixListener struct {
	net.Listener
	uid uint32
}

func (l *unixListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uc, ok := c.(*net.UnixConn)
		if !ok {
			c.Close() // cannot happen: this listener only accepts unix connections
			continue
		}
		uid, err := peerUID(uc)
		if err != nil || uid != l.uid {
			c.Close()
			continue
		}
		return &Conn{Conn: c, UID: uid}, nil
	}
}

type peerKey struct{}

// ConnContext is a server.Server.ConnContext hook: for a connection
// accepted by a Unix listener, it returns ctx carrying the peer's uid,
// which PeerUID recovers. Any other connection gets ctx unchanged.
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	if pc, ok := c.(*Conn); ok {
		return context.WithValue(ctx, peerKey{}, pc.UID)
	}
	return ctx
}

// PeerUID returns the peer uid that ConnContext stored in ctx, and
// false if the connection did not come from a Unix listener.
func PeerUID(ctx context.Context) (uint32, bool) {
	uid, ok := ctx.Value(peerKey{}).(uint32)
	return uid, ok
}
