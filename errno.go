package p9

import "syscall"

// 9P2000.u's Rerror carries a numeric errno next to the message. Its
// numbers are Linux's, whatever the operating system at either end
// (it is what the Linux kernel's 9P client expects), while
// syscall.Errno values differ between systems: ENOTEMPTY is 39 on
// Linux and 66 on macOS. ErrnoToWire and ErrnoFromWire translate
// between the two for the errnos a file server reports.

// wireErrnos pairs each errno's Linux number with this system's value.
var wireErrnos = []struct {
	wire  uint32
	local syscall.Errno
}{
	{1, syscall.EPERM},
	{2, syscall.ENOENT},
	{4, syscall.EINTR},
	{5, syscall.EIO},
	{7, syscall.E2BIG},
	{9, syscall.EBADF},
	{11, syscall.EAGAIN},
	{12, syscall.ENOMEM},
	{13, syscall.EACCES},
	{16, syscall.EBUSY},
	{17, syscall.EEXIST},
	{18, syscall.EXDEV},
	{19, syscall.ENODEV},
	{20, syscall.ENOTDIR},
	{21, syscall.EISDIR},
	{22, syscall.EINVAL},
	{23, syscall.ENFILE},
	{24, syscall.EMFILE},
	{26, syscall.ETXTBSY},
	{27, syscall.EFBIG},
	{28, syscall.ENOSPC},
	{29, syscall.ESPIPE},
	{30, syscall.EROFS},
	{31, syscall.EMLINK},
	{32, syscall.EPIPE},
	{34, syscall.ERANGE},
	{36, syscall.ENAMETOOLONG},
	{38, syscall.ENOSYS},
	{39, syscall.ENOTEMPTY},
	{40, syscall.ELOOP},
	{95, syscall.EOPNOTSUPP},
	{95, syscall.ENOTSUP}, // the same as EOPNOTSUPP on Linux, not on macOS
	{104, syscall.ECONNRESET},
	{110, syscall.ETIMEDOUT},
	{122, syscall.EDQUOT},
}

// ErrnoToWire returns the 9P2000.u (Linux) number for e, or 0 if e is
// 0 or has no Linux counterpart that this package knows.
func ErrnoToWire(e syscall.Errno) uint32 {
	for _, p := range wireErrnos {
		if p.local == e {
			return p.wire
		}
	}
	return 0
}

// ErrnoFromWire returns this system's errno for a 9P2000.u (Linux)
// number, or 0 if n is 0 or not one this package knows.
func ErrnoFromWire(n uint32) syscall.Errno {
	for _, p := range wireErrnos {
		if p.wire == n {
			return p.local
		}
	}
	return 0
}
