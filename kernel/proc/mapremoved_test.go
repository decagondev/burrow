package proc_test

// mapremoved_test.go - BUG-0199: a removed file mapped shared, written
// through the mapping, unmapped and mapped again shows the bytes written,
// as Linux's does. The .NET SDK makes its apphost in such a file in /tmp
// (System.IO.MemoryMappedFiles without memfd) and searched zeros.

import (
	"bytes"
	"io/fs"
	"testing"

	"burrow/kernel/proc"
)

const oExcl = 0x80

func TestBUG0199MapSharedRemovedFile(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/mmf"), oRDWRCreat|oExcl, 0o666))
	if int64(fd) < 0 {
		t.Fatalf("open = %d", int64(fd))
	}
	if e := r.call(p, nrUnlink, r.str(p, scratch, "/tmp/mmf")); e != 0 {
		t.Fatalf("unlink = %d", e)
	}
	const size = 78224 // the apphost's: its last page is partial
	if e := r.call(p, 77, fd, size); e != 0 {
		t.Fatalf("ftruncate = %d", e)
	}
	want := make([]byte, size)
	for i := range want {
		want[i] = byte(i*7 + i/4096)
	}
	va := uint64(r.call(p, 9, 0, size, protRW, mapSharedF, fd, 0))
	if int64(va) < 0 {
		t.Fatalf("mmap = %d", int64(va))
	}
	if e := r.call(p, 28, va, size, 10); e != 0 { // madvise MADV_DONTFORK, as .NET's
		t.Fatalf("madvise = %d", e)
	}
	if err := p.Mem().CopyOut(va, want); err != nil { // as pread into the mapping
		t.Fatal(err)
	}
	if e := r.call(p, nrMsy, va, size, 4|2); e != 0 { // MS_SYNC|MS_INVALIDATE
		t.Fatalf("msync = %d", e)
	}
	if e := r.call(p, 11, va, size); e != 0 {
		t.Fatalf("munmap = %d", e)
	}
	vb := uint64(r.call(p, 9, 0, size, protRW, mapSharedF, fd, 0))
	if int64(vb) < 0 {
		t.Fatalf("second mmap = %d", int64(vb))
	}
	if e := r.call(p, 28, vb, size, 10); e != 0 {
		t.Fatalf("madvise = %d", e)
	}
	got := make([]byte, size)
	if err := p.Mem().CopyIn(vb, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		i := 0
		for i < size && got[i] == want[i] {
			i++
		}
		t.Fatalf("the second mapping differs from byte %d (page %d)", i, i/4096)
	}
	if n := r.call(p, nrPread, fd, scratch, 64, 74592); n != 64 || !bytes.Equal(read(p, scratch, 64), want[74592:74656]) {
		t.Errorf("pread at the last page = %d", n)
	}
}

// mprotect and mremap split areas the same way: an untouched shared file
// mapping changed by either still writes through to the file.
func TestBUG0199ReprotectSharedFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(r *rig, p *proc.Process, va uint64) uint64
	}{
		{"mprotect", func(r *rig, p *proc.Process, va uint64) uint64 {
			if e := r.call(p, 10, va, 2*4096, protRW); e != 0 {
				t.Fatalf("mprotect = %d", e)
			}
			return va
		}},
		{"mremap", func(r *rig, p *proc.Process, va uint64) uint64 {
			nva := uint64(r.call(p, 25, va, 2*4096, 2*4096, 1|2, va+64*4096)) // MREMAP_MAYMOVE|FIXED
			if int64(nva) < 0 {
				t.Fatalf("mremap = %d", int64(nva))
			}
			return nva
		}},
	} {
		r, v := vfsRig(t)
		p := r.spawn()
		fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/"+tc.name), oRDWRCreat, 0o644))
		r.call(p, 77, fd, 2*4096)
		va := tc.call(r, p, uint64(r.call(p, 9, 0, 2*4096, protRW, mapSharedF, fd, 0)))
		if err := p.Mem().CopyOut(va+4096, []byte(tc.name)); err != nil {
			t.Fatal(err)
		}
		r.call(p, 11, va, 2*4096)
		if b, err := fs.ReadFile(v, "tmp/"+tc.name); err != nil || string(b[4096:4096+len(tc.name)]) != tc.name {
			t.Errorf("%s: the file after unmap lacks the bytes written (%v)", tc.name, err)
		}
	}
}
