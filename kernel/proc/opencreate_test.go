package proc_test

// opencreate_test.go - BUG-0172: an O_CREAT open whose lookup saw no file
// must not truncate one another opener made meanwhile. OpenJDK's
// AtomicAppend opens one new file with O_CREAT|O_APPEND from ten threads,
// each appending 1,000 bytes; under load some saw "not there", found the
// file open and written, and emptied it (9,807 of 10,000 bytes).

import (
	"io"
	"testing"

	"burrow/kernel/proc"
)

func TestCreateDoesNotTruncateBug0172(t *testing.T) {
	r, _ := vfsRig(t) // /tmp is writable memfs
	p := r.spawn()
	const createAppend = 0o100 | 0o2000 | 1 // O_CREAT|O_APPEND|O_WRONLY
	write := func(f any, s string) {
		if _, err := f.(io.Writer).Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	a, err := proc.OpenWritable(p, "tmp/foo", false, createAppend) // makes it
	if err != nil {
		t.Fatal(err)
	}
	write(a, "abc")
	b, err := proc.OpenWritable(p, "tmp/foo", false, createAppend) // its lookup saw no file
	if err != nil {
		t.Fatal(err)
	}
	write(b, "de")
	a.Close()
	b.Close()
	c, err := proc.OpenWritable(p, "tmp/foo", false, createAppend) // the same, after the last close
	if err != nil {
		t.Fatal(err)
	}
	write(c, "f")
	c.Close()
	if got := r.cat(p, "/tmp/foo"); got != "abcdef" {
		t.Errorf("tmp/foo = %q, want \"abcdef\": a create emptied it", got)
	}
}
