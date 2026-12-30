package proc

// utimesflush_test.go - BUG-0161: Java's Files.copy(COPY_ATTRIBUTES) writes
// a file and then sets its times with futimens; the write waited in the
// file's contents and went out at close, and that write-back stamped the
// time it wrote, so the copy's mtime was the close's (CDS's "timestamp has
// changed"). utimensat writes a waiting file back first: flushName.

import (
	"testing"

	"burrow/kernel/fsattr"
)

func TestBUG0161FlushNameWritesTheWaitingBytes(t *testing.T) {
	var tab written
	f := &memBlocks{}
	c, err := tab.open(nil, "f", true, false, func() ([]byte, fsattr.BlockFile, error) { return nil, f, nil })
	if err != nil {
		t.Fatal(err)
	}
	w := &wfile{c: c, w: &tab}
	if _, err := w.Write([]byte("copied")); err != nil {
		t.Fatal(err)
	}
	if f.writes != 0 {
		t.Fatalf("the write went out at once (%d writes): nothing to show", f.writes)
	}
	if err := tab.flushName("f"); err != nil {
		t.Fatal(err)
	}
	if string(f.data) != "copied" {
		t.Errorf("after flushName the file holds %q, want the waiting bytes", f.data)
	}
	if err := tab.flushName("not-open"); err != nil {
		t.Errorf("flushName of a file no writer has = %v", err)
	}
	w.Close()
}
