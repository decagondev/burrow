package proc_test

// membarrier_test.go - W44-S03: membarrier's commands as Linux answers them,
// get_mempolicy on one node, and huge PROT_NONE reservations that cost
// nothing until touched.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	nrMembarrier   = 324
	nrGetMempolicy = 239
	mbQuery        = 0
	mbGlobal       = 1
	mbPrivate      = 1 << 3
	mbRegPrivate   = 1 << 4
	mbGetRegs      = 1 << 9
)

func TestMembarrier(t *testing.T) {
	defer proc.SetNumCPU(4)()
	r := newRig(t)
	p := r.spawn()
	if n := r.call(p, nrMembarrier, mbQuery, 0); n != 0x27F {
		t.Errorf("QUERY = %#x, want 0x27f (global, private and sync-core with their registrations, get-registrations)", n)
	}
	if e := r.call(p, nrMembarrier, mbPrivate, 0); e != -int64(syscall.EPERM) {
		t.Errorf("PRIVATE_EXPEDITED unregistered = %d, want EPERM", e)
	}
	if e := r.call(p, nrMembarrier, mbRegPrivate, 0); e != 0 {
		t.Errorf("REGISTER_PRIVATE_EXPEDITED = %d", e)
	}
	if e := r.call(p, nrMembarrier, mbPrivate, 0); e != 0 {
		t.Errorf("PRIVATE_EXPEDITED registered = %d", e)
	}
	if e := r.call(p, nrMembarrier, mbGlobal, 0); e != 0 {
		t.Errorf("GLOBAL = %d", e)
	}
	if got := r.nu.Barriers(); len(got) != 2 || got[0] != p.Mem().Space() || got[1] != 0 {
		t.Errorf("barriers = %v, want [%d 0]: the process's space, then every CPU", got, p.Mem().Space())
	}
	if n := r.call(p, nrMembarrier, mbGetRegs, 0); n != mbRegPrivate {
		t.Errorf("GET_REGISTRATIONS = %#x, want %#x", n, mbRegPrivate)
	}
	if e := r.call(p, nrMembarrier, mbPrivate, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("flags 1 = %d, want EINVAL", e)
	}
	if e := r.call(p, nrMembarrier, 1<<7, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("PRIVATE_EXPEDITED_RSEQ = %d, want EINVAL (no rseq)", e)
	}
	kid := r.call(p, 57)
	if kid <= 0 {
		t.Fatalf("fork = %d", kid)
	}
	c := proc.ProcessOf(r.sys, int(kid))
	if n := r.call(c, nrMembarrier, mbGetRegs, 0); n != 0 {
		t.Errorf("the forked child's registrations = %#x, want none (a new address space)", n)
	}
}

func TestMembarrierOneCPU(t *testing.T) {
	defer proc.SetNumCPU(1)()
	r := newRig(t)
	p := r.spawn()
	r.call(p, nrMembarrier, mbRegPrivate, 0)
	if e := r.call(p, nrMembarrier, mbPrivate, 0); e != 0 || len(r.nu.Barriers()) != 0 {
		t.Errorf("PRIVATE_EXPEDITED on one CPU = %d with %d barriers, want 0 with none", e, len(r.nu.Barriers()))
	}
}

