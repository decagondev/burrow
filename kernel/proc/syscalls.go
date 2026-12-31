package proc

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"syscall"

	"burrow/kernel/audit"

	"gvisor.dev/gvisor/pkg/tcpip"
)

// Linux x86-64 numbers of the calls implemented (docs/02-architecture/POSIX_COVERAGE.md).
const (
	sysRead          = 0
	sysWrite         = 1
	sysOpen          = 2
	sysClose         = 3
	sysFstat         = 5
	sysLseek         = 8
	sysMmap          = 9
	sysMunmap        = 11
	sysBrk           = 12
	sysRtSigaction   = 13
	sysRtSigprocmask = 14
	sysIoctl         = 16
	sysReadv         = 19
	sysWritev        = 20
	sysNanosleep     = 35
	sysGetpid        = 39
	sysClone         = 56
	sysFork          = 57
	sysVfork         = 58
	sysExecve        = 59
	sysExit          = 60
	sysWait4         = 61
	sysGetppid       = 110
	sysGetuid        = 102
	sysGetgid        = 104
	sysGeteuid       = 107
	sysGetegid       = 108
	sysPrctl         = 157
	sysArchPrctl     = 158
	sysGettid        = 186
	sysSetTidAddress = 218
	sysClockGettime  = 228
	sysExitGroup     = 231
	sysOpenat        = 257
)

// handler runs one call; exited means the process is gone (no reply).
type handler func(p *Process, a [6]uint64) (res int64, exited bool)

func ok(r int64) (int64, bool) { return r, false }

var table = map[uint64]handler{
	sysClose: sysCloseFn,
	sysFstat: sysFstatFn, sysLseek: sysLseekFn, sysMmap: sysMmapFn, sysMunmap: sysMunmapFn,
	sysBrk:     sysBrkFn,
	sysGetppid: sysGetppidFn, sysGetpid: pidFn,
}

// The calls that need the calling thread (thread.go has the rest).
func init() {
	for nr, h := range map[uint64]thandler{
		sysRead: sysReadFn, sysWrite: sysWriteFn, sysReadv: sysReadvFn, sysWritev: sysWritevFn,
		sysNanosleep: sysNanosleepFn, sysArchPrctl: sysArchPrctlFn,
		sysFork: sysForkFn, sysVfork: sysVforkFn, sysClone: sysCloneFn, sysExecve: sysExecveFn,
		sysWait4: sysWait4Fn,
	} {
		ttable[nr] = h
	}
}

func pidFn(p *Process, _ [6]uint64) (int64, bool) { return ok(int64(p.out(p.PID))) } // W39-S03
func zeroFn(*Process, [6]uint64) (int64, bool)    { return ok(0) }

const maxIO = 1 << 20 // one read or write moves at most this much

func sysWriteFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if int64(a[2]) < 0 {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(t.writeAll(a[0], a[2], func(off, k uint64) ([]byte, error) { // past maxIO in pieces (writefull.go)
		b := make([]byte, k)
		return b, p.mem.CopyIn(a[1]+off, b)
	}))
}

// write is one write(2); EPIPE also raises SIGPIPE at the caller, as on
// Linux (BUG-0015: before W14-S06 pipes returned EPIPE silently).
func (t *Thread) write(fd uint64, b []byte) int64 {
	r := t.writeFile(fd, b)
	if r == -int64(syscall.EPIPE) {
		t.send(sigPIPE, sigInfo{signo: sigPIPE, code: siKernel})
	}
	return r
}

// nowWriter is a file whose writes may block (a pipe), with the write
// O_NONBLOCK asks for: what fits now, EAGAIN if nothing does.
type nowWriter interface {
	Canceller
	WriteNow(b []byte) (int, error)
}

