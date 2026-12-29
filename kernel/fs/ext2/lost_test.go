package ext2_test

// lost_test.go - what a journal must do besides power cuts (W57-S06):
// files removed while open are freed at the next mount, ours or e2fsck's;
// callers of Sync share a commit; a disk that fails stops the volume, and
// what was synced before is whole. Docs: WAVE-57-ext4.md (S06).

import (
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"burrow/kernel/block"
	"burrow/kernel/fs/ext2"
	"burrow/kernel/fsattr"
)

// lossy mounts a new volume on a lossyDisk behind the kernel's cache.
func lossy(t *testing.T, opts ...string) (*ext2.FS, *lossyDisk) {
	t.Helper()
	data, err := os.ReadFile(blank(t, opts...))
	if err != nil {
		t.Fatal(err)
	}
	d := &lossyDisk{data: data}
	c := block.NewWriteBackCache(d, 1<<20, 64<<10)
	e, err := ext2.MountRW(cachedDisk{block.ReaderAt(c), block.WriterAt(c), c})
	if err != nil {
		t.Fatal(err)
	}
	return e, d
}

func TestRemovedWhileOpenIsFreedAfterACut(t *testing.T) {
	for _, v := range journaled {
		t.Run(v.name, func(t *testing.T) {
			e, d := lossy(t, v.opts...)
			r, open := rand.New(rand.NewSource(5)), []fsattr.BlockFile{}
			for i := range 60 {
				n := fmt.Sprint("file", i)
				if err := e.WriteFile(n, make([]byte, r.Intn(60000)), 0o644, when); err != nil {
					t.Fatal(err)
				}
				b, err := e.OpenBlocks(n)
				if err != nil {
					t.Fatal(err)
				}
				if err := e.Remove(n); err != nil {
					t.Fatal(err)
				}
				open = append(open, b)
				if _, err := b.WriteAt([]byte("still a file"), int64(r.Intn(90000))); err != nil {
					t.Fatal(err)
				}
				for len(open) > 0 && r.Intn(2) == 0 { // any of them, first or last or between
					k := r.Intn(len(open))
					if err := open[k].(io.Closer).Close(); err != nil {
						t.Fatal(err)
					}
					open = append(open[:k], open[k+1:]...)
				}
				if i%5 == 4 {
					if err := e.Sync(); err != nil {
						t.Fatal(err)
					}
					cutWithOrphans(t, d.data, len(open), i%10 == 9)
				}
			}
			for _, b := range open {
				if err := b.(io.Closer).Close(); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.Quiesce(); err != nil {
				t.Fatal(err)
			}
			cutWithOrphans(t, d.data, 0, false)
		})
	}
}

func cutWithOrphans(t *testing.T, img []byte, want int, linux bool) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "cut.img")
	if err := os.WriteFile(p, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if linux { // -p mends only what needs no question
		out, err := exec.Command(tool(t, "e2fsck"), "-p", p).CombinedOutput()
		if exitCode(err) > 1 || strings.Count(string(out), "Clearing orphaned inode") != want {
			t.Fatalf("e2fsck -p, %d orphans: %v\n%s", want, err, out)
		}
	} else {
		e, done := mountRW(t, p)
		if e.Replayed.Orphans != want {
			t.Errorf("%d orphans, want %d", e.Replayed.Orphans, want)
		}
		done()
	}
	fsck(t, p, fmt.Sprintf("with %d orphans", want))
}

func TestSyncsShareACommit(t *testing.T) {
	e, d := lossy(t, journaled[1].opts...)
	if err := e.Sync(); err != nil {
		t.Fatal(err)
	}
	e.WriteFile("first", nil, 0o644, when)
	e.Sync()
	for i := range 20 {
		if err := e.WriteFile(fmt.Sprint(i), []byte("x"), 0o644, when); err != nil {
			t.Fatal(err)
		}
	}
	before := d.flushes
	var all sync.WaitGroup
	for range 20 {
		all.Add(1)
		go func() {
			defer all.Done()
			if err := e.Sync(); err != nil {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	if n := d.flushes - before; n != 2 {
		t.Errorf("%d flushes for 20 syncs, want one commit's 2", n)
	}
}

// brokenDisk fails every write and flush once it is broken.
type brokenDisk struct {
	*lossyDisk
	broken bool
}

func (d *brokenDisk) WriteSectors(lba uint64, b []byte) error {
	if d.broken {
		return errors.New("the disk is gone")
	}
	return d.lossyDisk.WriteSectors(lba, b)
}

func (d *brokenDisk) Flush() error {
	if d.broken {
		return errors.New("the disk is gone")
	}
	return d.lossyDisk.Flush()
}

func TestAFailedCommitStopsTheVolume(t *testing.T) {
	data, err := os.ReadFile(blank(t, journaled[1].opts...))
	if err != nil {
		t.Fatal(err)
	}
	d := &brokenDisk{lossyDisk: &lossyDisk{data: data}}
	c := block.NewWriteBackCache(d, 1<<20, 64<<10)
	e, err := ext2.MountRW(cachedDisk{block.ReaderAt(c), block.WriterAt(c), c})
	if err != nil {
		t.Fatal(err)
	}
	e.WriteFile("synced", []byte("kept"), 0o644, when)
	if err := e.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := e.WriteFile("late", []byte("lost"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	d.broken = true
	for range 2 { // every caller hears it, not the first alone
		if err := e.Sync(); !errors.Is(err, syscall.EIO) {
			t.Errorf("Sync: %v", err)
		}
	}
	if err := e.WriteFile("later", nil, 0o644, when); !errors.Is(err, syscall.EROFS) {
		t.Errorf("a change afterwards: %v", err)
	}
	if got := string(read(t, e, "synced")); got != "kept" {
		t.Errorf("reading afterwards: %q", got)
	}
	p := filepath.Join(t.TempDir(), "left.img")
	os.WriteFile(p, d.data, 0o644)
	left, done := mountRW(t, p)
	if got := string(read(t, left, "synced")); got != "kept" {
		t.Errorf("after the next mount: %q", got)
	}
	done()
	fsck(t, p, "after a failed commit")
}
