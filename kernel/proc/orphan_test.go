package proc

// orphan_test.go - a removed open file on a file system that keeps it until
// its last close (an io.Closer block file: ext2's orphans, W45-S04): the
// unlink reads nothing into memory, writes still reach the file, and the
// last release closes it once.

import (
	"testing"

	"burrow/kernel/fsattr"
)

type closingBlocks struct {
	*memBlocks
	closes int
}

func (c *closingBlocks) Close() error { c.closes++; return nil }

func TestRemovedOpenFileStaysInPlace(t *testing.T) {
	f := &closingBlocks{memBlocks: &memBlocks{data: make([]byte, 64<<20)}}
	var w written
	c, err := w.open(nil, "big", false, false, func() ([]byte, fsattr.BlockFile, error) { return nil, f, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := w.change("big", "", func() error { return nil }); err != nil { // the unlink
		t.Fatal(err)
	}
	c.mu.Lock()
	if c.blk == nil || len(c.data) != 0 {
		c.mu.Unlock()
		t.Fatalf("the unlink read the file into memory (%d bytes)", len(c.data))
	}
	c.writeAtLocked([]byte("still"), 1<<20)
	err = c.flushLocked()
	c.mu.Unlock()
	if err != nil || string(f.data[1<<20:1<<20+5]) != "still" {
		t.Fatalf("a removed file's write-back: %v, %q", err, f.data[1<<20:1<<20+5])
	}
	if f.closes != 0 {
		t.Fatal("closed while still open")
	}
	w.release(c)
	if f.closes != 1 {
		t.Fatalf("closed %d times at the last release, want 1", f.closes)
	}
}
