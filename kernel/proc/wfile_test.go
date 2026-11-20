package proc

// wfile_test.go - when an open file's writes go back to the file system
// (W24-S03): every change while it is small, by doublings once it is big,
// and all of it at the last close and at fsync.

import (
	"bytes"
	"io/fs"
	"syscall"
	"testing"
	"testing/fstest"

	"burrow/kernel/vfs"
)

// countFS is a WritableFS that counts whole-file write-backs.
type countFS struct {
	fstest.MapFS
	writes int
}

func (c *countFS) WriteFile(name string, data []byte) error {
	c.writes++
	c.MapFS[name] = &fstest.MapFile{Data: data, Mode: 0o644}
	return nil
}
func (c *countFS) WriteFileAs(name string, data []byte, _ vfs.NewFile) error {
	return c.WriteFile(name, data)
}
func (c *countFS) MkdirAs(string, vfs.NewFile) error { return fs.ErrPermission }
func (c *countFS) Remove(name string) error          { delete(c.MapFS, name); return nil }

func TestWfileSmallFileWrittenAtEveryChange(t *testing.T) {
	c := &countFS{MapFS: fstest.MapFS{}}
	w := newWfile(c, "f", nil)
	for i := 0; i < 3; i++ {
		w.Write([]byte("abc"))
		if got := string(c.MapFS["f"].Data); got != string(bytes.Repeat([]byte("abc"), i+1)) {
			t.Fatalf("after write %d the file holds %q", i, got)
		}
	}
}

func TestWfileBigFileWrittenBackByDoublings(t *testing.T) {
	c := &countFS{MapFS: fstest.MapFS{}}
	w := newWfile(c, "f", nil)
	chunk := bytes.Repeat([]byte{7}, 1024)
	const total = 1 << 20
	for n := 0; n < total; n += len(chunk) {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if c.writes > 64+8 { // 64 while small, then one per doubling
		t.Fatalf("%d write-backs for 1 MiB in 1 KiB writes", c.writes)
	}
	w.Sync()
	if len(c.MapFS["f"].Data) != total {
		t.Fatalf("fsync left %d bytes, want %d", len(c.MapFS["f"].Data), total)
	}
	before := c.writes
	w.Sync()
	if c.writes != before {
		t.Fatal("a second fsync with nothing new wrote again")
	}
	w.WriteAt([]byte{9}, 5)
	w.Close()
	if c.MapFS["f"].Data[5] != 9 {
		t.Fatal("close did not write back the last change")
	}
}

// TestBug0040FarPastTheEndIsEFBIG: a write or truncate that would make a
// file bigger than wfileMaxBytes fails with EFBIG and leaves it as it was
// (it had grown a 2 GiB buffer and the Go kernel ran out of memory).
func TestBug0040FarPastTheEndIsEFBIG(t *testing.T) {
	c := &countFS{MapFS: fstest.MapFS{}}
	w := newWfile(c, "f", nil)
	if _, err := w.WriteAt([]byte("abc"), 1<<31); err != syscall.EFBIG {
		t.Fatalf("write at 2 GiB: %v, want EFBIG", err)
	}
	if _, err := w.WriteAt([]byte("abc"), 1<<62); err != syscall.EFBIG {
		t.Fatalf("write at 2^62: %v, want EFBIG", err)
	}
	if err := w.Truncate(wfileMaxBytes + 1); err != syscall.EFBIG {
		t.Fatalf("truncate past the cap: %v, want EFBIG", err)
	}
	if len(w.c.data) != 0 || c.writes != 0 {
		t.Fatalf("file changed: %d bytes, %d write-backs", len(w.c.data), c.writes)
	}
	if _, err := w.WriteAt([]byte("abc"), 10); err != nil || len(w.c.data) != 13 {
		t.Fatalf("small write: %v, %d bytes", err, len(w.c.data))
	}
}
