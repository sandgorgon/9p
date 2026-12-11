package p9

import (
	"errors"
	"io/fs"
	"runtime"
	"syscall"
	"testing"
)

func TestErrnoTable(t *testing.T) {
	for _, p := range wireErrnos {
		if got := ErrnoFromWire(p.wire); ErrnoToWire(got) != p.wire {
			t.Errorf("wire %d -> %v -> wire %d", p.wire, got, ErrnoToWire(got))
		}
		if got := ErrnoToWire(p.local); got != p.wire {
			t.Errorf("ErrnoToWire(%v) = %d, want %d", p.local, got, p.wire)
		}
		if runtime.GOOS == "linux" && uint32(p.local) != p.wire {
			t.Errorf("on Linux, %v is %d but the table says %d", p.local, uint32(p.local), p.wire)
		}
	}
	if ErrnoToWire(0) != 0 || ErrnoFromWire(0) != 0 || ErrnoFromWire(9999) != 0 {
		t.Error("0 and unknown numbers must translate to 0")
	}
}

func TestRerrorUnwrapsToErrno(t *testing.T) {
	err := error(&RerrorFcall{Ename: "file does not exist", Errno: 2})
	if !errors.Is(err, fs.ErrNotExist) || !errors.Is(err, syscall.ENOENT) {
		t.Errorf("Rerror with errno 2 does not match ENOENT / fs.ErrNotExist")
	}
	if err.Error() != "file does not exist" {
		t.Errorf("message = %q", err.Error())
	}
	if errors.Is(&RerrorFcall{Ename: "file does not exist"}, fs.ErrNotExist) {
		t.Error("an Rerror without errno matched fs.ErrNotExist")
	}
	if errors.Is(&RerrorFcall{Ename: "?", Errno: 9999}, syscall.Errno(9999)) {
		t.Error("an unknown wire errno unwrapped to something")
	}
}

type wrapped struct{ err error }

func (w wrapped) Error() string { return "wrapped: " + w.err.Error() }
func (w wrapped) Unwrap() error { return w.err }

func TestErrorFcall(t *testing.T) {
	r := ErrorFcall(wrapped{&fs.PathError{Op: "open", Path: "x", Err: syscall.ENOTEMPTY}})
	if r.Ename != "wrapped: open x: "+syscall.ENOTEMPTY.Error() || r.Errno != 39 {
		t.Errorf("ErrorFcall = %+v, want the message and Linux errno 39", r)
	}
	if r := ErrorFcall(errors.New("plain")); r.Errno != 0 || r.Ename != "plain" {
		t.Errorf("ErrorFcall(plain) = %+v", r)
	}
	relayed := &RerrorFcall{Ename: "from upstream", Errno: 17}
	if ErrorFcall(relayed) != relayed {
		t.Error("an *RerrorFcall was not passed through as it is")
	}
}