func (t *Thread) writeFile(fd uint64, b []byte) int64 {
	p := t.p
	f := p.fds.get(fd)
	switch {
	case f == nil || f.flags&oAccMode == oRDONLY:
		return -int64(syscall.EBADF)
	case f.console != nil:
		f.console.Write(b)
		return int64(len(b))
	}
	if wouldBlock(f, pollOut) {
		return -int64(syscall.EAGAIN)
	}
	if tf, isT := device(f).(ttyFile); isT { // TOSTOP: a background job's write (W35-S01)
		if e := t.backgroundWrite(tf.t); e != 0 {
			return e
		}
	}
	b, e := p.fsizeLimited(f, b, -1) // RLIMIT_FSIZE (fsize.go)
	if e < 0 {
		return e
	}
	var n int
	var err error
	block := f.flags&oNonblock == 0
	switch w := device(f).(type) {
	case *sockEnd: // a socket: the chunk carries the writer's pid (SCM_CREDENTIALS)
		n, err = w.sendFrom(b, p.msgCred(), block, t.cancel())
	case *inetSock: // O_NONBLOCK writes what fits (BUG-0049)
		n, err = w.send(b, tcpip.WriteOptions{}, block, t.cancel())
	case nowWriter: // a pipe: O_NONBLOCK writes what fits (BUG-0044)
		if !block {
			n, err = w.WriteNow(b)
		} else {
			n, err = w.WriteCancel(b, t.cancel()) // may block until a reader makes room
		}
	case audit.SubjectWriter: // /dev/audit: config and user records name their writer (W37-S06)
		n, err = w.WriteAs(b, t.subject())
	case Canceller:
		n, err = w.WriteCancel(b, t.patience(f))
		if !block && errors.Is(err, syscall.EINTR) {
			err = syscall.EAGAIN
		}
	case io.Writer: // a device or a writable file
		n, err = w.Write(b)
	default:
		return -int64(syscall.EBADF)
	}
	if err != nil && n == 0 {
		return errno(err)
	}
	f.modified(n)
	return int64(n)
}

// writev(fd, iov, iovcnt): struct iovec { void *base; size_t len; }.
func sysWritevFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if a[2] > 1024 {
		return ok(-int64(syscall.EINVAL))
	}
	iov := make([]byte, 16*a[2])
	if err := p.mem.CopyIn(a[1], iov); err != nil {
		return ok(errno(err))
	}
	var total uint64
	for i := uint64(0); i < a[2]; i++ {
		total += binary.LittleEndian.Uint64(iov[16*i+8:])
		if int64(total) < 0 {
			return ok(-int64(syscall.EINVAL)) // more than SSIZE_MAX
		}
	}
	return ok(t.writeAll(a[0], total, func(off, k uint64) ([]byte, error) { // maxIO at a time (BUG-0086, writefull.go)
		return p.iovPiece(iov, off, k)
	}))
}

func sysReadFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	b, e := t.readFile(a[0], a[2])
	if e < 0 {
		return ok(e)
	}
	if err := p.mem.CopyOut(a[1], b); err != nil {
		return ok(errno(err))
	}
	n := t.readRest(a[0], a[1], a[2], uint64(len(b))) // BUG-0154: a regular file reads to the count
	return ok(int64(n))
}

// readv: one read of the iovecs' total length, scattered over them (W11:
// musl's stdio reads with it).
func sysReadvFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if a[2] > 1024 {
		return ok(-int64(syscall.EINVAL))
	}
	iov := make([]byte, 16*a[2])
	if err := p.mem.CopyIn(a[1], iov); err != nil {
		return ok(errno(err))
	}
	var total uint64
	for i := uint64(0); i < a[2]; i++ {
		total += binary.LittleEndian.Uint64(iov[16*i+8:])
	}
	if total > maxIO {
		total = maxIO
	}
	b, e := t.readFile(a[0], total)
	if e < 0 {
		return ok(e)
	}
	n := len(b)
	for i := uint64(0); i < a[2] && len(b) > 0; i++ {
		base, size := binary.LittleEndian.Uint64(iov[16*i:]), binary.LittleEndian.Uint64(iov[16*i+8:])
		k := min(uint64(len(b)), size)
		if err := p.mem.CopyOut(base, b[:k]); err != nil {
			return ok(errno(err))
		}
		b = b[k:]
	}
	return ok(int64(n))
}

