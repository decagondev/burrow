package proc

// fileioctl.go - the ioctl requests every open file answers (W29-S02:
// CPython makes pipes and sockets non-blocking with FIONBIO rather than
// fcntl, and the first boot answered ENOTTY). FIONBIO sets or clears
// O_NONBLOCK on the open file description, as fcntl(F_SETFL) does;
// FIOCLEX and FIONCLEX set and clear the descriptor's close-on-exec flag,
// as fcntl(F_SETFD); FIOASYNC is accepted and never sends SIGIO. They come
// before a device's or a terminal's own requests, as in Linux's
// do_vfs_ioctl. Docs: POSIX_COVERAGE.md (ioctl), WAVE-29-python.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	fionclex = 0x5450
	fioclex  = 0x5451
	fionbio  = 0x5421
	fioasync = 0x5452
)

// fileIoctl answers req for descriptor n (handled false: the file's own).
func (p *Process) fileIoctl(n uint64, f *file, req, arg uint64) (int64, bool) {
	if r, handled := p.flagsIoctl(f, req, arg); handled { // W37-S04: lsattr, chattr
		return r, true
	}
	switch req {
	case fioclex, fionclex:
		p.fds.setCloexec(int(int32(n)), req == fioclex)
		return 0, true
	case fionbio, fioasync:
		var b [4]byte
		if err := p.mem.CopyIn(arg, b[:]); err != nil {
			return -int64(syscall.EFAULT), true
		}
		if req == fionbio {
			on := binary.LittleEndian.Uint32(b[:]) != 0
			f.mu.Lock()
			if on {
				f.flags |= oNonblock
			} else {
				f.flags &^= oNonblock
			}
			f.mu.Unlock()
		}
		return 0, true
	}
	return 0, false
}
