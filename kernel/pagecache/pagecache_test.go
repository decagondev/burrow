package pagecache

// pagecache_test.go - the cache against a fake frame allocator (every frame
// accounted for) and a fake file (every read counted). W33-S01.

import (
	"bytes"
	"errors"
	"io"
	"math/rand"
	"sync"
	"testing"

	"burrow/kernel/pagecache/pagecachetest"
)

type fakeFile struct {
	mu    sync.Mutex
	data  []byte
	reads int
	fail  error
	gate  chan struct{} // when set, a read waits for it
}

func (s *fakeFile) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	s.reads++
	gate, fail, data := s.gate, s.fail, s.data
	s.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if fail != nil {
		return 0, fail
	}
	if off >= int64(len(data)) {
		return 0, io.EOF
	}
	n := copy(p, data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (s *fakeFile) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

func content(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func read(t *testing.T, c *Cache, f File, g Gen, src *fakeFile, off int64, n int) []byte {
	t.Helper()
	p := make([]byte, n)
	got, err := c.ReadAt(f, g, src, int64(len(src.data)), p, off)
	if err != nil && err != io.EOF {
		t.Fatalf("ReadAt(%d, %d): %v", off, n, err)
	}
	return p[:got]
}

func TestSecondReadComesFromMemory(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 0)
	src := &fakeFile{data: content(3*PageBytes+100, 1)} // a partial last page
	f := File{c.NewVolume(), 7}
	g := c.Gen(f)
	whole := read(t, c, f, g, src, 0, len(src.data))
	if !bytes.Equal(whole, src.data) {
		t.Fatal("first read differs from the file")
	}
	reads := src.count()
	for _, r := range [][2]int{{0, 10}, {4090, 20}, {3 * PageBytes, 100}, {5, len(src.data)}} {
		if got := read(t, c, f, g, src, int64(r[0]), r[1]); !bytes.Equal(got, src.data[r[0]:min(r[0]+r[1], len(src.data))]) {
			t.Fatalf("read %v differs", r)
		}
	}
	if src.count() != reads {
		t.Fatalf("cached reads went to the file: %d reads, want %d", src.count(), reads)
	}
	if n, err := c.ReadAt(f, g, src, int64(len(src.data)), make([]byte, 4), int64(len(src.data))); n != 0 || err != io.EOF {
		t.Fatalf("read at the end: %d, %v", n, err)
	}
	if p := c.Stats().Pages; p != 4 || fr.Live() != 4 {
		t.Fatalf("%d pages, %d frames; want 4", p, fr.Live())
	}
}

func TestReadAheadReadsInRuns(t *testing.T) {
	c := New(pagecachetest.New(), 0)
	src := &fakeFile{data: content(1<<20, 2)}
	f := File{c.NewVolume(), 1}
	g := c.Gen(f)
	for off := 0; off < len(src.data); off += 1000 { // a program reading in small steps
		read(t, c, f, g, src, int64(off), 1000)
	}
	if n := src.count(); n > 8 { // 1 MiB in windows growing from 64 KiB to 512 KiB
		t.Fatalf("%d reads of the file for 1 MiB in order", n)
	}
}

func TestInvalidateStartsANewGeneration(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 0)
	src := &fakeFile{data: content(2*PageBytes, 3)}
	f := File{c.NewVolume(), 9}
	old := c.Gen(f)
	read(t, c, f, old, src, 0, len(src.data))
	src.data = content(2*PageBytes, 4) // the file is written
	c.Invalidate(f)
	if fr.Live() != 0 {
		t.Fatalf("%d frames still held after Invalidate", fr.Live())
	}
	if got := read(t, c, f, old, src, 0, len(src.data)); !bytes.Equal(got, src.data) {
		t.Fatal("an old-generation read did not read the file")
	}
	if fr.Live() != 0 {
		t.Fatal("an old-generation read cached pages")
	}
	now := c.Gen(f)
	if got := read(t, c, f, now, src, 0, len(src.data)); !bytes.Equal(got, src.data) {
		t.Fatal("a new-generation read differs from the file")
	}
	if fr.Live() != 2 {
		t.Fatalf("%d frames after a new-generation read, want 2", fr.Live())
	}
}

func TestInvalidateVolumeDropsItsFilesOnly(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 0)
	a, b := File{c.NewVolume(), 1}, File{c.NewVolume(), 1}
	sa, sb := &fakeFile{data: content(PageBytes, 5)}, &fakeFile{data: content(PageBytes, 6)}
	ga, gb := c.Gen(a), c.Gen(b)
	read(t, c, a, ga, sa, 0, PageBytes)
	read(t, c, b, gb, sb, 0, PageBytes)
	c.InvalidateVolume(a.Vol)
	if fr.Live() != 1 || c.Gen(a) == ga || c.Gen(b) != gb {
		t.Fatalf("after InvalidateVolume: %d frames, gens %v %v", fr.Live(), c.Gen(a) == ga, c.Gen(b) == gb)
	}
}

