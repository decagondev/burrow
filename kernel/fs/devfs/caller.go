package devfs

// caller.go - a device request that needs more of its caller than memory
// (W61-S03): graphics devices hand out and take descriptors, wait, and ask
// who calls. kernel/proc implements it; a device offers
// IoctlFor(req, arg, Caller) instead of Ioctl. Docs: ADR-0023.

// Caller is the program behind an ioctl.
type Caller interface {
	// In and Out copy the program's memory at va (EFAULT on a bad address).
	In(va uint64, b []byte) error
	Out(va uint64, b []byte) error
	// Pin is the program's own pages in [va, va+n), by their physical
	// addresses, kept where they are until release even if the program lets
	// go of them: for a device that is to read them, or write them too.
	Pin(va, n uint64, write bool) (frames []uint64, release func(), err error)
	// Install gives the program a new descriptor for d, which is closed
	// with its last one; on an error d has been closed.
	Install(d Device, name string, cloexec, readOnly bool) (int32, error)
	// File is what is behind descriptor fd (the device of a device file),
	// kept open until release; nil when there is none.
	File(fd int32) (d any, release func())
	// Wait waits for ready to close; EINTR when a signal comes first.
	Wait(ready <-chan struct{}) error
	Nonblocking() bool // the device was opened, or set, O_NONBLOCK
	Capable(cap int) bool
	IDs() (pid int, uid uint32)
}
