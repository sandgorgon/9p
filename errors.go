package p9

import (
	"errors"
	"syscall"
)

// Errors returned while framing or decoding a 9P2000 message. These
// indicate a malformed message on the wire — protocol-level failures
// (a file not found, permission denied, and so on) are reported by
// the peer as an RerrorFcall instead.
var (
	ErrTruncated     = errors.New("p9: message truncated")
	ErrTrailingBytes = errors.New("p9: trailing bytes after message")
	ErrMsgTooLarge   = errors.New("p9: message exceeds msize")
	ErrUnknownType   = errors.New("p9: unknown message type")
	ErrTooManyWElem  = errors.New("p9: too many walk elements")
)

// RerrorFcall is the error reply to any T-message. It implements the
// error interface so it can be returned directly from client RPC
// calls: its message is Ename, and on a 9P2000.u connection it also
// unwraps to the errno the server sent, so errors.Is(err,
// fs.ErrNotExist) and errors.Is(err, syscall.ENOENT) work.
type RerrorFcall struct {
	Ename string

	// Errno is 9P2000.u only: present on the wire only when the
	// connection negotiated VersionU. It is the error's Linux errno
	// number (see ErrnoToWire), or 0 when the server gave none.
	Errno uint32
}

func (m *RerrorFcall) Error() string { return m.Ename }

// Unwrap returns this system's errno for Errno, or nil if there is
// none or it is not one ErrnoFromWire knows.
func (m *RerrorFcall) Unwrap() error {
	if e := ErrnoFromWire(m.Errno); e != 0 {
		return e
	}
	return nil
}

func (m *RerrorFcall) MsgType() FcallType { return Rerror }

func (m *RerrorFcall) marshalBody(e *encoder) {
	e.string(m.Ename)
	if e.unix {
		e.uint32(m.Errno)
	}
}

func (m *RerrorFcall) unmarshalBody(d *decoder) {
	m.Ename = d.string()
	if d.unix {
		m.Errno = d.uint32()
	}
}

// ErrorFcall returns the Rerror that reports err: its message, and the
// errno it wraps (a syscall.Errno found with errors.As) for 9P2000.u
// connections. An err that is already an *RerrorFcall, as a server
// relaying another server's reply has, is returned as it is.
func ErrorFcall(err error) *RerrorFcall {
	if re, ok := err.(*RerrorFcall); ok {
		return re
	}
	r := &RerrorFcall{Ename: err.Error()}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		r.Errno = ErrnoToWire(errno)
	}
	return r
}
