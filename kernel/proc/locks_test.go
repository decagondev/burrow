package proc_test

// locks_test.go - BUG-0048: fcntl record locks are kept: a write lock
// refuses another process's read lock (F_GETLK says whose), an unlock
// frees part of a range, closing any descriptor of the file drops the
// owner's locks, and an OFD lock belongs to its description.

import (
	"encoding/binary"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

func TestBug0048RecordLocks(t *testing.T) {
	r, a := permRig(t)
	b := r.spawn()
	const oRDWR = 2
	open := func(p *proc.Process) uint64 {
		fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/db"), oRDWR|oCREAT, 0o666)
		if fd < 0 {
			t.Fatalf("open = %d", fd)
		}
		return uint64(fd)
	}
	lock := func(p *proc.Process, fd, cmd uint64, typ int16, start, n int64) int64 {
		buf := make([]byte, 32)
		binary.LittleEndian.PutUint16(buf[0:], uint16(typ))
		binary.LittleEndian.PutUint64(buf[8:], uint64(start))
		binary.LittleEndian.PutUint64(buf[16:], uint64(n))
		r.put(p, scratch+1024, buf)
		return r.call(p, 72, fd, cmd, scratch+1024)
	}
	const getlk, setlk, ofdSetlk = 5, 6, 37
	const rd, wr, un = 0, 1, 2
	fa, fb := open(a), open(b)
	if e := lock(a, fa, setlk, wr, 0, 100); e != 0 {
		t.Fatalf("a write lock = %d", e)
	}
	if e := lock(b, fb, setlk, rd, 50, 10); e != -int64(syscall.EAGAIN) {
		t.Errorf("a read lock over another's write lock = %d, want EAGAIN", e)
	}
	if e := lock(b, fb, getlk, rd, 50, 10); e != 0 {
		t.Fatalf("F_GETLK = %d", e)
	}
	got := read(b, scratch+1024, 32)
	if typ, pid := binary.LittleEndian.Uint16(got), int(int32(binary.LittleEndian.Uint32(got[24:]))); typ != wr || pid != a.PID {
		t.Errorf("F_GETLK says type %d pid %d, want the write lock of pid %d", typ, pid, a.PID)
	}
	if e := lock(a, fa, setlk, un, 0, 50); e != 0 {
		t.Fatalf("unlock = %d", e)
	}
	if e := lock(b, fb, setlk, rd, 10, 20); e != 0 {
		t.Errorf("a read lock where the write lock was undone = %d", e)
	}
	if e := lock(b, fb, setlk, wr, 60, 10); e != -int64(syscall.EAGAIN) {
		t.Errorf("a write lock over the rest of a's lock = %d, want EAGAIN", e)
	}
	other := open(a)
	r.call(a, nrClose, other) // any close of the file drops a's locks
	if e := lock(b, fb, setlk, wr, 60, 10); e != 0 {
		t.Errorf("after a closed another descriptor of the file: %d, want its locks gone", e)
	}
	lock(b, fb, setlk, un, 0, 0)
	if e := lock(a, fa, ofdSetlk, wr, 0, 0); e != 0 {
		t.Fatalf("an OFD write lock = %d", e)
	}
	r.call(a, nrClose, open(a)) // a POSIX close: the OFD lock stays
	if e := lock(b, fb, setlk, rd, 5, 1); e != -int64(syscall.EAGAIN) {
		t.Errorf("an OFD lock went with another descriptor's close: %d", e)
	}
	r.call(a, nrClose, fa) // its description's last close
	if e := lock(b, fb, setlk, rd, 5, 1); e != 0 {
		t.Errorf("an OFD lock outlived its description: %d", e)
	}
}
