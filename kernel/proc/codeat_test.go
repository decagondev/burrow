package proc_test

// codeat_test.go - the line about a process a fault killed names the file
// its code was mapped from and the offset there (W53-S06), as Linux's
// segfault line: mpv died in a container with an address alone.

import (
	"testing"

	"burrow/kernel/proc"
)

func TestCodeAtNamesTheMappedFile(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/libx.so"), oRDWRCreat, 0o644))
	r.call(p, 77, fd, 8192)
	const protRead, mapPrivate = 1, 2
	va := uint64(r.call(p, 9, 0, 4096, protRead, mapPrivate, fd, 4096))
	if got := proc.CodeAt(p.Mem(), va+0x23); got != ", in libx.so at 0x1023" {
		t.Errorf("CodeAt = %q", got)
	}
	if got := proc.CodeAt(p.Mem(), 0x10); got != "" {
		t.Errorf("CodeAt of nothing = %q", got)
	}
}