func TestLowMemoryRecyclesThenReadsPast(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 1<<20)
	src := &fakeFile{data: content(8*PageBytes, 7)}
	f := File{c.NewVolume(), 1}
	g := c.Gen(f)
	fr.FreeMem = 0 // under the low mark from the start: nothing to cache in
	if got := read(t, c, f, g, src, 0, len(src.data)); !bytes.Equal(got, src.data) || fr.Live() != 0 {
		t.Fatalf("under the low mark: %d frames", fr.Live())
	}
	fr.FreeMem = 1 << 30
	read(t, c, f, g, src, 0, 2*PageBytes)
	held := fr.Live()
	fr.FreeMem = 0 // now only recycling
	if got := read(t, c, f, g, src, 0, len(src.data)); !bytes.Equal(got, src.data) {
		t.Fatal("a recycled read differs")
	}
	if fr.Live() != held {
		t.Fatalf("frames grew under the low mark: %d, was %d", fr.Live(), held)
	}
}

func TestReclaimTrimAndDropAllFreeFrames(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 1<<20)
	src := &fakeFile{data: content(16*PageBytes, 8)}
	f := File{c.NewVolume(), 1}
	read(t, c, f, c.Gen(f), src, 0, len(src.data))
	if got := c.Reclaim(4); got != 4 || fr.Live() != 12 {
		t.Fatalf("Reclaim(4) = %d, %d frames left", got, fr.Live())
	}
	if got := c.Trim(); got != 0 {
		t.Fatalf("Trim above the low mark gave %d", got)
	}
	fr.FreeMem = 0
	if c.Trim(); fr.Live() != 0 {
		t.Fatalf("Trim under the low mark left %d frames", fr.Live())
	}
	read(t, c, f, c.Gen(f), src, 0, len(src.data))
	c.DropAll()
	if fr.Live() != 0 || c.Bytes() != 0 {
		t.Fatalf("DropAll left %d frames, %d bytes", fr.Live(), c.Bytes())
	}
}

func TestAFailedReadCachesNothing(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 0)
	bad := errors.New("disk error")
	src := &fakeFile{data: content(4*PageBytes, 9), fail: bad}
	f := File{c.NewVolume(), 1}
	if _, err := c.ReadAt(f, c.Gen(f), src, int64(len(src.data)), make([]byte, 100), 0); !errors.Is(err, bad) {
		t.Fatalf("err = %v, want the disk's", err)
	}
	if fr.Live() != 0 {
		t.Fatalf("%d frames held after a failed read", fr.Live())
	}
}

func TestInvalidateWhileFilling(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 0)
	src := &fakeFile{data: content(4*PageBytes, 10), gate: make(chan struct{})}
	f := File{c.NewVolume(), 1}
	g := c.Gen(f)
	done := make(chan []byte)
	go func() { p := make([]byte, 100); n, _ := c.ReadAt(f, g, src, int64(len(src.data)), p, 0); done <- p[:n] }()
	for src.count() == 0 {
	}
	c.Invalidate(f) // the file changes under the fill
	close(src.gate)
	if got := <-done; !bytes.Equal(got, src.data[:100]) {
		t.Fatal("the reader's own read differs")
	}
	if fr.Live() != 0 {
		t.Fatalf("%d frames kept from a fill of an old generation", fr.Live())
	}
}

func TestConcurrentReadersSeeTheFile(t *testing.T) {
	fr := pagecachetest.New()
	fr.Limit = 40 // fewer frames than pages: recycling under load
	c := New(fr, 0)
	files := make([]*fakeFile, 4)
	for i := range files {
		files[i] = &fakeFile{data: content(50*PageBytes+i*333, int64(20+i))}
	}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			r := rand.New(rand.NewSource(int64(w)))
			for i := 0; i < 300; i++ {
				k := r.Intn(len(files))
				src, f := files[k], File{1, uint64(k)}
				off, n := r.Intn(len(src.data)), 1+r.Intn(3*PageBytes)
				p := make([]byte, n)
				got, err := c.ReadAt(f, c.Gen(f), src, int64(len(src.data)), p, int64(off))
				if err != nil && err != io.EOF {
					t.Error(err)
					return
				}
				if !bytes.Equal(p[:got], src.data[off:min(off+n, len(src.data))]) {
					t.Errorf("worker %d: read of file %d at %d differs", w, k, off)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	c.DropAll()
	if fr.Live() != 0 {
		t.Fatalf("%d frames leaked", fr.Live())
	}
}
