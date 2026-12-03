package proc_test

// splice_test.go - W41-S10: splice answers EINVAL once its descriptors are
// open the right way round (Go's io.Copy then copies itself), EBADF for a
// closed one or the wrong direction, 0 for no bytes; it never moves data.

import (
	"syscall"
	"testing"
)

func TestSpliceAnswersLikeUnspliceableFiles(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if e := r.call(p, 22, scratch); e != 0 { // pipe: fds 3 (read), 4 (write)
		t.Fatalf("pipe = %d", e)
	}
	const nrSplice = 275
	cases := []struct {
		in, out, n, flags uint64
		want              int64
	}{
		{3, 4, 4096, 0, -int64(syscall.EINVAL)},
		{3, 4, 4096, 2, -int64(syscall.EINVAL)}, // SPLICE_F_NONBLOCK
		{3, 4, 0, 0, 0},
		{4, 3, 4096, 0, -int64(syscall.EBADF)}, // the read end written, the write end read
		{9, 4, 4096, 0, -int64(syscall.EBADF)},
		{3, 4, 4096, 0x100, -int64(syscall.EINVAL)},
	}
	for _, c := range cases {
		if got := r.call(p, nrSplice, c.in, 0, c.out, 0, c.n, c.flags); got != c.want {
			t.Errorf("splice(%d, %d, %d, %#x) = %d, want %d", c.in, c.out, c.n, c.flags, got, c.want)
		}
	}
}
