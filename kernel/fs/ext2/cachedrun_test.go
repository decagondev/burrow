package ext2_test

// cachedrun_test.go - BUG-0275: CachedRun pins the pages the page cache has
// already, reads none, and after a change on the volume declines a caller
// that may not wait (it would read the inode again).

import (
	"bytes"
	"testing"

	"burrow/kernel/pagecache"
	"burrow/kernel/pagecache/pagecachetest"
)

func TestBUG0275CachedRun(t *testing.T) {
	tool(t, "mke2fs")
	c := pagecache.New(pagecachetest.New(), 0)
	e, done := mountRW(t, blank(t))
	defer done()
	e.UseCache(c)
	if err := e.WriteFile("lib", bytes.Repeat([]byte("page"), 64*1024), 0o644, when); err != nil {
		t.Fatal(err)
	}
	f, err := e.Open("lib")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	run := f.(interface {
		CachedRun(int64, []uint64, bool) *pagecache.Cache
	})
	pinned := func(wait bool) (n int, answered bool) {
		pas := make([]uint64, 16)
		if run.CachedRun(0, pas, wait) == nil {
			return 0, false
		}
		for _, pa := range pas {
			if pa != 0 {
				n++
				c.Unpin(pa)
			}
		}
		return n, true
	}
	pinned(true) // settles what the open file knows of the volume
	misses := c.Stats().Misses
	if n, ok := pinned(false); n != 0 || !ok || c.Stats().Misses != misses {
		t.Fatalf("nothing cached: %d pages, answered %v, %d read", n, ok, c.Stats().Misses-misses)
	}
	f.Read(make([]byte, 4096)) // the read-ahead brings the pages after it
	if n, ok := pinned(false); n < 2 || !ok {
		t.Errorf("after a read: %d pages, answered %v", n, ok)
	}
	if err := e.WriteFile("other", []byte("x"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	if _, ok := pinned(false); ok {
		t.Error("after a change on the volume a caller that may not wait was answered")
	}
	if n, ok := pinned(true); n < 2 || !ok {
		t.Errorf("and one that may: %d pages, answered %v", n, ok)
	}
}
