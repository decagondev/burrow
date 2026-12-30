package proc_test

// linuxerrors2_test.go - what a second reading of twenty manual pages
// against the handlers found (W58-S05): BUG-0303 (clone's thread ids for a
// process), BUG-0304 (Landlock and abstract datagrams), BUG-0305 (a
// terminal's requests), BUG-0306 (Unix sockets), BUG-0307
// (copy_file_range) and BUG-0308 (alarm, landlock_create_ruleset). Docs:
// docs/living/BUGS_AND_MITIGATIONS.md.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/tty"
)

func TestBUG0303ForkSetsThreadIDs(t *testing.T) {
	const settls, parentTID, childClear, childTID = 0x80000, 0x100000, 0x200000, 0x1000000
	r := newRig(t)
	p := r.spawn()
	r.put(p, scratch, []byte{1, 1, 1, 1, 2, 2, 2, 2})
	pid := r.call(p, 56, settls|parentTID|childClear|childTID|17, 0, scratch, scratch+4, scratch+0x700)
	if pid <= 0 {
		t.Fatalf("clone = %d", pid)
	}
	if got := le.Uint32(read(p, scratch, 4)); int64(got) != pid {
		t.Errorf("CLONE_PARENT_SETTID wrote %d in the parent, want %d", got, pid)
	}
	if got := le.Uint32(read(p, scratch+4, 4)); got != 0x02020202 {
		t.Errorf("CLONE_CHILD_SETTID changed the parent's memory: %#x", got)
	}
	kid := r.newestThread(p.TID())
	if got := r.callAs(kid, 186); got != pid { // gettid
		t.Fatalf("the newest thread is %d, want %d", got, pid)
	}
	r.callAs(kid, 1, 1, scratch+4, 4) // the child writes its word on the console
	if got := le.Uint32([]byte(r.console.String() + "????")); int64(got) != pid {
		t.Errorf("CLONE_CHILD_SETTID wrote %d in the child, want %d", got, pid)
	}
	if got := r.nu.Snapshot(kid).FS; got != scratch+0x700 {
		t.Errorf("the child's TLS is %#x, want %#x", got, uint64(scratch+0x700))
	}
}

func TestBUG0304LandlockAbstractDatagrams(t *testing.T) {
	r, _ := vfsRig(t)
	p, q := r.spawn(), r.spawn()
	bound := func(name string) {
		s := uint64(r.call(q, 41, 1, sockDgram, 0))
		if e := r.call(q, 49, s, scratch, r.addr(q, scratch, name)); e != 0 {
			t.Fatalf("bind %q = %d", name, e)
		}
	}
	bound("\x00outside")
	bound("/tmp/outside")
	before := uint64(r.call(p, 41, 1, sockDgram, 0))
	if e := r.call(p, 42, before, scratch, r.addr(p, scratch, "\x00outside")); e != 0 {
		t.Fatalf("connect before the restriction = %d", e)
	}
	attr := make([]byte, 24)
	attr[16] = 1 // LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	r.put(p, scratch+512, attr)
	rs := r.call(p, 444, scratch+512, 24, 0)
	if r.call(p, 157, 38, 1, 0, 0, 0) != 0 || rs < 0 || r.call(p, 446, uint64(rs), 0) != 0 {
		t.Fatalf("restrict (ruleset %d)", rs)
	}
	s := uint64(r.call(p, 41, 1, sockDgram, 0))
	n := r.addr(p, scratch, "\x00outside")
	if e := r.call(p, 42, s, scratch, n); e != -int64(syscall.EPERM) {
		t.Errorf("connect to an abstract name outside = %d, want EPERM", e)
	}
	if e := r.call(p, 44, s, scratch+512, 1, 0, scratch, n); e != -int64(syscall.EPERM) {
		t.Errorf("sendto an abstract name outside = %d, want EPERM", e)
	}
	if e := r.call(p, 1, before, scratch+512, 1); e != 1 {
		t.Errorf("write on a socket connected before = %d", e)
	}
	if e := r.call(p, 42, s, scratch, r.addr(p, scratch, "/tmp/outside")); e != 0 {
		t.Errorf("connect to a path = %d", e)
	}
	own := uint64(r.call(p, 41, 1, sockDgram, 0))
	n = r.addr(p, scratch, "\x00inside")
	if r.call(p, 49, own, scratch, n) != 0 || r.call(p, 42, s, scratch, n) != 0 {
		t.Error("a name bound under the same restriction is refused")
	}
}

func TestBUG0305TerminalRequests(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	p := r.spawn()
	for _, c := range []byte("typed\r") {
		term.Input(c)
	}
	for _, c := range []struct {
		what     string
		req, arg uint64
		want     int64
		left     int
	}{
		{"TCSBRK 1 (tcdrain)", 0x5409, 1, 0, 6},
		{"TCFLSH 3", 0x540B, 3, -int64(syscall.EINVAL), 6},
		{"TCFLSH TCOFLUSH", 0x540B, 1, 0, 6},
		{"TCFLSH TCIFLUSH", 0x540B, 0, 0, 0},
		{"a request nobody knows", 0x5999, 0, -int64(syscall.ENOTTY), 0},
	} {
		if got := r.call(p, 16, 0, c.req, c.arg); got != c.want {
			t.Errorf("%s = %d, want %d", c.what, got, c.want)
		}
		if term.Pending() != c.left {
			t.Errorf("%s left %d bytes of input, want %d", c.what, term.Pending(), c.left)
		}
	}
}

