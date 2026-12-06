package proc_test

import (
	"bytes"
	"testing"
)

// BUG-0154: one read(2) of a 3 MiB file returns all 3 MiB, as Linux's, not
// the kernel's 1 MiB piece; pread64 the same at an offset; a read past the
// end is short only by what the file lacks. HotSpot's CDS heap region.
func TestBUG0154ReadOfALargeFileIsWhole(t *testing.T) {
	r, _ := vfsRig(t) // a writable /tmp
	p := r.spawn()
	const size = 3 << 20
	buf := uint64(r.call(p, 9, 0, size+4096, 3, 0x22, ^uint64(0), 0)) // MAP_PRIVATE|MAP_ANONYMOUS
	if int64(buf) < 0 {
		t.Fatalf("mmap = %d", int64(buf))
	}
	want := make([]byte, size)
	for i := range want {
		want[i] = byte(i * 7 >> 3)
	}
	if err := p.Mem().CopyOut(buf, want); err != nil {
		t.Fatal(err)
	}
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/tmp/big"), 0o102, 0o644)) // O_RDWR|O_CREAT
	if int64(fd) < 0 {
		t.Fatalf("open = %d", int64(fd))
	}
	for done := uint64(0); done < size; {
		n := r.call(p, 1, fd, buf+done, size-done) // writes may be short: maxIO
		if n <= 0 {
			t.Fatalf("write = %d", n)
		}
		done += uint64(n)
	}
	if e := r.call(p, 8, fd, 0, 0); e != 0 { // lseek to 0
		t.Fatalf("lseek = %d", e)
	}
	if err := p.Mem().CopyOut(buf, make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if n := r.call(p, 0, fd, buf, size+4096); n != size {
		t.Fatalf("read of the 3 MiB file = %d, want %d", n, size)
	}
	if got := read(p, buf, size); !bytes.Equal(got, want) {
		t.Error("the read's bytes differ from what was written")
	}
	if n := r.call(p, 17, fd, buf, size, 1<<20); n != size-1<<20 {
		t.Errorf("pread of 3 MiB at 1 MiB = %d, want %d", n, size-1<<20)
	}
	if got := read(p, buf, 16); !bytes.Equal(got, want[1<<20:1<<20+16]) {
		t.Error("pread's bytes differ")
	}
}
