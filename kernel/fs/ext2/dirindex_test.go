package ext2_test

// dirindex_test.go - W45-S03: OpenJDK's LotsOfSyntheticClasses writes tens
// of thousands of class files into one directory and timed out on Burrow:
// every create looked the name up by reading and decoding the whole
// directory, several times, and then read every block again for room, so
// the n-th file cost n entries and the directory cost n squared. A big
// directory now keeps an index in memory (dirindex.go): a create reads the
// one block it writes. The volume stays plain ext2, which e2fsck checks.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"burrow/kernel/fs/ext2"
)

// readCountDisk counts the reads that reach an image file.
type readCountDisk struct {
	fileDisk
	reads *atomic.Int64
}

func (c readCountDisk) ReadAt(p []byte, off int64) (int, error) {
	c.reads.Add(1)
	return c.fileDisk.ReadAt(p, off)
}

func bigDirName(i int) string { return fmt.Sprintf("a-synthetic-class-%05d.class", i) }

func TestBigDirectoryCreatesStayCheap(t *testing.T) {
	img := filepath.Join(t.TempDir(), "big.img")
	run(t, tool(t, "mke2fs"), "-q", "-F", "-t", "ext2", "-b", "1024", "-N", "16384", "-E", "root_owner=0:0", img, "64M")
	f, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var reads atomic.Int64
	e, err := ext2.MountRW(readCountDisk{fileDisk{f}, &reads})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Mkdir("big", 0o755, when); err != nil {
		t.Fatal(err)
	}
	const n, batch = 6000, 100
	create := func(from int) int64 {
		before := reads.Load()
		for i := from; i < from+batch; i++ {
			if err := e.WriteFile("big/"+bigDirName(i), []byte{byte(i)}, 0o644, when); err != nil {
				t.Fatalf("file %d: %v", i, err)
			}
		}
		return reads.Load() - before
	}
	first := create(0)
	for i := batch; i < n-batch; i += batch {
		create(i)
	}
	last := create(n - batch)
	t.Logf("disk reads for %d creates: %d at the start, %d at %d entries", batch, first, last, n-batch)
	if last > 2*first+4*batch {
		t.Errorf("creating into a directory of %d entries read %d times per %d files, %d when it was empty", n-batch, last, batch, first)
	}
	before := reads.Load() // BUG-0165: the VFS stats by opening; Open lists nothing
	for i := 0; i < batch; i++ {
		d, err := e.Open("big")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Stat(); err != nil {
			t.Fatal(err)
		}
		d.Close()
	}
	if got := reads.Load() - before; got > 4*batch {
		t.Errorf("%d opens and stats of a directory of %d entries read the disk %d times", batch, n, got)
	}
	for i := 0; i < n; i += 3 { // removals keep the index and the disk in step
		if err := e.Remove("big/" + bigDirName(i)); err != nil {
			t.Fatalf("remove %d: %v", i, err)
		}
	}
	if err := e.WriteFile("big/"+bigDirName(0), []byte("again"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	if err := e.WriteFile("big/"+bigDirName(1), nil, 0o644, when); err != nil {
		t.Fatal(err) // an existing name: its contents replaced
	}
	if _, err := fs.Stat(e, "big/"+bigDirName(3)); err == nil {
		t.Error("a removed name is still found")
	}
	e.Mkdir("other", 0o755, when) // renames out of and into the big directory
	for i := 1; i < 200; i += 3 {
		if err := e.Rename("big/"+bigDirName(i), "other/moved"); err != nil {
			t.Fatalf("rename out %d: %v", i, err)
		}
		if err := e.Rename("other/moved", "big/renamed-"+bigDirName(i)); err != nil {
			t.Fatalf("rename back %d: %v", i, err)
		}
	}
	want := map[string]bool{bigDirName(0): true}
	for i := 0; i < n; i++ {
		switch {
		case i%3 == 0:
		case i%3 == 1 && i < 200:
			want["renamed-"+bigDirName(i)] = true
		default:
			want[bigDirName(i)] = true
		}
	}
	if err := e.Sync(); err != nil {
		t.Fatal(err)
	}
	check := func(fsys fs.FS, when string) {
		ents, err := fs.ReadDir(fsys, "big")
		if err != nil || len(ents) != len(want) {
			t.Fatalf("%s: ReadDir has %d entries (%v), want %d", when, len(ents), err, len(want))
		}
		for _, d := range ents {
			if !want[d.Name()] {
				t.Errorf("%s: an unexpected entry %q", when, d.Name())
			}
		}
		for name := range want {
			if _, err := fs.Stat(fsys, "big/"+name); err != nil {
				t.Errorf("%s: %s: %v", when, name, err)
			}
		}
	}
	check(e, "the writer")
	again, err := ext2.Mount(f) // a fresh mount reads the same names from the disk
	if err != nil {
		t.Fatal(err)
	}
	check(again, "a fresh mount")
	if got, err := fs.ReadFile(again, "big/"+bigDirName(0)); err != nil || string(got) != "again" {
		t.Errorf("after a remount: %q, %v", got, err)
	}
	fsck(t, img, "after filling and thinning a big directory")
}