// patience is what ends a wait of t's in a call on f: a signal, or for
// O_NONBLOCK nothing at all, the channel is closed already. The call was
// ready a moment ago, but another thread may have been quicker (BUG-0322:
// it then waited).
func (t *Thread) patience(f *file) <-chan struct{} {
	if f.flags&oNonblock != 0 {
		return over
	}
	return t.cancel()
}

var over = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

// readFile is one read(2) of at most n bytes from fd: the bytes, or -errno.
func (t *Thread) readFile(fd, n uint64) ([]byte, int64) {
	p := t.p
	f := p.fds.get(fd)
	switch {
	case f == nil || f.flags&oAccMode == oWRONLY:
		return nil, -int64(syscall.EBADF)
	case f.console != nil:
		return nil, 0 // console input reaches processes with the TTY (W10-S05): EOF until then
	}
	if _, isDir := f.f.(fs.ReadDirFile); isDir {
		return nil, -int64(syscall.EISDIR) // BUG-0086: as Linux (Node's readFile of a directory)
	}
	if nr, isN := device(f).(nowReader); isN && f.flags&oNonblock != 0 { // W60-S04
		buf := make([]byte, min(n, maxIO))
		k, err := nr.ReadNow(buf)
		return buf[:k], errno(err)
	}
	if wouldBlock(f, pollIn) {
		return nil, -int64(syscall.EAGAIN)
	}
	if tf, isT := device(f).(ttyFile); isT { // the foreground job reads its terminal (BUG-0041)
		if e := t.backgroundRead(tf.t); e != 0 {
			return nil, e
		}
	}
	buf := make([]byte, min(n, maxIO))
	var k int
	var err error
	if c, isC := device(f).(Canceller); isC {
		k, err = c.ReadCancel(buf, t.patience(f))
		if f.flags&oNonblock != 0 && errors.Is(err, syscall.EINTR) {
			err = syscall.EAGAIN
		}
	} else if n, shared := p.readShared(f, buf); shared { // BUG-0188 (readshared.go)
		k = n
	} else {
		k, err = f.f.Read(buf)
	}
	if err != nil && err != io.EOF {
		return nil, errno(err)
	}
	if k > 0 && f.notes != nil {
		p.sys.note(f.getPath(), inAccess, false)
	}
	return buf[:k], 0
}

func sysCloseFn(p *Process, a [6]uint64) (int64, bool) { return ok(errno(p.fds.close(a[0]))) }

// nanosleep(req, rem): clock_nanosleep on the monotonic clock (clock.go).
func sysNanosleepFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.clockSleep(35, a, clockMonotonic, 0, a[0], a[1]))
}

func sysGetppidFn(p *Process, _ [6]uint64) (int64, bool) {
	p.sys.mu.Lock()
	defer p.sys.mu.Unlock()
	return ok(int64(p.out(p.PPID))) // W39-S03: 0 for a parent outside the namespace
}

func sysForkFn(t *Thread, _ [6]uint64) (int64, bool) {
	return ok(t.p.outID(t.fork(eventFork, sysFork)))
}

// sysVforkFn is vfork(2) as Linux's: CLONE_VM|CLONE_VFORK on the caller's
// stack, the parent held until the child execs or exits (BUG-0162: a copy
// kept the locks other threads held, which musl's vfork, unlike its fork,
// does not take first: a JVM's child hung in malloc).
func sysVforkFn(t *Thread, _ [6]uint64) (int64, bool) {
	return ok(t.p.outID(t.forkShared(0, eventVfork, sysVfork, nil, cloneVM|cloneVfork, cloneIDs{})))
}

func sysExecveFn(t *Thread, a [6]uint64) (int64, bool) { return ok(t.execve(a[0], a[1], a[2])) }

func sysWait4Fn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.wait4(int64(int32(a[0])), a[1], a[2], a[3]))
}
