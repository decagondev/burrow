package fat

// cache_test.go - FAT reading through the page cache (W33-S01): random
// writes, removals and renames against memfs with a read of a random name
// after each, so the cache must follow every change (any write starts a
// new generation of the volume); a second read reaches the disk no more.

import (
	"bytes"
	"io/fs"
	"math/rand"
	"testing"
	"time"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/pagecache"
	"burrow/kernel/pagecache/pagecachetest"
)

var cacheNames = []string{"a", "b", "c.txt", "LONG NAME.dat", "d/e", "d/f"}

func TestCachedReadsFollowEveryWrite(t *testing.T) {
	when := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	for seed := int64(1); seed <= 6; seed++ {
		for _, limit := range []int{0, 16} {
			f, _ := writable(t)
			fr := pagecachetest.New()
			fr.Limit = limit
			c := pagecache.New(fr, 0)
			f.UseCache(c)
			m := memfs.New()
			f.Mkdir("d", 0o755, when)
			m.Mkdir("d", 0o755, when)
			r := rand.New(rand.NewSource(seed))
			for i := 0; i < 60; i++ {
				n1, n2 := cacheNames[r.Intn(len(cacheNames))], cacheNames[r.Intn(len(cacheNames))]
				switch r.Intn(4) {
				case 0, 1:
					b := make([]byte, []int{0, 1, 511, 4096, 9000, 70000}[r.Intn(6)])
					r.Read(b)
					f.WriteFile(n1, b, 0o644, when)
					m.WriteFile(n1, b, 0o644, when)
				case 2:
					f.Remove(n1)
					m.Remove(n1)
				default:
					f.Rename(n1, n2)
					m.Rename(n1, n2)
				}
				n := cacheNames[r.Intn(len(cacheNames))]
				got, gerr := fs.ReadFile(f, n)
				want, werr := fs.ReadFile(m, n)
				if (gerr == nil) != (werr == nil) || !bytes.Equal(got, want) {
					t.Fatalf("seed %d, limit %d, step %d: %s: fat %d bytes (%v), memfs %d bytes (%v)",
						seed, limit, i, n, len(got), gerr, len(want), werr)
				}
			}
			c.DropAll()
			if fr.Live() != 0 {
				t.Fatalf("seed %d: %d frames held after DropAll", seed, fr.Live())
			}
		}
	}
}

// countingDisk counts the reads that reach a memDisk.
type countingDisk struct {
	*memDisk
	reads int
}

func (d *countingDisk) ReadAt(p []byte, off int64) (int, error) {
	d.reads++
	return d.memDisk.ReadAt(p, off)
}

func TestASecondFATReadComesFromTheCache(t *testing.T) {
	f, d := writable(t)
	data := bytes.Repeat([]byte("burrow "), 20000)
	if err := f.WriteFile("big", data, 0o644, time.Time{}); err != nil {
		t.Fatal(err)
	}
	cd := &countingDisk{memDisk: d}
	ro, err := Mount(cd)
	if err != nil {
		t.Fatal(err)
	}
	ro.UseCache(pagecache.New(pagecachetest.New(), 0))
	mustRead(t, ro, "big")
	before := cd.reads
	if got := mustRead(t, ro, "big"); !bytes.Equal(got, data) {
		t.Fatal("the second read differs")
	}
	if cd.reads != before {
		t.Fatalf("the second read reached the disk %d times", cd.reads-before)
	}
}
