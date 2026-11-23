// stattime_test.go - BUG-0092: stat and statx report a time's nanoseconds,
// before 1970 too (Node's test-fs-stat-date sets times to the millisecond).
package proc_test

import (
	"testing"
)

func TestStatNanosecondsBug0092(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.create(p, "/tmp/f", 0o644)
	for _, c := range []struct{ sec, nsec int64 }{
		{1713037251, 360_000_000},
		{-1, 999_000_000},  // -1 ms: a timespec rounds the seconds down
		{-41, 309_000_000}, // -40.691 s
	} {
		ts := make([]byte, 32)
		for i := 0; i < 2; i++ {
			le.PutUint64(ts[16*i:], uint64(c.sec))
			le.PutUint64(ts[16*i+8:], uint64(c.nsec))
		}
		r.put(p, scratch+0x600, ts)
		if e := r.call(p, 280, uint64(atFDCWD), r.str(p, scratch, "/tmp/f"), scratch+0x600, 0); e != 0 {
			t.Fatalf("utimensat(%d.%09d) = %d", c.sec, c.nsec, e)
		}
		if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/f"), scratch+0x800); e != 0 {
			t.Fatalf("stat = %d", e)
		}
		st := read(p, scratch+0x800, 144)
		for _, off := range []int{72, 88} { // st_atim, st_mtim
			if s, n := int64(le.Uint64(st[off:])), int64(le.Uint64(st[off+8:])); s != c.sec || n != c.nsec {
				t.Errorf("stat at %d: %d.%09d, want %d.%09d", off, s, n, c.sec, c.nsec)
			}
		}
		if e := r.call(p, 332, uint64(atFDCWD), r.str(p, scratch, "/tmp/f"), 0, 0x7ff, scratch+0xa00); e != 0 { // statx
			t.Fatalf("statx = %d", e)
		}
		x := read(p, scratch+0xa00, 256)
		if dev := le.Uint64(st[0:]); dev == 0 || le.Uint32(x[136:])<<8|le.Uint32(x[140:]) != uint32(dev) {
			t.Errorf("statx dev %d:%d, want st_dev %d (Node's fs.cp and realpath compare dev and ino)", le.Uint32(x[136:]), le.Uint32(x[140:]), dev)
		}
		if s, n := int64(le.Uint64(x[112:])), int64(le.Uint32(x[120:])); s != c.sec || n != c.nsec { // stx_mtime
			t.Errorf("statx mtime: %d.%09d, want %d.%09d", s, n, c.sec, c.nsec)
		}
	}
}
