package proc_test

// landlock_test.go - Landlock through the system calls (W38-S03) on a real
// VFS: the ABI version, a ruleset granting a directory, creation inside
// and outside it, a reparenting rename refused with EXDEV, ftruncate
// decided at open, and a domain that only grows. landlocktest checks the
// same on the host's Linux and on Burrow.

import (
	"encoding/binary"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	nrLLCreate, nrLLAdd, nrLLRestrict   = 444, 445, 446
	nrFtruncate                         = 77
	oDIRECTORY                          = 0o200000
	llWriteFile, llReadFile, llReadDir  = 1 << 1, 1 << 2, 1 << 3
	llRemoveFile, llMakeReg, llTruncate = 1 << 5, 1 << 8, 1 << 14
)

// ruleset makes a ruleset handling fs rights, granting each path its rights.
func (r *rig) ruleset(p *proc.Process, handled uint64, rules map[string]uint64) int64 {
	var attr [24]byte
	binary.LittleEndian.PutUint64(attr[:], handled)
	r.put(p, scratch+512, attr[:])
	rs := r.call(p, nrLLCreate, scratch+512, 24, 0)
	if rs < 0 {
		r.t.Fatalf("landlock_create_ruleset = %d", rs)
	}
	for path, rights := range rules {
		fd := r.call(p, nrOpen, r.str(p, scratch, path), oDIRECTORY)
		if fd < 0 {
			r.t.Fatalf("open %s = %d", path, fd)
		}
		var pb [12]byte
		binary.LittleEndian.PutUint64(pb[:], rights)
		binary.LittleEndian.PutUint32(pb[8:], uint32(fd))
		r.put(p, scratch+768, pb[:])
		if e := r.call(p, nrLLAdd, uint64(rs), 1, scratch+768, 0); e != 0 {
			r.t.Fatalf("landlock_add_rule %s = %d", path, e)
		}
		r.call(p, nrClose, uint64(fd))
	}
	return rs
}

func TestLandlockThroughCalls(t *testing.T) {
	r, root := permRig(t)
	if v := r.call(root, nrLLCreate, 0, 0, 1); v != 6 {
		t.Fatalf("ABI version %d", v)
	}
	r.call(root, nrMkdir, r.str(root, scratch, "/tmp/in"), 0o777)
	if fd := r.create(root, "/tmp/in/old", 0o644); fd < 0 {
		t.Fatalf("create = %d", fd)
	}
	all := uint64(llWriteFile | llReadFile | llReadDir | llRemoveFile | llMakeReg | llTruncate)
	rs := r.ruleset(root, all, map[string]uint64{"/tmp/in": all &^ llTruncate})
	rs2 := r.ruleset(root, llMakeReg, map[string]uint64{"/tmp": llMakeReg}) // made now: /tmp is not readable after
	if e := r.call(root, nrLLRestrict, uint64(rs), 0); e != 0 {
		t.Fatalf("landlock_restrict_self = %d", e)
	}
	if fd := r.create(root, "/tmp/in/new", 0o644); fd < 0 {
		t.Errorf("create inside the rule: %d", fd)
	}
	if fd := r.create(root, "/tmp/out", 0o644); fd != -int64(syscall.EACCES) {
		t.Errorf("create outside the rule, even as root: %d", fd)
	}
	from, to := r.str(root, scratch, "/tmp/in/new"), r.str(root, scratch+128, "/tmp/moved")
	if e := r.call(root, nrRename, from, to); e != -int64(syscall.EXDEV) {
		t.Errorf("rename out of the rule: %d", e)
	}
	fd := r.call(root, nrOpen, r.str(root, scratch, "/tmp/in/old"), oWRONLY)
	if fd < 0 {
		t.Fatalf("open for writing = %d", fd)
	}
	if e := r.call(root, nrFtruncate, uint64(fd), 0); e != -int64(syscall.EACCES) {
		t.Errorf("ftruncate without TRUNCATE: %d", e)
	}
	// a second layer granting more changes nothing the first refuses
	r.call(root, nrLLRestrict, uint64(rs2), 0)
	if fd := r.create(root, "/tmp/out", 0o644); fd != -int64(syscall.EACCES) {
		t.Errorf("a later layer widened the first: %d", fd)
	}
}

// BUG-0131: an older caller's smaller struct (8 bytes at ABI 1-3, 16 at
// ABI 4-5) panicked the kernel: the check for a newer struct's fields
// sliced past the size it was given.
func TestBUG0131LandlockOlderAttr(t *testing.T) {
	r, root := permRig(t)
	var attr [32]byte
	binary.LittleEndian.PutUint64(attr[:], llReadFile)
	r.put(root, scratch+512, attr[:])
	for _, size := range []uint64{8, 16, 24, 32} {
		if fd := r.call(root, nrLLCreate, scratch+512, size, 0); fd < 0 {
			t.Errorf("landlock_create_ruleset of %d bytes = %d", size, fd)
		}
	}
	attr[28] = 1
	r.put(root, scratch+512, attr[:])
	if e := r.call(root, nrLLCreate, scratch+512, 32, 0); e != -int64(syscall.E2BIG) {
		t.Errorf("a newer struct's unknown field: %d, want E2BIG", e)
	}
}
