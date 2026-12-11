//go:build !linux

package listen

import (
	"net"
	"os"
)

// peerUID has no portable standard-library implementation outside
// Linux (Darwin and the BSDs use different, non-syscall-package APIs),
// so it reports the process's own uid and the socket's 0600 mode is
// the only check. See the package documentation.
func peerUID(c *net.UnixConn) (uint32, error) {
	return uint32(os.Getuid()), nil
}
