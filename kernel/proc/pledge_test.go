package proc_test

// pledge_test.go - pledge(2) and unveil(2) through the system calls
// (W38-S04) on a real VFS: promises that only shrink, "error"'s ENOSYS for
// a call outside them, unveil's view of a directory with its rights, the
// lock, and pledge without "unveil" locking it. The kills are pledgetest's
// on Burrow (ports-smoke).

import (
	"syscall"
	"testing"
)

const nrPledge, nrUnveil = 0x4010, 0x4011

func TestPledgeThroughCalls(t *testing.T) {
	r, p := permRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/seen"), 0o777)
	if fd := r.create(p, "/tmp/seen/f", 0o644); fd < 0 {
		t.Fatalf("create = %d", fd)
	}
	if fd := r.create(p, "/tmp/hidden", 0o644); fd < 0 {
		t.Fatalf("create = %d", fd)
	}
	if e := r.call(p, nrPledge, r.str(p, scratch, "stdio bogus"), 0); e != -int64(syscall.EINVAL) {
		t.Errorf("an unknown promise: %d", e)
	}
	if e := r.call(p, nrUnveil, r.str(p, scratch, "/tmp/seen"), r.str(p, scratch+256, "rw")); e != 0 {
		t.Fatalf("unveil = %d", e)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/seen/f"), oWRONLY); fd < 0 {
		t.Errorf("open inside the view: %d", fd)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/hidden"), 0); fd != -int64(syscall.EACCES) {
		t.Errorf("open outside the view: %d", fd)
	}
	if fd := r.create(p, "/tmp/seen/new", 0o644); fd != -int64(syscall.EACCES) {
		t.Errorf("create without c: %d", fd)
	}
	promises := r.str(p, scratch+512, "stdio rpath wpath error")
	if e := r.call(p, nrPledge, promises, 0); e != 0 {
		t.Fatalf("pledge = %d", e)
	}
	if e := r.call(p, nrUnveil, r.str(p, scratch, "/tmp"), r.str(p, scratch+256, "r")); e != -int64(syscall.EPERM) {
		t.Errorf("unveil after a pledge without unveil: %d", e)
	}
	if e := r.call(p, nrPledge, r.str(p, scratch, "stdio rpath wpath cpath"), 0); e != -int64(syscall.EPERM) {
		t.Errorf("a promise added: %d", e)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/seen/f"), 0); fd < 0 {
		t.Errorf("open under rpath: %d", fd)
	}
	if e := r.call(p, nrMkdir, r.str(p, scratch, "/tmp/seen/d"), 0o755); e != -int64(syscall.ENOSYS) {
		t.Errorf("mkdir without cpath, under error: %d", e)
	}
	if e := r.call(p, nrPledge, r.str(p, scratch, "stdio error"), 0); e != 0 {
		t.Fatalf("pledge shrunk = %d", e)
	}
	if fd := r.call(p, nrOpen, r.str(p, scratch, "/tmp/seen/f"), 0); fd != -int64(syscall.ENOSYS) {
		t.Errorf("open after rpath was given up: %d", fd)
	}
}
