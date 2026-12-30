package proc

import (
	"encoding/binary"
	"io/fs"
	"syscall"
	"time"

	"burrow/kernel/landlock"
	"burrow/kernel/tty"
)

// SetTerminal makes t the controlling terminal: new programs get it as
// fds 0-2, and its ^C/^\ signal the foreground process group.
func (s *System) SetTerminal(t *tty.TTY) {
	s.mu.Lock()
	s.tty = t
	s.mu.Unlock()
	t.Signal = func(pgrp, sig int) { s.KillGroup(pgrp, sig) }
}

// ttyFile is a terminal as an open file: the console (/dev/tty, fds 0-2)
// or a pseudo-terminal's slave (m is its pair; W16-S03).
type ttyFile struct {
	t *tty.TTY
	m *tty.Master
}

func (f ttyFile) Read(b []byte) (int, error)  { return f.t.Read(b) }
func (f ttyFile) Write(b []byte) (int, error) { return f.t.Write(b) }
func (f ttyFile) ReadCancel(b []byte, c <-chan struct{}) (int, error) {
	return f.t.ReadCancel(b, c)
}
func (f ttyFile) WriteCancel(b []byte, c <-chan struct{}) (int, error) {
	return f.t.WriteCancel(b, c)
}
func (f ttyFile) Poll() (int16, <-chan struct{}) {
	readable, ch := f.t.Poll()
	if readable {
		return pollIn | pollOut, ch
	}
	return pollOut, ch
}
func (f ttyFile) WaitInput(delta int) { f.t.Waiting(delta) }
func (f ttyFile) Close() error {
	if f.m != nil {
		f.m.CloseSlave()
	}
	return nil
}
func (f ttyFile) Stat() (fs.FileInfo, error) { return ttyInfo{}, nil }

type ttyInfo struct{}

func (ttyInfo) Name() string       { return "tty" }
func (ttyInfo) Size() int64        { return 0 }
func (ttyInfo) Mode() fs.FileMode  { return fs.ModeDevice | fs.ModeCharDevice | 0o620 }
func (ttyInfo) ModTime() time.Time { return time.Time{} }
func (ttyInfo) IsDir() bool        { return false }
func (ttyInfo) Sys() any           { return nil }

// stdio is fds 0-2 for a new program: the terminal, else the console.
func (s *System) stdio() *fdTable {
	s.mu.Lock()
	t := s.tty
	s.mu.Unlock()
	if t == nil {
		return newFDTable(s.console)
	}
	f := newFile(ttyFile{t, nil}, nil)
	f.setPath("dev/tty1") // the console's own name: what ttyname finds (W23-S03)
	f.flags = oRDWR
	f.refs.Store(3)
	return &fdTable{fds: map[int]fd{0: {file: f}, 1: {file: f}, 2: {file: f}}}
}

// ioctl requests (Linux asm-generic/ioctls.h)
const (
	tcgets     = 0x5401
	tcsets     = 0x5402
	tcsetsw    = 0x5403
	tcsetsf    = 0x5404
	tcsbrk     = 0x5409
	tcflsh     = 0x540B
	tiocsctty  = 0x540E
	tiocgpgrp  = 0x540F
	tiocspgrp  = 0x5410
	tiocgwinsz = 0x5413
	tiocswinsz = 0x5414
	fionread   = 0x541B
	tiocnotty  = 0x5422
	tiocgsid   = 0x5429
	termiosLen = 36
)

