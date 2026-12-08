// devstdin_test.go - BUG-0086: what Node's own tests found missing around
// pipes: /dev/stdin and /dev/fd (links into /proc/self/fd) reaching a pipe,
// read(2) of a directory, and a writev of more than one write takes.
package proc_test

import (
	"bytes"
	"syscall"
	"testing"

	"burrow/kernel/fs/devfs"
	"burrow/kernel/procfs"
)

func TestDevStdinReachesAPipeBug0086(t *testing.T) {
	r, v := vfsRig(t)
	dev := devfs.New()
	dev.Link("stdin", "/proc/self/fd/0")
	dev.Link("fd", "/proc/self/fd")
	v.Mount("dev", dev, "devfs")
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	p := r.spawn()
	if r.call(p, 293, scratch+1024, 0) != 0 { // pipe2: fds 3 and 4
		t.Fatal("pipe2")
	}
	if e := r.call(p, 33, 3, 0); e != 0 { // dup2(3, 0): the pipe is stdin
		t.Fatalf("dup2 = %d", e)
	}
	if got, e := r.readlink(p, "/dev/stdin"); e < 0 || got != "/proc/self/fd/0" {
		t.Errorf("readlink /dev/stdin = %q, %d", got, e)
	}
	in := r.call(p, nrOpen, r.str(p, scratch, "/dev/stdin"), 0)
	out := r.call(p, nrOpen, r.str(p, scratch, "/dev/fd/4"), oWRONLY)
	if in < 0 || out < 0 {
		t.Fatalf("open /dev/stdin = %d, /dev/fd/4 = %d (want the pipe's ends)", in, out)
	}
	if n := r.call(p, 1, uint64(out), r.str(p, scratch, "hi"), 2); n != 2 {
		t.Fatalf("write = %d", n)
	}
	if n := r.call(p, 0, uint64(in), scratch+256, 16); n != 2 || string(read(p, scratch+256, 2)) != "hi" {
		t.Errorf("read /dev/stdin = %d", n)
	}
	for _, c := range []struct {
		nr   uint64
		path string
		want uint32
	}{
		{nrStat, "/dev/stdin", syscall.S_IFIFO}, // Node's realpath: stat says what the link reaches
		{nrStat, "/proc/self/fd/3", syscall.S_IFIFO},
		{6, "/dev/stdin", syscall.S_IFLNK}, // lstat: the link itself
	} {
		if e := r.call(p, c.nr, r.str(p, scratch, c.path), scratch+512); e != 0 {
			t.Errorf("stat %d of %s = %d", c.nr, c.path, e)
			continue
		}
		if m := le.Uint32(read(p, scratch+512+24, 4)) & syscall.S_IFMT; m != c.want {
			t.Errorf("stat %d of %s: type %#o, want %#o", c.nr, c.path, m, c.want)
		}
	}
	if e := r.call(p, nrOpen, r.str(p, scratch, "/dev/stdin"), 0o400000); e != -int64(syscall.ELOOP) { // O_NOFOLLOW
		t.Errorf("open /dev/stdin O_NOFOLLOW = %d, want ELOOP", e)
	}
}

func TestReadOfADirectoryBug0086(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	d := r.call(p, nrOpen, r.str(p, scratch, "/etc"), 0o200000) // O_DIRECTORY
	if d < 0 {
		t.Fatalf("open /etc = %d", d)
	}
	if n := r.call(p, 0, uint64(d), scratch+256, 16); n != -int64(syscall.EISDIR) {
		t.Errorf("read of a directory = %d, want EISDIR", n)
	}
}

// A writev of more than a write moves (1 MiB) is not refused (BUG-0086);
// to a regular file it writes the whole count in pieces, in order, as
// Linux's does (W45-S04, writefull.go).
func TestBigWritevIsWholeBug0086(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	f := r.call(p, nrOpen, r.str(p, scratch+0x1F0000, "/tmp/big"), 2|oCREAT, 0o644) // O_RDWR
	const half = 768 << 10
	r.put(p, scratch, bytes.Repeat([]byte{'a'}, half))
	r.put(p, scratch+0x100000, bytes.Repeat([]byte{'b'}, half))
	iov := make([]byte, 32)
	le.PutUint64(iov[0:], scratch)
	le.PutUint64(iov[8:], half)
	le.PutUint64(iov[16:], scratch+0x100000)
	le.PutUint64(iov[24:], half)
	r.put(p, scratch+0x200000, iov)
	if n := r.call(p, 20, uint64(f), scratch+0x200000, 2); n != 2*half { // writev
		t.Fatalf("writev of 1.5 MiB = %d, want all of it", n)
	}
	for _, c := range []struct {
		off  int64
		want byte
	}{{0, 'a'}, {half - 1, 'a'}, {half, 'b'}, {1 << 20, 'b'}, {2*half - 1, 'b'}} {
		if n := r.call(p, 17, uint64(f), scratch+0x210000, 1, uint64(c.off)); n != 1 || read(p, scratch+0x210000, 1)[0] != c.want {
			t.Errorf("byte %d = %q, want %q", c.off, read(p, scratch+0x210000, 1), c.want)
		}
	}
}
