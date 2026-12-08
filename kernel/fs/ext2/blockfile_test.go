package ext2_test

// blockfile_test.go - files written in place (W33-S03): random writes and
// truncations against a byte slice, through the page cache and after a
// remount, e2fsck after each sequence (it checks every block count too); a
// write past the end leaves zeros, a regrown file reads zeros where it was
// cut, and a full volume gives a short write and stays consistent.

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"math/rand"
	"syscall"
	"testing"

	"burrow/kernel/fs/ext2"
	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
	"burrow/kernel/pagecache/pagecachetest"
)

func readAll(t *testing.T, b fsattr.BlockFile) []byte {
	t.Helper()
	n, err := b.Size()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]byte, n)
	if m, err := b.ReadAt(got, 0); (err != nil && err != io.EOF) || int64(m) != n {
		t.Fatalf("ReadAt: %d of %d, %v", m, n, err)
	}
	return got
}

func open(t *testing.T, e *ext2.FS, name string) fsattr.BlockFile {
	t.Helper()
	if err := e.WriteFile(name, []byte("start"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	b, err := e.OpenBlocks(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBlockFileMatchesAByteSlice(t *testing.T) {
	tool(t, "mke2fs")
	for seed := int64(1); seed <= 10; seed++ {
		img := blank(t)
		e, done := mountRW(t, img)
		fr := pagecachetest.New()
		e.UseCache(pagecache.New(fr, 0))
		b := open(t, e, "f")
		model := []byte("start")
		r := rand.New(rand.NewSource(seed))
		for i := 0; i < 60; i++ {
			at := []int64{0, 1, 1023, 1024, 5000, 12 << 10, 268 << 10, 300 << 10, 600 << 10}[r.Intn(9)] + int64(r.Intn(3000))
			if r.Intn(4) == 0 {
				size := at
				if err := b.Truncate(size); err != nil {
					t.Fatalf("seed %d step %d: truncate %d: %v", seed, i, size, err)
				}
				if size < int64(len(model)) {
					model = model[:size]
				} else {
					model = append(model, make([]byte, size-int64(len(model)))...)
				}
			} else {
				p := make([]byte, 1+r.Intn(9000))
				r.Read(p)
				if n, err := b.WriteAt(p, at); err != nil || n != len(p) {
					t.Fatalf("seed %d step %d: write %d at %d: %d, %v", seed, i, len(p), at, n, err)
				}
				if end := at + int64(len(p)); end > int64(len(model)) {
					model = append(model, make([]byte, end-int64(len(model)))...)
				}
				copy(model[at:], p)
			}
			if got := readAll(t, b); !bytes.Equal(got, model) {
				t.Fatalf("seed %d step %d: the file (%d bytes) differs from the model (%d)", seed, i, len(got), len(model))
			}
		}
		if got, err := fs.ReadFile(e, "f"); err != nil || !bytes.Equal(got, model) {
			t.Fatalf("seed %d: a fresh open reads %d bytes, %v", seed, len(got), err)
		}
		done()
		fsck(t, img, "after random writes and truncations")
		e2, done2 := mountRW(t, img)
		if got, _ := fs.ReadFile(e2, "f"); !bytes.Equal(got, model) {
			t.Fatalf("seed %d: after a remount the file differs", seed)
		}
		done2()
	}
}

func TestRegrownFileReadsZeros(t *testing.T) {
	tool(t, "mke2fs")
	img := blank(t)
	e, done := mountRW(t, img)
	b := open(t, e, "z")
	b.WriteAt(bytes.Repeat([]byte{0xAA}, 20000), 0)
	b.Truncate(1500) // inside a block: the rest of it still holds 0xAA on the disk
	b.Truncate(30000)
	got := readAll(t, b)
	if !bytes.Equal(got[:1500], bytes.Repeat([]byte{0xAA}, 1500)) || !bytes.Equal(got[1500:], make([]byte, 28500)) {
		t.Fatal("a file cut and regrown does not read zeros past the cut")
	}
	b.Truncate(100)
	b.WriteAt([]byte("x"), 5000) // a write past the end: zeros between
	got = readAll(t, b)
	if len(got) != 5001 || !bytes.Equal(got[100:5000], make([]byte, 4900)) || got[5000] != 'x' {
		t.Fatal("a write past the end does not leave zeros before it")
	}
	done()
	fsck(t, img, "after regrowing")
}

func TestBlockFileFullVolumeAndRemoved(t *testing.T) {
	tool(t, "mke2fs")
	img := blank(t)
	e, done := mountRW(t, img)
	b := open(t, e, "big")
	var off int64
	chunk := bytes.Repeat([]byte("full"), 64<<10)
	for {
		n, err := b.WriteAt(chunk, off)
		off += int64(n)
		if err != nil {
			if !errors.Is(err, syscall.ENOSPC) {
				t.Fatalf("filling the volume: %v", err)
			}
			break
		}
	}
	if size, _ := b.Size(); size != off || off < 4<<20 {
		t.Fatalf("size %d after %d bytes written", size, off)
	}
	full := e.Space().Free
	if err := e.Remove("big"); err != nil {
		t.Fatal(err)
	}
	// W45-S04 (orphan.go): removed but open, it is still the file, and its
	// blocks are still its own until the last Close.
	if _, err := b.WriteAt([]byte("x"), 0); err != nil {
		t.Fatalf("a write to a removed open file: %v", err)
	}
	got := make([]byte, 4)
	if _, err := b.ReadAt(got, 0); err != nil || string(got) != "xull" {
		t.Fatalf("a read of a removed open file: %q, %v", got, err)
	}
	if free := e.Space().Free; free != full {
		t.Fatalf("free space %d after removing an open file, want %d", free, full)
	}
	if err := b.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}
	if free := e.Space().Free; free < full+uint64(off)/2 {
		t.Fatalf("free space %d after the last close, want its %d bytes back", free, off)
	}
	if _, err := b.WriteAt([]byte("x"), 0); !errors.Is(err, syscall.ESTALE) {
		t.Fatalf("a write after the last close: %v, want ESTALE", err)
	}
	done()
	fsck(t, img, "after filling the volume and removing the file")
}
