package proc_test

// mapshared_test.go - writable MAP_SHARED mappings of regular files
// (W43-S01, BUG-0150: Go's linker writes its output through one): the
// mapping and the descriptor see each other's bytes at once, msync and the
// last unmap write them back to the file, the mapping outlives its
// descriptor, and a read-only descriptor is refused as on Linux.

import (
	"io/fs"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	oRDWRCreat               = 2 | 0x40
	nrPread, nrPwrite, nrMsy = 17, 18, 26
)

func TestBUG0150MapSharedFile(t *testing.T) {
	r, v := vfsRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/out"), oRDWRCreat, 0o644))
	if int64(fd) < 0 {
		t.Fatalf("open = %d", int64(fd))
	}
	if e := r.call(p, 77, fd, 3*4096); e != 0 { // ftruncate, as the linker does
		t.Fatalf("ftruncate = %d", e)
	}
	va := uint64(r.call(p, 9, 0, 3*4096, protRW, mapSharedF, fd, 0))
	if int64(va) < 0 {
		t.Fatalf("writable MAP_SHARED of a read-write descriptor = %d", int64(va))
	}
	// A store through the mapping is what pread sees.
	if p.Mem().FaultIn(va+4096, true) != proc.FaultResume {
		t.Fatal("a write fault in the shared mapping was not resumed")
	}
	if err := p.Mem().CopyOut(va+4096, []byte("linked")); err != nil {
		t.Fatal(err)
	}
	if n := r.call(p, nrPread, fd, scratch+1024, 6, 4096); n != 6 || string(read(p, scratch+1024, 6)) != "linked" {
		t.Errorf("pread after a store = %d %q", n, read(p, scratch+1024, 6))
	}
	// A pwrite is what the mapping sees.
	r.call(p, nrPwrite, fd, r.str(p, scratch+2048, "header"), 6, 0)
	if got := string(read(p, va, 6)); got != "header" {
		t.Errorf("the mapping after pwrite = %q", got)
	}
	// msync writes the mapped bytes back while still mapped.
	if e := r.call(p, nrMsy, va, 3*4096, 4); e != 0 { // MS_SYNC
		t.Fatalf("msync = %d", e)
	}
	if b, err := fs.ReadFile(v, "tmp/out"); err != nil || len(b) != 3*4096 || string(b[4096:4102]) != "linked" || string(b[:6]) != "header" {
		t.Errorf("the file after msync: %d bytes, %v", len(b), err)
	}
	// The mapping outlives its descriptor; the last unmap writes back.
	r.call(p, 3, fd)
	p.Mem().FaultIn(va+2*4096, true)
	if err := p.Mem().CopyOut(va+2*4096, []byte("tail")); err != nil {
		t.Fatal(err)
	}
	if e := r.call(p, 11, va, 3*4096); e != 0 {
		t.Fatalf("munmap = %d", e)
	}
	b, err := fs.ReadFile(v, "tmp/out")
	if err != nil || len(b) != 3*4096 || string(b[2*4096:2*4096+4]) != "tail" || string(b[4096:4102]) != "linked" {
		t.Errorf("the file after the last unmap: %d bytes, %v", len(b), err)
	}
	// A second open reads the file again, the object gone.
	fd2 := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/out"), 0))
	if n := r.call(p, nrPread, fd2, scratch+1024, 4, 2*4096); n != 4 || string(read(p, scratch+1024, 4)) != "tail" {
		t.Errorf("pread after the unmap = %d %q", n, read(p, scratch+1024, 4))
	}
	// A read-only descriptor cannot be mapped shared for writing.
	if e := r.call(p, 9, 0, 4096, protRW, mapSharedF, fd2, 0); e != -int64(syscall.EACCES) {
		t.Errorf("writable MAP_SHARED of a read-only descriptor = %d, want EACCES", e)
	}
}

// Two mappings of one file share their bytes, and the file stays mapped
// while either is there.
func TestBUG0150MapSharedTwice(t *testing.T) {
	r, v := vfsRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/two"), oRDWRCreat, 0o644))
	r.call(p, 77, fd, 4096)
	a := uint64(r.call(p, 9, 0, 4096, protRW, mapSharedF, fd, 0))
	b := uint64(r.call(p, 9, 0, 4096, protRW, mapSharedF, fd, 0))
	r.call(p, 3, fd)
	p.Mem().FaultIn(a, true)
	p.Mem().CopyOut(a, []byte("same"))
	if got := string(read(p, b, 4)); got != "same" {
		t.Errorf("the second mapping reads %q", got)
	}
	r.call(p, 11, a, 4096)
	p.Mem().FaultIn(b, true)
	p.Mem().CopyOut(b+4, []byte("!"))
	r.call(p, 11, b, 4096)
	if got, _ := fs.ReadFile(v, "tmp/two"); len(got) != 4096 || string(got[:5]) != "same!" {
		t.Errorf("the file = %q...", got[:min(len(got), 8)])
	}
}

// W45-S03: /proc/<pid>/maps names a shared file mapping by its path, as
// HotSpot's System.map wants for its hsperfdata file (it showed "/").
func TestMapSharedFileNamedInMaps(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/hsperf"), oRDWRCreat, 0o644))
	r.call(p, 77, fd, 4096)
	va := uint64(r.call(p, 9, 0, 4096, protRW, mapSharedF, fd, 0))
	r.call(p, 3, fd)
	s, ok := r.sys.Process(p.PID)
	s.Full()
	if !ok {
		t.Fatal("no snapshot")
	}
	for _, m := range s.Maps {
		if m.Start == va {
			if m.Name != "/tmp/hsperf" || m.Perms[3] != 's' {
				t.Errorf("the mapping is %q %q, want /tmp/hsperf shared", m.Name, m.Perms)
			}
			return
		}
	}
	t.Fatal("the mapping is not in maps")
}
