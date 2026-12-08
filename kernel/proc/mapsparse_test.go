package proc_test

// mapsparse_test.go - a sparse file mapped shared (mapshared.go, W45-S04:
// OpenJDK's FileChannel/Size maps 10 bytes at 4 GiB of a 10-byte file):
// its hole takes no frames, and the write-back writes the mapped pages,
// not the hole, with what a shrink cleared still zero.

import (
	"io/fs"
	"testing"

	"burrow/kernel/proc"
)

func TestMapSharedSparseFile(t *testing.T) {
	r, v := vfsRig(t)
	p := r.spawn()
	const size = 64 << 20
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/sparse"), oRDWRCreat, 0o644))
	r.call(p, nrPwrite, fd, r.str(p, scratch, "0123456789"), 10, 0)
	if e := r.call(p, 77, fd, size); e != 0 { // ftruncate
		t.Fatalf("ftruncate = %d", e)
	}
	before := r.nu.FramesInUse()
	va := uint64(r.call(p, 9, 0, 4096, protRW, mapSharedF, fd, size-4096))
	if int64(va) < 0 {
		t.Fatalf("mmap at the end = %d", int64(va))
	}
	if used := r.nu.FramesInUse() - before; used > 8 {
		t.Errorf("mapping a %d-byte sparse file took %d frames", size, used)
	}
	if p.Mem().FaultIn(va, true) != proc.FaultResume {
		t.Fatal("a write fault in the shared mapping was not resumed")
	}
	if err := p.Mem().CopyOut(va+4090, []byte("end")); err != nil {
		t.Fatal(err)
	}
	r.call(p, 77, fd, 5)    // shrink: bytes 5.. go
	r.call(p, 77, fd, size) // and grow again: they read as zero
	if err := p.Mem().CopyOut(va+4090, []byte("end")); err != nil {
		t.Fatal(err)
	}
	r.call(p, 11, va, 4096) // munmap: the write-back
	r.call(p, 3, fd)
	b, err := fs.ReadFile(v, "tmp/sparse")
	if err != nil || len(b) != size {
		t.Fatalf("the file after the unmap: %d bytes, %v", len(b), err)
	}
	if string(b[:5]) != "01234" || b[5] != 0 || b[9] != 0 || string(b[size-6:size-3]) != "end" {
		t.Errorf("the file after the unmap: %q ... %q", b[:10], b[size-6:size-3])
	}
}
