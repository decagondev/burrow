package ext2_test

// bug0263_test.go - BUG-0263: a lookup of a name already looked up must not
// read the disk again. Every path walk read and decoded each directory and
// inode on the way once more, and a container's overlay asks for 12
// directories several times per component: 2 ms a lookup, which starved
// mpv's sound. The caches must also follow every change at once: a file
// made, removed, renamed, chmodded, and an inode number used again.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0263).

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"burrow/kernel/fs/ext2"
)

const deep0263 = "home/user/share/containers/storage/overlay/layer/diff/usr/lib"

func TestBUG0263LookupsAgainReadNothing(t *testing.T) {
	img := filepath.Join(t.TempDir(), "deep.img")
	run(t, tool(t, "mke2fs"), "-q", "-F", "-t", "ext2", "-b", "1024", img, "8M")
	fl, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer fl.Close()
	var reads atomic.Int64
	e, err := ext2.MountRW(readCountDisk{fileDisk{fl}, &reads})
	if err != nil {
		t.Fatal(err)
	}
	for i := range deep0263 {
		if deep0263[i] == '/' {
			if err := e.Mkdir(deep0263[:i], 0o755, when); err != nil {
				t.Fatal(err)
			}
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.Mkdir(deep0263, 0o755, when))
	name, other := deep0263+"/libasound.so", deep0263+"/missing.so"
	must(e.WriteFile(name, []byte("elf"), 0o644, when))
	look := func() {
		if _, err := e.Lstat(name); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Lstat(other); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("a missing name: %v", err)
		}
	}
	look()
	before := reads.Load()
	for i := 0; i < 100; i++ {
		look()
	}
	if n := reads.Load() - before; n != 0 {
		t.Errorf("200 lookups of known names read the disk %d times", n)
	}

	must(e.Chmod(name, 0o600))
	if info, err := e.Lstat(name); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("after chmod: %v, %v", info, err)
	}
	must(e.Rename(name, other))
	if _, err := e.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old name after a rename: %v", err)
	}
	if info, err := e.Lstat(other); err != nil || info.Size() != 3 {
		t.Errorf("the new name after a rename: %v, %v", info, err)
	}
	must(e.WriteFile(other, []byte("longer"), 0o644, when))
	if info, err := e.Lstat(other); err != nil || info.Size() != 6 {
		t.Errorf("after a write: %v, %v", info, err)
	}
	// A directory's inode number used again names an empty directory.
	must(e.Mkdir("a", 0o755, when))
	must(e.WriteFile("a/f", nil, 0o644, when))
	must(e.Remove("a/f"))
	must(e.Remove("a"))
	must(e.Mkdir("b", 0o700, when))
	if info, err := e.Lstat("b"); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("a directory made after another went: %v, %v", info, err)
	}
	if _, err := e.Lstat("b/f"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a name of the directory before: %v", err)
	}
	must(e.Sync())
	run(t, tool(t, "e2fsck"), "-fn", img)
}

func BenchmarkBUG0263Lookup(b *testing.B) {
	img := os.Getenv("EXT2_IMG")
	if img == "" {
		b.Skip("EXT2_IMG names no volume")
	}
	fl, err := os.Open(img)
	if err != nil {
		b.Fatal(err)
	}
	defer fl.Close()
	e, err := ext2.Mount(fl)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < b.N; i++ {
		_, _ = e.Lstat(os.Getenv("EXT2_NAME"))
	}
}