func TestGetMempolicy(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if e := r.call(p, nrGetMempolicy, 0, 0, 0, 0, 0); e != 0 {
		t.Errorf("get_mempolicy(NULL..) = %d, want 0 (.NET's NUMA probe)", e)
	}
	r.put(p, scratch, []byte{9, 9, 9, 9, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF})
	if e := r.call(p, nrGetMempolicy, scratch, scratch+4, 65, 0, 0); e != 0 ||
		le.Uint32(read(p, scratch, 4)) != 0 || le.Uint64(read(p, scratch+4, 8)) != 0 {
		t.Errorf("get_mempolicy(mode, mask) = %d, mode %d, mask %#x, want MPOL_DEFAULT and no nodes", e,
			le.Uint32(read(p, scratch, 4)), le.Uint64(read(p, scratch+4, 8)))
	}
	if e := r.call(p, nrGetMempolicy, 0, scratch+4, 65, 0, 4); e != 0 || le.Uint64(read(p, scratch+4, 8)) != 1 {
		t.Errorf("MPOL_F_MEMS_ALLOWED = %d, mask %#x, want node 0", e, le.Uint64(read(p, scratch+4, 8)))
	}
	if e := r.call(p, nrGetMempolicy, scratch, 0, 0, scratch, 3); e != 0 || le.Uint32(read(p, scratch, 4)) != 0 {
		t.Errorf("MPOL_F_NODE|MPOL_F_ADDR = %d, node %d, want node 0", e, le.Uint32(read(p, scratch, 4)))
	}
	for _, c := range []struct {
		args [5]uint64
		want syscall.Errno
		why  string
	}{
		{[5]uint64{scratch, 0, 0, 0, 1}, syscall.EINVAL, "MPOL_F_NODE without an interleaving policy"},
		{[5]uint64{scratch, 0, 0, 0x10, 2}, syscall.EFAULT, "MPOL_F_ADDR of an unmapped address"},
		{[5]uint64{0, scratch, 0, 0, 0}, syscall.EINVAL, "a mask with maxnode 0"},
		{[5]uint64{0, 0, 0, 0, 8}, syscall.EINVAL, "an unknown flag"},
		{[5]uint64{0, 0, 0, scratch, 0}, syscall.EINVAL, "an address without MPOL_F_ADDR"},
	} {
		a := c.args
		if e := r.call(p, nrGetMempolicy, a[0], a[1], a[2], a[3], a[4]); e != -int64(c.want) {
			t.Errorf("%s = %d, want %v", c.why, e, c.want)
		}
	}
}

// A 256 GiB PROT_NONE reservation is an area: mprotect commits a piece,
// madvise and munmap of the whole cost what is mapped, not its size.
func TestHugeReservation(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const size = 256 << 30
	start := time.Now()
	base := uint64(r.call(p, 9, 0, size, 0, 0x22|0x4000, ^uint64(0), 0)) // MAP_PRIVATE|ANONYMOUS|NORESERVE
	if int64(base) < 0 {
		t.Fatalf("mmap 256 GiB PROT_NONE = %d", int64(base))
	}
	piece := base + 100<<30
	if e := r.call(p, 10, piece, 1<<20, 3); e != 0 {
		t.Fatalf("mprotect of a 1 MiB piece = %d", e)
	}
	r.str(p, piece, "committed")
	if e := r.call(p, 28, base, size, 4); e != 0 { // MADV_DONTNEED of everything
		t.Errorf("madvise(DONTNEED) of the reservation = %d", e)
	}
	if got := string(read(p, piece, 9)); got != "\x00\x00\x00\x00\x00\x00\x00\x00\x00" {
		t.Errorf("after DONTNEED the piece reads %q, want zeros", got)
	}
	if e := r.call(p, 10, base, size, 0); e != 0 {
		t.Errorf("mprotect(PROT_NONE) of the reservation = %d", e)
	}
	if e := r.call(p, 11, base, size); e != 0 {
		t.Errorf("munmap of the reservation = %d", e)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("reserving, committing, advising and unmapping 256 GiB took %v: a walk by address", d)
	}
}

// getcpu (W44-S04) answers the nucleus's CPU of the calling thread, node 0,
// and EFAULT for a bad pointer; a CPU past the ones online is never told.
func TestGetcpu(t *testing.T) {
	defer proc.SetNumCPU(4)()
	r := newRig(t)
	p := r.spawn()
	r.nu.SetCPU(3)
	r.put(p, scratch, []byte{9, 9, 9, 9, 9, 9, 9, 9})
	if e := r.call(p, 309, scratch, scratch+4, 0); e != 0 || le.Uint32(read(p, scratch, 4)) != 3 || le.Uint32(read(p, scratch+4, 4)) != 0 {
		t.Errorf("getcpu = %d, cpu %d node %d, want cpu 3 node 0", e, le.Uint32(read(p, scratch, 4)), le.Uint32(read(p, scratch+4, 4)))
	}
	if e := r.call(p, 309, 0, 0, 0); e != 0 {
		t.Errorf("getcpu(NULL, NULL) = %d, want 0", e)
	}
	if e := r.call(p, 309, 0x10, 0, 0); e != -int64(syscall.EFAULT) {
		t.Errorf("getcpu(unmapped) = %d, want EFAULT", e)
	}
	r.nu.SetCPU(7)
	if e := r.call(p, 309, scratch, 0, 0); e != 0 || le.Uint32(read(p, scratch, 4)) != 0 {
		t.Errorf("getcpu with the nucleus past the CPUs online = cpu %d, want 0", le.Uint32(read(p, scratch, 4)))
	}
}
