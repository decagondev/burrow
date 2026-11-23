// dircache_test.go - BUG-0085: a lookup in a big directory reads it in one
// run and then not again, and no change is hidden by the cache.
package fat

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"
)

const bigDirFiles = 2059 // Node's test/parallel on the NODESUITE disk

func bigDirImage(t *testing.T) []byte {
	t.Helper()
	m := fstest.MapFS{"top.txt": {Data: []byte("top\n"), ModTime: mt}}
	for i := 0; i < bigDirFiles; i++ {
		m[fmt.Sprintf("test/parallel/test-something-long-%04d.js", i)] = &fstest.MapFile{Data: []byte{byte(i)}, ModTime: mt}
	}
	img := make([]byte, MinImageBytes)
	if err := Format(img, m, "nodesuite"); err != nil {
		t.Fatal(err)
	}
	return img
}

// Node's loader stats dozens of paths in test/parallel per program; each one
// read the directory's ~400 clusters one at a time, so a trivial test took
// 36 s on Burrow. Now the first lookup reads each directory in one run and
// the rest come from the cache.
func TestBigDirectoryLookupBug0085(t *testing.T) {
	disk := &countingReader{r: bytes.NewReader(bigDirImage(t))}
	fsys, err := Mount(disk)
	if err != nil {
		t.Fatal(err)
	}
	disk.reads = 0
	if _, err := fs.Stat(fsys, "test/parallel/test-something-long-2058.js"); err != nil {
		t.Fatal(err)
	}
	if disk.reads > 3 { // root, test, test/parallel: one run each
		t.Errorf("the first lookup took %d disk reads, want at most 3", disk.reads)
	}
	disk.reads = 0
	for i := 0; i < 100; i++ {
		if _, err := fs.Stat(fsys, fmt.Sprintf("test/parallel/test-something-long-%04d.js", i*20)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fs.Stat(fsys, "test/parallel/package.json"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing name: %v, want ErrNotExist", err)
	}
	if disk.reads != 0 {
		t.Errorf("100 more lookups took %d disk reads, want 0", disk.reads)
	}
	ents, err := fs.ReadDir(fsys, "test/parallel")
	if err != nil || len(ents) != bigDirFiles {
		t.Fatalf("ReadDir = %d entries, %v", len(ents), err)
	}
}

// Every change is seen by the next lookup: a new file, a file that grows
// after its directory was cached, a rename and a removal.
func TestDirCacheSeesChangesBug0085(t *testing.T) {
	f, _ := writable(t)
	size := func(name string) int64 {
		t.Helper()
		fi, err := fs.Stat(f, name)
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		return fi.Size()
	}
	gone := func(name string) {
		t.Helper()
		if _, err := fs.Stat(f, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("stat %s: %v, want ErrNotExist", name, err)
		}
	}
	gone("many/new.txt") // caches many/ without it
	if err := f.WriteFile("many/new.txt", []byte("new\n"), 0o644, mt); err != nil {
		t.Fatal(err)
	}
	if got := size("many/new.txt"); got != 4 {
		t.Errorf("new file: size %d, want 4", got)
	}
	if err := f.WriteFile("many/new.txt", bytes.Repeat([]byte("x"), 3000), 0o644, mt); err != nil {
		t.Fatal(err)
	}
	if got := size("many/new.txt"); got != 3000 {
		t.Errorf("grown file: size %d, want 3000", got)
	}
	if err := f.Rename("many/new.txt", "docs/moved.txt"); err != nil {
		t.Fatal(err)
	}
	gone("many/new.txt")
	if got := size("docs/moved.txt"); got != 3000 {
		t.Errorf("renamed file: size %d, want 3000", got)
	}
	if err := f.Mkdir("docs/sub", 0o755, mt); err != nil {
		t.Fatal(err)
	}
	if fi, err := fs.Stat(f, "docs/sub"); err != nil || !fi.IsDir() {
		t.Errorf("new directory: %v, %v", fi, err)
	}
	if err := f.Remove("docs/moved.txt"); err != nil {
		t.Fatal(err)
	}
	gone("docs/moved.txt")
}
