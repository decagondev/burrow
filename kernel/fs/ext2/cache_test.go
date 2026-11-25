package ext2_test

// cache_test.go - ext2 reading through the page cache (W33-S01): the random
// operations of write_test.go against memfs, with a whole-file read of a
// random name after every step, so the cache fills and must follow every
// write, removal and rename; a second read of a file reaches the disk no
// more; and the cache holds nothing of a file the volume no longer has.

import (
	"bytes"
	"io/fs"
	"math/rand"
	"strings"
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/pagecache"
	"burrow/kernel/pagecache/pagecachetest"
)

func TestCachedReadsFollowEveryChange(t *testing.T) {
	tool(t, "mke2fs")
	for seed := int64(1); seed <= 8; seed++ {
		for _, limit := range []int{0, 24} { // any frames, or few: pages recycled all the time
			fr := pagecachetest.New()
			fr.Limit = limit
			c := pagecache.New(fr, 0)
			img := blank(t)
			e, done := mountRW(t, img)
			e.UseCache(c)
			m := memfs.New()
			m.Mkdir("lost+found", 0o700, when)
			m.Mkdir("indexed", 0o755, when)
			for i := 1; i <= 300; i++ {
				m.WriteFile("indexed/"+name(i), []byte("x"), 0o644, when)
			}
			r := rand.New(rand.NewSource(seed))
			var log []string
			for i := 0; i < 80; i++ {
				what, ee, me := step(r, e, m)
				log = append(log, what)
				if (ee == nil) != (me == nil) {
					t.Fatalf("seed %d, step %d (%s): ext2 %v, memfs %v", seed, i, what, ee, me)
				}
				n := names[r.Intn(len(names))]
				got, gerr := fs.ReadFile(e, n)
				want, werr := fs.ReadFile(m, n)
				if (gerr == nil) != (werr == nil) || !bytes.Equal(got, want) {
					t.Fatalf("seed %d, limit %d, step %d: reading %s: ext2 %d bytes (%v), memfs %d bytes (%v)\n%s",
						seed, limit, i, n, len(got), gerr, len(want), werr, strings.Join(log, "\n"))
				}
			}
			if d := diff(listing(t, e), listing(t, m)); d != "" {
				t.Fatalf("seed %d: the trees differ:\n%s", seed, d)
			}
			done()
			c.DropAll()
			if fr.Live() != 0 {
				t.Fatalf("seed %d: %d frames held after DropAll", seed, fr.Live())
			}
		}
	}
}

func TestASecondReadComesFromTheCache(t *testing.T) {
	tool(t, "mke2fs")
	img := blank(t)
	e, done := mountRW(t, img)
	data := bytes.Repeat([]byte("burrow "), 40000) // 280 KB: into the double indirect block
	if err := e.WriteFile("big", data, 0o644, when); err != nil {
		t.Fatal(err)
	}
	done()
	ro, disk := mount(t, img)
	fr := pagecachetest.New()
	ro.UseCache(pagecache.New(fr, 0))
	for i := 0; i < 2; i++ {
		before := disk.reads.Load()
		got, err := fs.ReadFile(ro, "big")
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("read %d: %d bytes, %v", i, len(got), err)
		}
		if reads := disk.reads.Load() - before; i == 1 && reads > 4 { // the lookup's inode and directory reads only
			t.Fatalf("the second read reached the disk %d times", reads)
		}
	}
	if fr.Live() != (len(data)+4095)/4096 {
		t.Fatalf("%d frames for a %d-byte file", fr.Live(), len(data))
	}
}

func TestRemovedFilesLeaveNothingCached(t *testing.T) {
	tool(t, "mke2fs")
	img := blank(t)
	e, done := mountRW(t, img)
	defer done()
	fr := pagecachetest.New()
	e.UseCache(pagecache.New(fr, 0))
	for _, n := range []string{"one", "two"} {
		if err := e.WriteFile(n, bytes.Repeat([]byte(n), 5000), 0o644, when); err != nil {
			t.Fatal(err)
		}
		if _, err := fs.ReadFile(e, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Remove("one"); err != nil {
		t.Fatal(err)
	}
	if err := e.WriteFile("two", []byte("short"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	if fr.Live() != 0 {
		t.Fatalf("%d frames held for files removed or rewritten", fr.Live())
	}
	if got, _ := fs.ReadFile(e, "two"); string(got) != "short" {
		t.Fatalf("two reads %q", got)
	}
}
