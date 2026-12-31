package proc

// devices.go - what a file may offer beyond read and write (W11-S01): its
// own ioctls (Ioctler), physical memory for mmap(MAP_SHARED) (Mappable),
// and readiness (Poller, poll.go), which also gives it O_NONBLOCK. A device
// file from devfs is unwrapped to its device first. Device memory is the
// device's: proc maps it but never frees or copies it (mem.go).
// Docs: docs/04-plan/waves/WAVE-11-doom.md.

import (
	"syscall"

	"burrow/kernel/fs/devfs"
)

const oNonblock = 0x800

// Ioctler is a file with ioctls of its own; in and out copy the caller's
// memory at an address (EFAULT on a bad one).
type Ioctler interface {
	Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error)
}

// CapIoctler is an Ioctler some of whose requests need a capability, as
// Linux's drivers check one (W50-S01: RTC_SET_TIME wants CAP_SYS_TIME);
// IoctlCap returns its number, or -1 for a request anyone may make.
type CapIoctler interface {
	IoctlCap(req uint64) int
}

// Mappable is device memory that mmap(MAP_SHARED) maps: size bytes from
// physical address pa (page-aligned).
type Mappable interface {
	PhysRange() (pa, size uint64)
}

// WriteCombined is a Mappable whose memory the kernel maps write-combining
// (a framebuffer, W21-S04): a program's mapping gets the same type, never a
// second one (PIT-64).
type WriteCombined interface {
	WriteCombined() bool
}

// nowReader is a device that O_NONBLOCK reads at once, ready or not: what
// is there, or EAGAIN. /dev/dsp starts recording with it (W60-S04).
type nowReader interface {
	ReadNow(b []byte) (int, error)
}

// device is what f's interfaces are looked up on: the device behind a
// devfs file, else the file itself.
func device(f *file) any {
	if d, ok := f.f.(interface{ Device() devfs.Device }); ok {
		return d.Device()
	}
	return f.f
}

// wouldBlock: f is non-blocking and not ready for want (pollIn/pollOut).
func wouldBlock(f *file, want int16) bool {
	if f.flags&oNonblock == 0 {
		return false
	}
	pl, ok := device(f).(Poller)
	if !ok {
		return false
	}
	rev, _ := pl.Poll()
	return rev&(want|pollHup|pollErr) == 0
}

func (p *Process) deviceIoctl(d Ioctler, req, arg uint64) int64 {
	if c, ok := d.(CapIoctler); ok {
		if cr := p.Cred(); c.IoctlCap(req) >= 0 && !cr.capable(c.IoctlCap(req)) {
			return -int64(syscall.EPERM)
		}
	}
	r, err := d.Ioctl(req, arg, p.mem.CopyIn, p.mem.CopyOut)
	if err != nil {
		return errno(err)
	}
	return r
}

// mmapDevice maps n bytes of fd's device memory from offset off at addr.
func (p *Process) mmapDevice(fd, off, n uint64, flags uint64, pr Prot, fixed bool, addr uint64) int64 {
	f := p.fds.get(fd)
	if f == nil {
		return -int64(syscall.EBADF)
	}
	m, ok := device(f).(Mappable)
	switch {
	case !ok:
		return -int64(syscall.ENODEV)
	case f.flags&oAccMode == oWRONLY || f.flags&oAccMode == oRDONLY && pr&ProtWrite != 0:
		return -int64(syscall.EACCES) // BUG-0323
	case flags&mapShared == 0:
		return -int64(syscall.EINVAL) // a private copy of device memory: not supported
	}
	pa, size := m.PhysRange()
	if off%PageSize != 0 || off > size || n > pageUp(size)-off {
		return -int64(syscall.EINVAL)
	}
	addr, err := p.pickAddrFlags(addr, n, flags)
	if err != 0 {
		return err
	}
	if wc, ok := m.(WriteCombined); ok && wc.WriteCombined() {
		pr |= ProtWC
	}
	if err := p.mem.MapDevice(addr, pa+off, n, pr); err != nil {
		return -int64(syscall.ENOMEM)
	}
	if f.flags&oAccMode == oRDONLY {
		p.mem.keepReadOnly(addr, n)
	}
	return int64(addr)
}
