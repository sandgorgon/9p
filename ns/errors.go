package ns

import (
	"fmt"
	"syscall"
)

// nsError is an error the namespace itself reports. It unwraps to an
// errno, so errors.Is(err, fs.ErrNotExist) works and a 9P2000.u server
// serving the namespace sends the errno along with the message.
type nsError struct {
	msg   string
	errno syscall.Errno
}

func (e *nsError) Error() string { return e.msg }
func (e *nsError) Unwrap() error { return e.errno }

// noSuchFile is the error for a name that no layer of a union has.
func noSuchFile(name string) error {
	return &nsError{fmt.Sprintf("ns: %s: no such file", name), syscall.ENOENT}
}
