package proc

// shmhold_test.go - BUG-0152: a mapping of a file open for writing holds
// its shared contents, so a close and an unlink before the first touch
// leave the mapping the file's bytes (rtpatterns' past-eof on ext2 read
// freed blocks: SIGBUS at the first page).

import (
	"io"
	"testing"

	"burrow/kernel/fsattr"
)

func TestBUG0152MappingHoldsAWrittenFile(t *testing.T) {
	for _, mapped := range []bool{true, false} {
		var tab written
		f := &memBlocks{}
		c, err := tab.open(nil, "f", true, false, func() ([]byte, fsattr.BlockFile, error) { return nil, f, nil })
		if err != nil {
			t.Fatal(err)
		}
		w := &wfile{c: c, w: &tab}
		if _, err := w.Write([]byte("0123456789")); err != nil {
			t.Fatal(err)
		}
		m := &Mem{}
		if mapped {
			m.areas = []area{{start: 0x10000, end: 0x12000, file: w}}
			m.holdAreasLocked()
		}
		if err := w.Close(); err != nil { // written back to the "disk"
			t.Fatal(err)
		}
		if err := tab.change("f", "", func() error { f.data = nil; return nil }); err != nil { // unlinked: freed
			t.Fatal(err)
		}
		page := make([]byte, PageSize)
		n, err := w.ReadAt(page, 0)
		switch {
		case mapped && (n != 10 || err != io.EOF || string(page[:10]) != "0123456789"):
			t.Errorf("the held mapping reads %d bytes, %v: %q", n, err, page[:n])
		case !mapped && err == nil:
			t.Errorf("without a mapping the freed file still reads (%d bytes): the test proves nothing", n)
		}
		m.areas = nil
		m.holdAreasLocked()
		if c.opens != 0 || len(tab.files) != 0 || len(m.filesHeld) != 0 {
			t.Errorf("mapped %v: after the unmap opens %d, table %d, held %d", mapped, c.opens, len(tab.files), len(m.filesHeld))
		}
	}
}
