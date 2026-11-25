package pagecache

// pin_test.go - pages held for mappings (W33-S02).

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"burrow/kernel/pagecache/pagecachetest"
)

func TestPinnedPagesSurviveEvictionAndReclaim(t *testing.T) {
	fr := pagecachetest.New()
	fr.Limit = 4 // four frames: the cache must recycle around the pinned page
	c := New(fr, 0)
	src := &fakeFile{data: content(16*PageBytes, 30)}
	f := File{c.NewVolume(), 1}
	g := c.Gen(f)
	pa, err := c.Pin(f, g, src, int64(len(src.data)), 2*PageBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fr.Frame(pa), src.data[2*PageBytes:3*PageBytes]) {
		t.Fatal("the pinned frame is not the file's page")
	}
	read(t, c, f, g, src, 0, len(src.data)) // the rest of the file through three frames
	c.Reclaim(-1)
	c.DropAll()
	if !bytes.Equal(fr.Frame(pa), src.data[2*PageBytes:3*PageBytes]) || c.Stats().Pinned != 1 {
		t.Fatal("eviction, Reclaim or DropAll took the pinned page")
	}
	c.Ref(pa) // a fork
	c.Unpin(pa)
	if c.Stats().Pinned != 1 {
		t.Fatal("one holder left, but the page is no longer pinned")
	}
	c.Unpin(pa)
	if c.Stats().Pinned != 0 || fr.Live() != 1 {
		t.Fatalf("after the last Unpin: %d pinned, %d frames (want the page back in the LRU)", c.Stats().Pinned, fr.Live())
	}
	c.DropAll()
	if fr.Live() != 0 {
		t.Fatalf("%d frames after DropAll", fr.Live())
	}
}

func TestAPageDroppedWhilePinnedIsFreedAtTheLastUnpin(t *testing.T) {
	fr := pagecachetest.New()
	c := New(fr, 0)
	src := &fakeFile{data: content(4*PageBytes, 31)}
	f := File{c.NewVolume(), 1}
	g := c.Gen(f)
	pa, err := c.Pin(f, g, src, int64(len(src.data)), 0)
	if err != nil {
		t.Fatal(err)
	}
	old := append([]byte(nil), fr.Frame(pa)...)
	held := fr.Live()
	c.Invalidate(f) // the file is written while a program maps its page
	if !bytes.Equal(fr.Frame(pa), old) {
		t.Fatal("a mapped frame changed under its mapping")
	}
	if fr.Live() != 1 || held < 1 {
		t.Fatalf("%d frames while the dropped page is still mapped, want 1", fr.Live())
	}
	if _, err := c.Pin(f, g, src, int64(len(src.data)), 0); !errors.Is(err, ErrNoPage) {
		t.Fatalf("pinning with the old generation: %v, want ErrNoPage", err)
	}
	c.Unpin(pa)
	if fr.Live() != 0 {
		t.Fatalf("%d frames after the last Unpin of a dropped page", fr.Live())
	}
}

func TestPinPastTheEndAndUnaligned(t *testing.T) {
	c := New(pagecachetest.New(), 0)
	src := &fakeFile{data: content(PageBytes+10, 32)}
	f := File{c.NewVolume(), 1}
	g := c.Gen(f)
	if _, err := c.Pin(f, g, src, int64(len(src.data)), 2*PageBytes); err != io.EOF {
		t.Fatalf("past the end: %v, want EOF", err)
	}
	if _, err := c.Pin(f, g, src, int64(len(src.data)), 100); !errors.Is(err, ErrNoPage) {
		t.Fatalf("unaligned: %v, want ErrNoPage", err)
	}
	pa, err := c.Pin(f, g, src, int64(len(src.data)), PageBytes) // the partial last page: zeros after the end
	if err != nil {
		t.Fatal(err)
	}
	fr := c.fr.(*pagecachetest.Frames)
	if !bytes.Equal(fr.Frame(pa)[:10], src.data[PageBytes:]) || !bytes.Equal(fr.Frame(pa)[10:], make([]byte, PageBytes-10)) {
		t.Fatal("the last page is not the file's tail and zeros")
	}
}

func TestNoFramesMeansNoPin(t *testing.T) {
	fr := pagecachetest.New()
	fr.FreeMem = 0 // under the low mark, and nothing to recycle
	c := New(fr, 1<<20)
	src := &fakeFile{data: content(2*PageBytes, 33)}
	f := File{c.NewVolume(), 1}
	if _, err := c.Pin(f, c.Gen(f), src, int64(len(src.data)), 0); !errors.Is(err, ErrNoPage) {
		t.Fatalf("without frames: %v, want ErrNoPage", err)
	}
}
