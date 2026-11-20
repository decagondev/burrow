package proc_test

// dirpos_test.go - BUG-0045: a directory descriptor has a position:
// lseek to 0 lists it again (rewinddir; CPython's listdir(fd) rewinds and
// scandir(fd) reads a dup), d_off can be sought back to, and d_ino is the
// inode number stat gives.

import (
	"testing"

	"burrow/kernel/proc"
)

// dirents lists one getdents64 call's names with their d_ino and d_off.
func (r *rig) dirents(t *testing.T, p *proc.Process, fd uint64) map[string][2]uint64 {
	t.Helper()
	buf := uint64(scratch + 8192)
	n := r.call(p, 217, fd, buf, 4096)
	if n < 0 {
		t.Fatalf("getdents64 = %d", n)
	}
	b := read(p, buf, int(n))
	out := map[string][2]uint64{}
	for i := 0; i < len(b); {
		rec := int(le.Uint16(b[i+16:]))
		name := string(b[i+19 : i+rec])
		for len(name) > 0 && name[len(name)-1] == 0 {
			name = name[:len(name)-1]
		}
		out[name] = [2]uint64{le.Uint64(b[i:]), le.Uint64(b[i+8:])}
		i += rec
	}
	return out
}

func TestBug0045DirectoryPosition(t *testing.T) {
	r, p := permRig(t)
	if e := r.call(p, 83, r.str(p, scratch, "/tmp/d"), 0o755); e != 0 { // mkdir
		t.Fatalf("mkdir = %d", e)
	}
	r.create(p, "/tmp/d/a", 0o644)
	r.create(p, "/tmp/d/b", 0o644)
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/d"), 0o200000, 0)) // O_DIRECTORY
	first := r.dirents(t, p, fd)
	if len(first) != 4 {
		t.Fatalf("first listing %v, want ., .., a, b", first)
	}
	if again := r.dirents(t, p, fd); len(again) != 0 {
		t.Errorf("a second getdents64 at the end lists %v", again)
	}
	if pos := r.call(p, 8, fd, 0, 0); pos != 0 { // lseek(fd, 0, SEEK_SET): rewinddir
		t.Fatalf("lseek of a directory to 0 = %d", pos)
	}
	if again := r.dirents(t, p, fd); len(again) != 4 {
		t.Errorf("after rewinding: %v, want all four", again)
	}
	r.call(p, 8, fd, first["b"][1]-1, 0) // back to b's own position
	if again := r.dirents(t, p, fd); len(again) != 1 || again["b"] == [2]uint64{} {
		t.Errorf("after seeking to b: %v", again)
	}
	r.call(p, nrStat, r.str(p, scratch, "/tmp/d/a"), scratch+256)
	if ino := le.Uint64(read(p, scratch+256+8, 8)); ino != first["a"][0] {
		t.Errorf("d_ino of a = %d, stat's st_ino = %d", first["a"][0], ino)
	}
}

// TestBug0046NamesAreBytes: a name that is not UTF-8 can be made, found
// and listed on /tmp (memfs), as on Linux (CPython test_os Pep383Tests).
func TestBug0046NamesAreBytes(t *testing.T) {
	r, p := permRig(t)
	if e := r.call(p, 83, r.str(p, scratch, "/tmp/d\xff"), 0o755); e != 0 {
		t.Fatalf("mkdir of a name with byte 0xff = %d", e)
	}
	r.create(p, "/tmp/d\xff/f\xfe", 0o644)
	if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/d\xff/f\xfe"), scratch+256); e != 0 {
		t.Errorf("stat = %d", e)
	}
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/d\xff"), 0o200000, 0))
	if ents := r.dirents(t, p, fd); ents["f\xfe"] == [2]uint64{} {
		t.Errorf("listing: %v", ents)
	}
}
