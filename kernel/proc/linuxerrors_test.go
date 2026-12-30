package proc_test

// linuxerrors_test.go - four answers that were not Linux's, found while
// writing the manual's pages from the handlers (W58-S04): BUG-0299 (semop),
// BUG-0300 (shmat over what is mapped), BUG-0301 (setpgid into a group that
// is not there) and BUG-0302 (mmap without a kind). Docs:
// docs/living/BUGS_AND_MITIGATIONS.md.

import (
	"syscall"
	"testing"
)

func TestBUG0299SemopErrors(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	id := uint64(r.call(p, nrSemget, 0, 1, ipcCreatFlag|0o600))
	n := r.sops(p, scratch, [3]int{0, -1, 0})
	ts := make([]byte, 16)
	le.PutUint64(ts, ^uint64(0)) // -1 s
	r.put(p, scratch+64, ts)
	le.PutUint64(ts, 0)
	le.PutUint64(ts[8:], 1_000_000_000)
	r.put(p, scratch+80, ts)
	for _, c := range []struct {
		what string
		got  int64
		want syscall.Errno
	}{
		{"no operations", r.call(p, nrSemop, id, scratch, 0), syscall.EINVAL},
		{"501 operations", r.call(p, nrSemop, id, scratch, 501), syscall.E2BIG},
		{"a set that never was", r.call(p, nrSemop, 9999, scratch, n), syscall.EINVAL},
		{"a timeout of -1 s", r.call(p, 220, id, scratch, n, scratch+64), syscall.EINVAL},
		{"a timeout of 10^9 ns", r.call(p, 220, id, scratch, n, scratch+80), syscall.EINVAL},
	} {
		if c.got != -int64(c.want) {
			t.Errorf("%s = %d, want %v", c.what, c.got, c.want)
		}
	}
}

func TestBUG0300ShmatKeepsWhatIsMapped(t *testing.T) {
	const shmRemap, at = 0o40000, 0x5000_0000
	r := newRig(t)
	p := r.spawn()
	id := uint64(r.call(p, nrShmget, 0, 4096, ipcCreat|0o600))
	if got := r.call(p, 9, at, 4096, 3, 0x32, ^uint64(0), 0); got != at { // mmap MAP_FIXED
		t.Fatalf("mmap = %#x", got)
	}
	r.put(p, at, []byte("mine"))
	if got := r.call(p, nrShmat, id, at, 0); got != -int64(syscall.EINVAL) {
		t.Errorf("shmat over a mapping = %#x, want EINVAL", got)
	}
	if b := read(p, at, 4); string(b) != "mine" {
		t.Errorf("the mapping says %q after it", b)
	}
	if got := r.call(p, nrShmat, id, 0, shmRemap); got != -int64(syscall.EINVAL) {
		t.Errorf("SHM_REMAP without an address = %#x, want EINVAL", got)
	}
	if got := r.call(p, nrShmat, id, at+0x10000, 0); got != at+0x10000 {
		t.Errorf("shmat at a free address = %#x", got)
	}
	if got := r.call(p, nrShmat, id, at, shmRemap); got != at {
		t.Errorf("shmat SHM_REMAP = %#x", got)
	}
}

func TestBUG0301SetpgidWantsAGroup(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	a, _ := r.forkChild(p, p.TID())
	b, _ := r.forkChild(p, p.TID())
	if e := r.call(p, 109, uint64(b), uint64(a)); e != -int64(syscall.EPERM) {
		t.Errorf("setpgid to a process that leads no group = %d, want EPERM", e)
	}
	if e := r.call(p, 109, uint64(a), uint64(a)); e != 0 {
		t.Fatalf("setpgid(a, a) = %d", e)
	}
	if e := r.call(p, 109, uint64(b), uint64(a)); e != 0 {
		t.Errorf("setpgid(b, a's group) = %d", e)
	}
	q := r.spawn() // a session of its own
	if e := r.call(p, 109, uint64(b), uint64(q.PID)); e != -int64(syscall.EPERM) {
		t.Errorf("setpgid into another session's group = %d, want EPERM", e)
	}
}

func TestBUG0302MmapWantsAKind(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const anon = 0x20
	if got := r.call(p, 9, 0, 4096, 3, anon, ^uint64(0), 0); got != -int64(syscall.EINVAL) {
		t.Errorf("mmap neither private nor shared = %#x, want EINVAL", got)
	}
	for _, kind := range []uint64{1, 2} {
		if got := r.call(p, 9, 0, 4096, 3, anon|kind, ^uint64(0), 0); got <= 0 {
			t.Errorf("mmap of kind %d = %d", kind, got)
		}
	}
}
