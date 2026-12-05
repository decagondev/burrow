package proc_test

// madvise_test.go - W44-S03: madvise as Linux answers it: unknown advice
// refused, holes ENOMEM, populate, DONTFORK and WIPEONFORK at fork,
// DONTDUMP kept for core dumps.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const nrMadvise = 28

func TestMadviseAdvice(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	buf := uint64(r.call(p, 9, 0, 4*4096, 3, 0x22, ^uint64(0), 0))
	for _, c := range []struct {
		va, n, advice uint64
		want          int64
		why           string
	}{
		{0, 0, 23, 0, "HotSpot's probe: POPULATE_WRITE of nothing"},
		{0, 0, 99, -int64(syscall.EINVAL), "an unknown advice"},
		{buf + 1, 4096, 4, -int64(syscall.EINVAL), "an unaligned start"},
		{buf, 4096, 14, 0, "MADV_HUGEPAGE, taken"},
		{buf, 4096, 12, 0, "MADV_MERGEABLE, taken"},
		{buf, 8 * 4096, 4, -int64(syscall.ENOMEM), "DONTNEED over a hole"},
		{buf, 4 * 4096, 23, 0, "POPULATE_WRITE"},
	} {
		if e := r.call(p, nrMadvise, c.va, c.n, c.advice); e != c.want {
			t.Errorf("%s: madvise = %d, want %d", c.why, e, c.want)
		}
	}
	if !p.Mem().Mapped(buf, 4*4096) || len(p.Mem().Pages()) == 0 {
		t.Errorf("POPULATE_WRITE left no pages")
	}
	ro := uint64(r.call(p, 9, 0, 4096, 1, 0x22, ^uint64(0), 0))
	if e := r.call(p, nrMadvise, ro, 4096, 23); e != -int64(syscall.EFAULT) {
		t.Errorf("POPULATE_WRITE of a read-only page = %d, want EFAULT", e)
	}
	if e := r.call(p, nrMadvise, buf, 4096, 16); e != 0 || !p.Mem().DumpSkipped(buf) || p.Mem().DumpSkipped(buf+4096) {
		t.Errorf("DONTDUMP of one page = %d, skipped %v %v, want that page alone", e, p.Mem().DumpSkipped(buf), p.Mem().DumpSkipped(buf+4096))
	}
	r.call(p, nrMadvise, buf, 4096, 17)
	if p.Mem().DumpSkipped(buf) {
		t.Errorf("DODUMP left the page skipped")
	}
}

// A DONTFORK area is absent in the child, a WIPEONFORK one there and zero,
// the rest shared as before.
func TestMadviseFork(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	keep := uint64(r.call(p, 9, 0, 4096, 3, 0x22, ^uint64(0), 0))
	gone := uint64(r.call(p, 9, 0, 4096, 3, 0x22, ^uint64(0), 0))
	wipe := uint64(r.call(p, 9, 0, 4096, 3, 0x22, ^uint64(0), 0))
	for _, va := range []uint64{keep, gone, wipe} {
		r.str(p, va, "parent")
	}
	if e := r.call(p, nrMadvise, gone, 4096, 10); e != 0 {
		t.Fatalf("DONTFORK = %d", e)
	}
	if e := r.call(p, nrMadvise, wipe, 4096, 18); e != 0 {
		t.Fatalf("WIPEONFORK = %d", e)
	}
	kid := r.call(p, 57)
	if kid <= 0 {
		t.Fatalf("fork = %d", kid)
	}
	c := proc.ProcessOf(r.sys, int(kid))
	if got := string(read(c, keep, 6)); got != "parent" {
		t.Errorf("the child's ordinary page reads %q", got)
	}
	if c.Mem().Mapped(gone, 4096) {
		t.Errorf("the DONTFORK area is in the child")
	}
	if !c.Mem().Mapped(wipe, 4096) || string(read(c, wipe, 6)) != "\x00\x00\x00\x00\x00\x00" {
		t.Errorf("the WIPEONFORK area in the child: mapped %v, reads %q, want zeros", c.Mem().Mapped(wipe, 4096), read(c, wipe, 6))
	}
	if got := string(read(p, wipe, 6)); got != "parent" {
		t.Errorf("the parent's WIPEONFORK page reads %q", got)
	}
}
