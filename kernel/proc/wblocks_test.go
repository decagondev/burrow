package proc

// wblocks_test.go - an open file's contents written in place (W33-S03):
// random writes, truncations, reads and write-backs against a byte slice,
// with the file system's copy checked after each write-back; only changed
// pages are held; detaching reads the file into memory.

import (
	"bytes"
	"io"
	"math/rand"
	"sync"
	"syscall"
	"testing"
)

// memBlocks is a file written in place, in memory, counting its calls.
type memBlocks struct {
	mu     sync.Mutex
	data   []byte
	writes int
	room   int64 // >0: the disk holds this many bytes of the file, then ENOSPC
}

func (m *memBlocks) Size() (int64, error) { return int64(len(m.data)), nil }

func (m *memBlocks) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(m.data)) {
		return 0, io.EOF
	}
	n := copy(p, m.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (m *memBlocks) WriteAt(p []byte, off int64) (int, error) {
	m.writes++
	if m.room > 0 && off+int64(len(p)) > m.room {
		n, _ := m.WriteAt(p[:max(0, m.room-off)], off)
		return n, syscall.ENOSPC
	}
	if end := off + int64(len(p)); end > int64(len(m.data)) {
		m.data = append(m.data, make([]byte, end-int64(len(m.data)))...)
	}
	return copy(m.data[off:], p), nil
}

func (m *memBlocks) Truncate(n int64) error {
	if n < int64(len(m.data)) {
		m.data = m.data[:n]
	} else {
		m.data = append(m.data, make([]byte, n-int64(len(m.data)))...)
	}
	return nil
}

func blockContents(t *testing.T, data []byte) (*contents, *memBlocks) {
	t.Helper()
	f := &memBlocks{data: append([]byte(nil), data...)}
	s, err := newBlockState(f)
	if err != nil {
		t.Fatal(err)
	}
	return &contents{name: "f", blk: s, opens: 1}, f
}

func TestBlockContentsMatchAByteSlice(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		r := rand.New(rand.NewSource(seed))
		model := make([]byte, r.Intn(40000))
		r.Read(model)
		c, f := blockContents(t, model)
		w := &wfile{c: c}
		for i := 0; i < 200; i++ {
			c.mu.Lock()
			switch op := r.Intn(10); {
			case op < 5:
				p := make([]byte, 1+r.Intn(10000))
				r.Read(p)
				off := int64(r.Intn(60000))
				c.writeAtLocked(p, off)
				if end := off + int64(len(p)); end > int64(len(model)) {
					model = append(model, make([]byte, end-int64(len(model)))...)
				}
				copy(model[off:], p)
			case op < 7:
				n := int64(r.Intn(60000))
				c.mu.Unlock()
				w.Truncate(n)
				c.mu.Lock()
				if n < int64(len(model)) {
					model = model[:n]
				} else {
					model = append(model, make([]byte, n-int64(len(model)))...)
				}
			case op < 9:
				off, n := int64(r.Intn(60000)), r.Intn(10000)
				got := make([]byte, n)
				k, _ := c.readAtLocked(got, off)
				want := []byte{}
				if off < int64(len(model)) {
					want = model[off:min(off+int64(n), int64(len(model)))]
				}
				if !bytes.Equal(got[:k], want) {
					t.Fatalf("seed %d step %d: read %d at %d differs", seed, i, n, off)
				}
			default:
				if err := c.flushLocked(); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(f.data, model) {
					t.Fatalf("seed %d step %d: after write-back the file (%d bytes) differs from the model (%d)", seed, i, len(f.data), len(model))
				}
			}
			if c.sizeLocked() != int64(len(model)) {
				t.Fatalf("seed %d step %d: size %d, want %d", seed, i, c.sizeLocked(), len(model))
			}
			c.mu.Unlock()
		}
	}
}

func TestBlockContentsHoldOnlyChangedPages(t *testing.T) {
	c, f := blockContents(t, bytes.Repeat([]byte("x"), 10<<20))
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writeAtLocked([]byte("hello"), 9<<20+3)
	if len(c.blk.pages) != 1 || f.writes != 0 {
		t.Fatalf("one small write: %d pages held, %d writes to the file", len(c.blk.pages), f.writes)
	}
	big := make([]byte, wblockDirtyMax+PageSize)
	c.writeAtLocked(big, 0) // past the limit: written back at once
	if len(c.blk.pages) != 0 || f.writes == 0 {
		t.Fatalf("past wblockDirtyMax: %d pages still held, %d writes", len(c.blk.pages), f.writes)
	}
	if string(f.data[9<<20+3:9<<20+8]) != "hello" {
		t.Fatal("the small write did not reach the file")
	}
}

func TestDetachReadsTheFileIntoMemory(t *testing.T) {
	c, f := blockContents(t, []byte("on the disk"))
	c.mu.Lock()
	c.writeAtLocked([]byte("IN"), 0)
	if err := c.detachLocked(); err != nil {
		t.Fatal(err)
	}
	c.name = ""  // unlinked
	f.data = nil // the file system freed it
	got := make([]byte, 11)
	n, _ := c.readAtLocked(got, 0)
	c.mu.Unlock()
	if c.blk != nil || string(got[:n]) != "IN the disk" {
		t.Fatalf("detached contents read %q", got[:n])
	}
}

// BUG-0128: a write-back that a full disk refuses fails the next write
// with ENOSPC, so a writer stops instead of filling memory; once there is
// room the waiting pages go back and writes work again.
func TestBUG0128FullDiskFailsTheNextWrite(t *testing.T) {
	c, f := blockContents(t, nil)
	f.room = 4 << 20
	c.mu.Lock()
	defer c.mu.Unlock()
	chunk := make([]byte, 64<<10)
	var err error
	written, n := 0, 0
	for i := 0; i < 1024 && err == nil; i++ { // 64 MiB, far past the disk
		n, err = c.writeAtLocked(chunk, int64(i*len(chunk)))
		written += n
	}
	// write(2) reports a count when there is one: the error must come alone
	if err != syscall.ENOSPC || n != 0 {
		t.Fatalf("64 MiB onto a 4 MiB disk: %d, %v after %d bytes", n, err, written)
	}
	if held := len(c.blk.pages) * PageSize; held > wblockDirtyMax+len(chunk)+PageSize {
		t.Fatalf("%d bytes held in memory", held)
	}
	f.room = 0 // room again
	if _, err := c.writeAtLocked(chunk, int64(written)); err != nil {
		t.Fatalf("with room again: %v", err)
	}
	if err := c.flushLocked(); err != nil || int64(len(f.data)) != int64(written+len(chunk)) {
		t.Fatalf("flush: %v, the file is %d bytes, want %d", err, len(f.data), written+len(chunk))
	}
}