// ioctl: the terminal's requests; everything else is not a terminal.
func sysIoctlFn(p *Process, a [6]uint64) (int64, bool) {
	a[1] = uint64(uint32(a[1])) // the request is an unsigned int: musl's int arrives sign-extended (BUG-0019)
	f := p.fds.get(a[0])
	if f != nil && f.llNo&landlock.IoctlDev != 0 && !llIoctlFree[a[1]] { // W38-S03
		return ok(-int64(syscall.EACCES))
	}
	if f == nil {
		return ok(-int64(syscall.EBADF))
	}
	if r, handled := p.fileIoctl(a[0], f, a[1], a[2]); handled { // FIONBIO and friends (W29-S02)
		return ok(r)
	}
	if r, handled := p.ifIoctl(f, a[1], a[2]); handled { // SIOCGIFINDEX, SIOCGIFNAME (W29-S04)
		return ok(r)
	}
	if d, isD := device(f).(Ioctler); isD {
		return ok(p.deviceIoctl(d, a[1], a[2]))
	}
	t, master := terminal(f)
	if t == nil {
		return ok(-int64(syscall.ENOTTY))
	}
	if r, handled := p.ptyIoctl(t, master, a[1], a[2]); handled {
		return ok(r)
	}
	le := binary.LittleEndian
	put := func(b []byte) (int64, bool) { return ok(errno(p.mem.CopyOut(a[2], b))) }
	switch a[1] {
	case tcgets:
		tm := t.Termios()
		b := make([]byte, termiosLen)
		le.PutUint32(b[0:], tm.Iflag)
		le.PutUint32(b[4:], tm.Oflag)
		le.PutUint32(b[8:], tm.Cflag)
		le.PutUint32(b[12:], tm.Lflag)
		b[16] = tm.Line
		copy(b[17:], tm.CC[:])
		return put(b)
	case tcsets, tcsetsw, tcsetsf:
		b := make([]byte, termiosLen)
		if err := p.mem.CopyIn(a[2], b); err != nil {
			return ok(errno(err))
		}
		tm := tty.Termios{Iflag: le.Uint32(b[0:]), Oflag: le.Uint32(b[4:]), Cflag: le.Uint32(b[8:]),
			Lflag: le.Uint32(b[12:]), Line: b[16]}
		copy(tm.CC[:], b[17:])
		t.SetTermios(tm, a[1] == tcsetsf)
		return ok(0)
	case tcsbrk: // tcdrain, tcsendbreak: what was written is out already, and there is no line to break
		return ok(0)
	case tcflsh: // BUG-0305
		return ok(flushTTY(t, master != nil, a[2]))
	case tiocgwinsz:
		rows, cols := t.Size()
		b := make([]byte, 8)
		le.PutUint16(b[0:], rows)
		le.PutUint16(b[2:], cols)
		return put(b)
	case tiocswinsz:
		b := make([]byte, 8)
		if err := p.mem.CopyIn(a[2], b); err != nil {
			return ok(errno(err))
		}
		t.SetSize(le.Uint16(b[0:]), le.Uint16(b[2:]))
		return ok(0)
	case tiocgpgrp:
		if master == nil && p.terminalOf() != t { // W59-S02: another session's, as Linux's ENOTTY
			return ok(-int64(syscall.ENOTTY))
		}
		b := make([]byte, 4)
		le.PutUint32(b, uint32(p.out(t.Foreground())))
		return put(b)
	case tiocspgrp:
		b := make([]byte, 4)
		if err := p.mem.CopyIn(a[2], b); err != nil {
			return ok(errno(err))
		}
		pg := p.in(int(int32(le.Uint32(b)))) // W39-S03: the caller's number
		if e := p.mayForeground(t, pg); e != 0 {
			return ok(e)
		}
		t.SetForeground(pg)
		return ok(0)
	case fionread:
		b := make([]byte, 4)
		le.PutUint32(b, uint32(t.Pending()))
		return put(b)
	case tiocgsid:
		sid := t.Session()
		if sid == 0 || master == nil && p.terminalOf() != t {
			return ok(-int64(syscall.ENOTTY))
		}
		b := make([]byte, 4)
		le.PutUint32(b, uint32(p.out(sid)))
		return put(b)
	}
	if master == nil {
		if r, handled := p.vtIoctl(a[1], a[2]); handled {
			return ok(r)
		}
	}
	return ok(-int64(syscall.ENOTTY)) // a request it does not know (BUG-0305)
}

// flushTTY is TCFLSH: what was typed and not read goes. Output never waits
// here, except a master's, which is the input of its slave t.
func flushTTY(t *tty.TTY, master bool, queue uint64) int64 {
	const in, out, both = 0, 1, 2
	input := uint64(in)
	if master {
		input = out
	}
	switch queue {
	case input, both:
		t.Flush()
	case in, out:
	default:
		return -int64(syscall.EINVAL)
	}
	return 0
}

// ---- process groups and sessions ----

func sysSetpgidFn(p *Process, a [6]uint64) (int64, bool) {
	s := p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	pid, pgid := int(int32(a[0])), int(int32(a[1]))
	if pid > 0 { // W39-S03: the caller's numbers
		if pid = p.in(pid); pid == 0 {
			return ok(-int64(syscall.ESRCH))
		}
	}
	if pgid > 0 {
		if pgid = p.in(pgid); pgid == 0 {
			return ok(-int64(syscall.EPERM))
		}
	}
	if pid == 0 {
		pid = p.PID
	}
	if pgid == 0 {
		pgid = pid
	}
	t := s.byPID[pid]
	switch {
	case pgid < 0:
		return ok(-int64(syscall.EINVAL))
	case t == nil || t != p && t.PPID != p.PID:
		return ok(-int64(syscall.ESRCH))
	case t.SID != p.SID || t.PID == t.SID,
		pgid != pid && !s.groupInLocked(pgid, p.SID): // BUG-0301
		return ok(-int64(syscall.EPERM))
	}
	t.PGID = pgid
	return ok(0)
}

func sysGetpgidFn(p *Process, a [6]uint64) (int64, bool) {
	s := p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	t := p
	if a[0] != 0 {
		if t = p.lookPID(int(int32(a[0]))); t == nil {
			return ok(-int64(syscall.ESRCH))
		}
	}
	return ok(int64(p.out(t.PGID)))
}

func sysGetpgrpFn(p *Process, _ [6]uint64) (int64, bool) { return sysGetpgidFn(p, [6]uint64{}) }

func sysSetsidFn(p *Process, _ [6]uint64) (int64, bool) {
	s := p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.byPID {
		if t.PGID == p.PID && t != p || p.PGID == p.PID {
			return ok(-int64(syscall.EPERM)) // already a group leader
		}
	}
	p.SID, p.PGID = p.PID, p.PID
	p.ctty, p.noCtty, p.lostTTY = nil, true, nil // a new session has no controlling terminal until TIOCSCTTY (BUG-0117)
	return ok(int64(p.out(p.PID)))
}

func sysGetsidFn(p *Process, a [6]uint64) (int64, bool) {
	s := p.sys
	s.mu.Lock()
	defer s.mu.Unlock()
	t := p
	if a[0] != 0 {
		if t = p.lookPID(int(int32(a[0]))); t == nil {
			return ok(-int64(syscall.ESRCH))
		}
	}
	return ok(int64(p.out(t.SID)))
}

func init() {
	for nr, h := range map[uint64]handler{
		16: sysIoctlFn, 109: sysSetpgidFn, 111: sysGetpgrpFn, 112: sysSetsidFn,
		121: sysGetpgidFn, 124: sysGetsidFn,
	} {
		table[nr] = h
	}
}