func TestBUG0306UnixSocketAnswers(t *testing.T) {
	const rcvtimeo, sndtimeo = 20, 21
	r, _ := vfsRig(t)
	p := r.spawn()
	r.call(p, 53, 1, sockStream, 0, scratch) // socketpair
	a := uint64(le.Uint32(read(p, scratch, 4)))
	r.timeval(p, scratch+64, 0, 30_000)
	for _, opt := range []uint64{rcvtimeo, sndtimeo} {
		if e := r.call(p, 54, a, 1, opt, scratch+64, 16); e != 0 {
			t.Fatalf("setsockopt(%d) = %d", opt, e)
		}
		r.put(p, scratch+96, []byte{16, 0, 0, 0})
		if e := r.call(p, 55, a, 1, opt, scratch+128, scratch+96); e != 0 || le.Uint64(read(p, scratch+136, 8)) != 30_000 {
			t.Errorf("getsockopt(%d) = %d, %d us", opt, e, le.Uint64(read(p, scratch+136, 8)))
		}
	}
	start := time.Now()
	for _, nr := range []uint64{0, 45} { // read, recvfrom
		if e := r.call(p, nr, a, scratch+256, 8, 0, 0, 0); e != -int64(syscall.EAGAIN) {
			t.Errorf("call %d with nothing to read = %d, want EAGAIN", nr, e)
		}
	}
	if d := time.Since(start); d < 60*time.Millisecond {
		t.Errorf("two timeouts of 30 ms took %v", d)
	}
	l := r.listener(p, "\x00slow", 1)
	r.call(p, 54, l, 1, rcvtimeo, scratch+64, 16)
	if e := r.call(p, 43, l, 0, 0); e != -int64(syscall.EAGAIN) {
		t.Errorf("accept with nobody there = %d, want EAGAIN", e)
	}

	srv, c := uint64(r.call(p, 41, 1, sockDgram, 0)), uint64(r.call(p, 41, 1, sockDgram, 0))
	n := r.addr(p, scratch, "\x00peer")
	r.call(p, 49, srv, scratch, n)
	r.call(p, 42, c, scratch, n)
	r.put(p, scratch+96, []byte{110, 0, 0, 0})
	if e := r.call(p, 52, c, scratch+256, scratch+96); e != 0 || string(read(p, scratch+258, 5)) != "\x00peer" {
		t.Errorf("getpeername of a connected datagram socket = %d %q", e, read(p, scratch+258, 5))
	}
	r.put(p, scratch, []byte{0, 0}) // AF_UNSPEC
	if e := r.call(p, 42, c, scratch, 2); e != 0 {
		t.Errorf("connect AF_UNSPEC = %d", e)
	}
	if e := r.call(p, 52, c, scratch+256, scratch+96); e != -int64(syscall.ENOTCONN) {
		t.Errorf("getpeername after AF_UNSPEC = %d, want ENOTCONN", e)
	}
}

func TestBUG0307CopyFileRangeWithinAFile(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.write(p, "/tmp/one", "0123456789")
	in, out := r.openRW(p, "/tmp/one"), r.openRW(p, "/tmp/one")
	at := func(a, b uint64) {
		v := make([]byte, 16)
		le.PutUint64(v, a)
		le.PutUint64(v[8:], b)
		r.put(p, scratch, v)
	}
	at(0, 2)
	if e := r.call(p, 326, in, scratch, out, scratch+8, 4, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("ranges that overlap = %d, want EINVAL", e)
	}
	at(0, 10) // more than there is: only what there is counts
	if e := r.call(p, 326, in, scratch, out, scratch+8, 100, 0); e != 10 {
		t.Errorf("a file onto its own end = %d, want 10", e)
	}
	lim := make([]byte, 16)
	le.PutUint64(lim, 25)
	le.PutUint64(lim[8:], 25)
	r.put(p, scratch+64, lim)
	r.call(p, 160, 1, scratch+64) // setrlimit(RLIMIT_FSIZE)
	at(0, 20)
	if e := r.call(p, 326, in, scratch, out, scratch+8, 10, 0); e != 5 {
		t.Errorf("a copy across RLIMIT_FSIZE = %d, want 5", e)
	}
}

func TestBUG0308SmallAnswers(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.timeval(p, scratch, 0, 0)
	r.timeval(p, scratch+16, 0, 300_000)
	r.call(p, 38, 0, scratch, 0)
	if left := r.call(p, 37, 0); left != 1 {
		t.Errorf("alarm(0) with 0.3 s left = %d, want 1: 0 says there was none", left)
	}
	if e := r.call(p, 444, 0, 24, 0); e != -int64(syscall.EFAULT) {
		t.Errorf("landlock_create_ruleset without an attr = %d, want EFAULT", e)
	}
}
