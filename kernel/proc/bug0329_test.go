package proc_test

// bug0329_test.go - W59-S04: a claim in SCM_CREDENTIALS reaches the
// receiver, a message without one carries the real ids, bind takes
// AF_UNSPEC for any address on an AF_INET socket, and TSYNC names the
// thread in its way by the caller's numbers.

import (
	"syscall"
	"testing"
)

func TestBUG0329ClaimedCredentials(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	a, b := r.pair(p, sockStream)
	r.put(p, scratch+700, []byte{1, 0, 0, 0})
	r.call(p, 54, b, 1, 16, scratch+700, 4) // SO_PASSCRED
	got := func() [3]uint32 {
		ctl, _ := r.recvCtl(p, b, 64)
		if len(ctl) < 28 {
			t.Fatalf("no credentials: % x", ctl)
		}
		return [3]uint32{le.Uint32(ctl[16:]), le.Uint32(ctl[20:]), le.Uint32(ctl[24:])}
	}
	send := func(pid, uid, gid uint32) int64 {
		c := le.AppendUint64(nil, 28)
		for _, v := range []uint32{1, 2, pid, uid, gid, 0} { // SOL_SOCKET, SCM_CREDENTIALS
			c = le.AppendUint32(c, v)
		}
		r.put(p, scratch+1200, c)
		r.put(p, scratch+1300, []byte("x"))
		r.put(p, scratch+1400, append(le64(scratch+1300), le64(1)...))
		h := make([]byte, 56)
		le.PutUint64(h[16:], scratch+1400)
		le.PutUint64(h[24:], 1)
		le.PutUint64(h[32:], scratch+1200)
		le.PutUint64(h[40:], 32)
		r.put(p, scratch+1500, h)
		return r.call(p, 46, a, scratch+1500, 0)
	}
	if n := send(uint32(p.PID), 1234, 77); n != 1 {
		t.Fatalf("root's claim = %d", n)
	}
	if c := got(); c != [3]uint32{uint32(p.PID), 1234, 77} {
		t.Errorf("the receiver got %v, want root's claim %d 1234 77", c, p.PID)
	}
	r.call(p, 117, 1000, 2000, 0) // setresuid: real 1000, effective 2000
	r.call(p, 1, a, scratch+1300, 1)
	if c := got(); c[1] != 1000 {
		t.Errorf("a message without a claim says uid %d, want the real one, 1000", c[1])
	}
	if e := send(uint32(p.PID), 5, 0); e != -int64(syscall.EPERM) {
		t.Errorf("a user's claim of another uid = %d, want EPERM", e)
	}
}

func TestBUG0329BindAnyFamily(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 41, 2, 1, 0))
	sa := make([]byte, 16)
	sa[2], sa[3] = 0x1F, 0x90 // port 8080, family and address 0
	r.put(p, scratch, sa)
	if e := r.call(p, 49, fd, scratch, 16); e != 0 {
		t.Errorf("bind(AF_UNSPEC, 0.0.0.0:8080) = %d", e)
	}
	other := uint64(r.call(p, 41, 2, 1, 0))
	sa[4] = 127
	r.put(p, scratch, sa)
	if e := r.call(p, 49, other, scratch, 16); e != -int64(syscall.EAFNOSUPPORT) {
		t.Errorf("bind(AF_UNSPEC, 127.0.0.0) = %d, want EAFNOSUPPORT", e)
	}
}

func TestBUG0329TsyncNamesItsOwnNumber(t *testing.T) {
	r, p := mountRig(t)
	filter := func(nt uint64, flags uint64) int64 { return r.callAs(nt, nrSeccomp, 1, flags, scratch+512) }
	if e := r.installFilter(p, [][4]uint32{{0x06, 0, 0, 0x7fff0000}}); e != 0 { // leaves the program in memory
		t.Fatalf("install = %d", e)
	}
	if e := r.call(p, nrUnshare, newPID); e != 0 {
		t.Fatalf("unshare = %d", e)
	}
	r.call(p, nrFork)
	first := r.lastThread(p.TID())
	tid := r.callAs(first, 56, threadFlags, scratch+0x800, 0, 0, 0)
	second := r.lastThread(first)
	if tid != 2 {
		t.Fatalf("the namespace's second thread is %d, want 2", tid)
	}
	if e := filter(second, 0); e != 0 {
		t.Fatalf("the thread's own filter = %d", e)
	}
	if got := filter(first, 1); got != 2 {
		t.Errorf("TSYNC past a thread with its own filter = %d, want 2", got)
	}
}
