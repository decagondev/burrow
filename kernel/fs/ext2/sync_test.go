package ext2_test

// sync_test.go - what a writable mount holds back until Sync (R-11, the
// first step of faster small-file writes): operations write inodes,
// directories and data at once, but the bitmaps, the group descriptors and
// the superblock wait for Sync, and the disk is flushed only there. After
// Sync, e2fsck -fn is content and a new mount reads the same tree.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"time"

	"burrow/kernel/fs/ext2"
	"burrow/kernel/fsattr"
)

// countDisk counts flushes and the writes that reach each byte range.
type countDisk struct {
	*os.File
	flushes int
	writes  int
}

func (d *countDisk) WriteAt(p []byte, off int64) (int, error) {
	d.writes++
	return d.File.WriteAt(p, off)
}

func (d *countDisk) Flush() error { d.flushes++; return nil }

func TestMetadataWaitsForSync(t *testing.T) {
	img := blank(t)
	f, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	super := func() []byte {
		b := make([]byte, 1024)
		if _, err := f.ReadAt(b, 1024); err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := super()
	d := &countDisk{File: f}
	e, err := ext2.MountRW(d)
	if err != nil {
		t.Fatalf("MountRW: %v", err)
	}
	const files = 50
	if err := e.Mkdir("many", 0o755, fixedTime); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < files; i++ {
		data := bytes.Repeat([]byte{byte(i)}, 100+i*37)
		if err := e.WriteFileAs(fmt.Sprintf("many/f%02d", i), data, fsattr.New{Mode: 0o644, Mtime: fixedTime}); err != nil {
			t.Fatal(err)
		}
	}
	if d.flushes != 0 {
		t.Errorf("%d flushes before Sync, want 0", d.flushes)
	}
	if !bytes.Equal(super(), before) {
		t.Error("the superblock was written before Sync")
	}
	if err := e.Sync(); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if d.flushes != 1 {
		t.Errorf("%d flushes after Sync, want 1", d.flushes)
	}
	if bytes.Equal(super(), before) {
		t.Error("Sync did not write the superblock")
	}
	writes := d.writes
	if err := e.Sync(); err != nil || d.writes != writes || d.flushes != 1 {
		t.Errorf("a second Sync with nothing changed: %v, %d writes, %d flushes", err, d.writes-writes, d.flushes)
	}
	fsck(t, img, "after Sync")
	e2, done := mountRW(t, img)
	defer done()
	for i := 0; i < files; i++ {
		got, err := fs.ReadFile(e2, fmt.Sprintf("many/f%02d", i))
		if err != nil || len(got) != 100+i*37 {
			t.Fatalf("many/f%02d after remounting: %d bytes, %v", i, len(got), err)
		}
	}
}

var fixedTime = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
