package proc_test

// wshare_test.go - BUG-0047: every description of a file open for writing
// shares its contents: a second writer and a reader see writes not yet
// written back, stat says their size, a file unlinked while open stays
// gone however it is written, and a rename while open moves the contents.

import (
	"syscall"
	"testing"
)

func TestBug0047OpenFilesShareTheirContents(t *testing.T) {
	r, p := permRig(t)
	const oRDWR = 2
	big := uint64(r.call(p, 9, 0, 256<<10, 3, 0x22, ^uint64(0), 0)) // mmap: 256 KiB to write
	for i := uint64(0); i < 4; i++ {
		r.put(p, big+i*1024, []byte("block"))
	}
	open := func(path string, flags uint64) uint64 {
		fd := r.call(p, nrOpen, r.str(p, scratch, path), flags, 0o644)
		if fd < 0 {
			t.Fatalf("open %s = %d", path, fd)
		}
		return uint64(fd)
	}
	w1 := open("/tmp/db", oRDWR|oCREAT)
	if n := r.call(p, 1, w1, big, 128<<10); n != 128<<10 { // past the eager size: not written back yet
		t.Fatalf("write = %d", n)
	}
	w2 := open("/tmp/db", oRDWR)
	if n := r.call(p, 0, w2, scratch+4096, 5); n != 5 || string(read(p, scratch+4096, 5)) != "block" {
		t.Errorf("a second writer reads %q (%d), want the first one's bytes", read(p, scratch+4096, 5), n)
	}
	rd := open("/tmp/db", 0)
	if n := r.call(p, 17, rd, scratch+4096, 5, 2048); n != 5 || string(read(p, scratch+4096, 5)) != "block" { // pread
		t.Errorf("a reader reads %q (%d)", read(p, scratch+4096, 5), n)
	}
	r.call(p, nrStat, r.str(p, scratch, "/tmp/db"), scratch+256)
	if size := le.Uint64(read(p, scratch+256+48, 8)); size != 128<<10 {
		t.Errorf("stat says %d bytes, want 128 KiB", size)
	}
	if e := r.call(p, 82, r.str(p, scratch, "/tmp/db"), r.str(p, scratch+512, "/tmp/db2")); e != 0 { // rename
		t.Fatalf("rename = %d", e)
	}
	for _, fd := range []uint64{w1, w2, rd} {
		r.call(p, nrClose, fd)
	}
	if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/db"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("the old name after rename and close: stat = %d, want ENOENT", e)
	}
	r.call(p, nrStat, r.str(p, scratch, "/tmp/db2"), scratch+256)
	if size := le.Uint64(read(p, scratch+256+48, 8)); size != 128<<10 {
		t.Errorf("the new name holds %d bytes, want 128 KiB", size)
	}

	tmp := open("/tmp/gone", oRDWR|oCREAT)
	if e := r.call(p, nrUnlink, r.str(p, scratch, "/tmp/gone")); e != 0 {
		t.Fatalf("unlink = %d", e)
	}
	if n := r.call(p, 1, tmp, big, 5); n != 5 {
		t.Errorf("a write after unlink = %d", n)
	}
	if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/gone"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("a file unlinked while open came back: stat = %d", e)
	}
	if n := r.call(p, 17, tmp, scratch+4096, 5, 0); n != 5 || string(read(p, scratch+4096, 5)) != "block" {
		t.Errorf("the unlinked file reads %q (%d)", read(p, scratch+4096, 5), n)
	}
	r.call(p, nrClose, tmp)
	if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/gone"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("a file unlinked while open came back at close: stat = %d", e)
	}
}

// BUG-0188: a description opened before a writer reads, preads and fstats
// through the writer's contents while it is open (tail -f opened the file
// first, woke on IN_MODIFY and saw the old size).
func TestReaderOpenedFirstSeesWritesBUG0188(t *testing.T) {
	r, p := permRig(t)
	const oWRONLY, oTRUNC = 1, 0x200
	open := func(path string, flags uint64) uint64 {
		fd := r.call(p, nrOpen, r.str(p, scratch, path), flags, 0o644)
		if fd < 0 {
			t.Fatalf("open %s = %d", path, fd)
		}
		return uint64(fd)
	}
	r.put(p, scratch+1024, []byte("old!new data"))
	w := open("/tmp/f", oWRONLY|oCREAT)
	r.call(p, 1, w, scratch+1024, 4)
	r.call(p, nrClose, w)
	rd := open("/tmp/f", 0)
	w = open("/tmp/f", oWRONLY|oTRUNC)
	if n := r.call(p, 1, w, scratch+1028, 8); n != 8 {
		t.Fatalf("write = %d", n)
	}
	if n := r.call(p, 0, rd, scratch+4096, 64); n != 8 || string(read(p, scratch+4096, 8)) != "new data" {
		t.Errorf("the earlier reader reads %q (%d), want the writer's bytes", read(p, scratch+4096, int(max(n, 0))), n)
	}
	if n := r.call(p, 17, rd, scratch+4096, 3, 4); n != 3 || string(read(p, scratch+4096, 3)) != "dat" {
		t.Errorf("its pread reads %q (%d)", read(p, scratch+4096, int(max(n, 0))), n)
	}
	r.call(p, 5, rd, scratch+256) // fstat
	if size := le.Uint64(read(p, scratch+256+48, 8)); size != 8 {
		t.Errorf("its fstat says %d bytes, want 8", size)
	}
	r.call(p, nrClose, w)
	r.call(p, nrClose, rd)
}

// BUG-0188 across a rename: the earlier reader follows its file, not its
// old name, and never reads another file given that name.
func TestReaderOpenedFirstFollowsItsFileBUG0188(t *testing.T) {
	r, p := permRig(t)
	const oWRONLY, oAPPEND = 1, 0x400
	open := func(path string, flags uint64) uint64 {
		fd := r.call(p, nrOpen, r.str(p, scratch, path), flags, 0o644)
		if fd < 0 {
			t.Fatalf("open %s = %d", path, fd)
		}
		return uint64(fd)
	}
	r.put(p, scratch+1024, []byte("x\ny\nzz"))
	w := open("/tmp/a", oWRONLY|oCREAT)
	r.call(p, 1, w, scratch+1024, 2)
	r.call(p, nrClose, w)
	rd := open("/tmp/a", 0)
	if n := r.call(p, 0, rd, scratch+4096, 64); n != 2 {
		t.Fatalf("first read = %d", n)
	}
	if e := r.call(p, 82, r.str(p, scratch, "/tmp/a"), r.str(p, scratch+512, "/tmp/b")); e != 0 {
		t.Fatalf("rename = %d", e)
	}
	other := open("/tmp/a", oWRONLY|oCREAT) // another file with the old name
	r.call(p, 1, other, scratch+1028, 2)
	w = open("/tmp/b", oWRONLY|oAPPEND)
	r.call(p, 1, w, scratch+1026, 2)
	if n := r.call(p, 0, rd, scratch+4096, 64); n != 2 || string(read(p, scratch+4096, 2)) != "y\n" {
		t.Errorf("after mv and an append, the reader reads %q (%d), want \"y\n\"", read(p, scratch+4096, int(max(n, 0))), n)
	}
	for _, fd := range []uint64{w, other, rd} {
		r.call(p, nrClose, fd)
	}
}
