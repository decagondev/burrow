package proc

// signalfd.go - signalfd(2) and signalfd4(2) (W41-S01: catatonit, podman's
// --init, waits for its signals this way). A signalfd takes the signals of
// its mask that are pending for the process or the thread that made it, one
// struct signalfd_siginfo (128 bytes) each, lowest first, instead of their
// handlers running; the caller blocks them with sigprocmask, as Linux wants.
// A read with none pending waits (O_NONBLOCK: EAGAIN through the file's
// Poll), and send wakes it through the process's sigFdChanged channel.
// Never takes a signal outside the mask, never changes the signal mask.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01), POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io/fs"
	"sync"
	"syscall"
)

const signalfdInfoBytes = 128 // struct signalfd_siginfo

type signalfd struct {
	p    *Process
	th   *Thread // the thread that made it: its own pending signals count too
	mu   sync.Mutex
	mask uint64
}

func (s *signalfd) setMask(m uint64) { s.mu.Lock(); s.mask = m &^ unblockable; s.mu.Unlock() }
func (s *signalfd) getMask() uint64  { s.mu.Lock(); defer s.mu.Unlock(); return s.mask }

// take removes the lowest pending signal of the mask, the thread's own
// first, with its siginfo; 0 when none is pending.
func (s *signalfd) take() (int, sigInfo) {
	p, mask := s.p, s.getMask()
	p.mu.Lock()
	defer p.mu.Unlock()
	own := s.th.pending & mask
	if ready := (own | p.pending) & mask; ready != 0 {
		sig := 1
		for ready&bit(sig) == 0 {
			sig++
		}
		if own&bit(sig) != 0 {
			s.th.pending &^= bit(sig)
			return sig, s.th.info[sig]
		}
		p.pending &^= bit(sig)
		return sig, p.info[sig]
	}
	return 0, sigInfo{}
}

func (s *signalfd) Read(b []byte) (int, error) { return s.ReadCancel(b, nil) }

// ReadCancel fills b with as many whole signalfd_siginfo records as fit and
// are pending, waiting for the first.
func (s *signalfd) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	if len(b) < signalfdInfoBytes {
		return 0, syscall.EINVAL
	}
	n := 0
	for n+signalfdInfoBytes <= len(b) {
		sig, info := s.take()
		if sig == 0 {
			if n > 0 {
				return n, nil
			}
			select {
			case <-s.p.sigFdWait():
				continue
			case <-cancel:
				return 0, syscall.EINTR
			}
		}
		putSignalfdInfo(b[n:n+signalfdInfoBytes], sig, info)
		n += signalfdInfoBytes
	}
	return n, nil
}

func (s *signalfd) Write([]byte) (int, error) { return 0, syscall.EINVAL }

// WriteCancel makes a signalfd a Canceller, so a read waiting on it ends
// with EINTR when a signal outside its mask arrives, SIGKILL included
// (BUG-0224: catatonit, podman's --init, outlived kill -9).
func (s *signalfd) WriteCancel([]byte, <-chan struct{}) (int, error) { return 0, syscall.EINVAL }

// Poll: readable while a signal of the mask is pending.
func (s *signalfd) Poll() (int16, <-chan struct{}) {
	ch := s.p.sigFdWait()
	p, mask := s.p, s.getMask()
	p.mu.Lock()
	ready := (s.th.pending|p.pending)&mask != 0
	p.mu.Unlock()
	if ready {
		return pollIn, ch
	}
	return 0, ch
}

func (s *signalfd) Close() error               { return nil }
func (s *signalfd) Stat() (fs.FileInfo, error) { return anonInfo("signalfd"), nil }

// putSignalfdInfo writes Linux's struct signalfd_siginfo for sig.
func putSignalfdInfo(b []byte, sig int, info sigInfo) {
	for i := range b {
		b[i] = 0
	}
	le := binary.LittleEndian
	le.PutUint32(b[0:], uint32(sig))          // ssi_signo
	le.PutUint32(b[4:], uint32(info.errno))   // ssi_errno
	le.PutUint32(b[8:], uint32(info.code))    // ssi_code
	le.PutUint32(b[12:], uint32(info.pid))    // ssi_pid
	le.PutUint32(b[16:], info.uid)            // ssi_uid
	le.PutUint32(b[40:], uint32(info.status)) // ssi_status (BUG-0181: was written at 48, ssi_ptr)
	if info.queued {                          // sigqueue.go
		le.PutUint32(b[44:], uint32(info.value)) // ssi_int
		le.PutUint64(b[48:], info.value)         // ssi_ptr
	} else if info.code == siTimer { // W46-S03
		le.PutUint32(b[24:], uint32(info.timerID)) // ssi_tid
		le.PutUint32(b[32:], uint32(info.overrun)) // ssi_overrun
		le.PutUint32(b[44:], uint32(info.value))   // ssi_int
		le.PutUint64(b[48:], info.value)           // ssi_ptr
	}
	le.PutUint64(b[72:], info.addr) // ssi_addr
}

// sigFdWait is the channel closed at the next signal made pending for p or
// one of its threads (send, signal.go).
func (p *Process) sigFdWait() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sigFdChanged == nil {
		p.sigFdChanged = make(chan struct{})
	}
	return p.sigFdChanged
}

// sigFdNotifyLocked wakes signalfd readers and pollers (p.mu held).
func (p *Process) sigFdNotifyLocked() {
	if p.sigFdChanged != nil {
		close(p.sigFdChanged)
		p.sigFdChanged = nil
	}
}

const (
	sfdCloexec  = 0x80000 // O_CLOEXEC
	sfdNonblock = 0x800   // O_NONBLOCK
)

// signalfd4(fd, mask, sizemask, flags): a new signalfd when fd is -1, else
// fd's mask replaced.
func sysSignalfd4Fn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if a[2] != sigsetBytes || a[3]&^(sfdCloexec|sfdNonblock) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	var b [sigsetBytes]byte
	if err := p.mem.CopyIn(a[1], b[:]); err != nil {
		return ok(errno(err))
	}
	mask := binary.LittleEndian.Uint64(b[:])
	if int32(a[0]) != -1 {
		f := p.fds.get(a[0])
		if f == nil {
			return ok(-int64(syscall.EBADF))
		}
		s, isS := f.f.(*signalfd)
		if !isS {
			return ok(-int64(syscall.EINVAL))
		}
		s.setMask(mask)
		return ok(int64(int32(a[0])))
	}
	s := &signalfd{p: p, th: t}
	s.setMask(mask)
	f := newFile(s, nil)
	f.flags = oRDONLY | int(a[3])&oNonblock
	n, err := p.fds.add(f, 0, a[3]&sfdCloexec != 0)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

func init() {
	ttable[289] = sysSignalfd4Fn
	ttable[282] = func(t *Thread, a [6]uint64) (int64, bool) { // signalfd: no flags
		return sysSignalfd4Fn(t, [6]uint64{a[0], a[1], a[2], 0})
	}
}
