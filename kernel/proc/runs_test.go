// runs_test.go - BUG-0275: a run of pages is let go in one call to the
// nucleus, and a file's cached pages are mapped around a fault without
// reading any.
package proc_test

import (
	"bytes"
	"testing"

	"burrow/kernel/pagecache"
	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

func TestBUG0275ARunIsUnmappedInOneCall(t *testing.T) {
	nu := proctest.New()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	const va, pages = 0x5000_0000, 12
	m.Reserve(va, pages*proc.PageSize, proc.ProtWrite, false)
	fill := func() {
		if err := m.CopyOut(va, bytes.Repeat([]byte("x"), pages*proc.PageSize)); err != nil {
			t.Fatal(err)
		}
	}
	fill()
	before := nu.UnmapCalls()
	m.Zero(va+2*proc.PageSize, 4*proc.PageSize) // madvise(MADV_DONTNEED)
	if n := nu.UnmapCalls() - before; n != 1 {
		t.Errorf("MADV_DONTNEED of 4 pages made %d calls to unmap, want 1", n)
	}
	got := make([]byte, pages*proc.PageSize)
	m.CopyIn(va, got)
	want := bytes.Repeat([]byte("x"), len(got))
	clear(want[2*proc.PageSize : 6*proc.PageSize])
	if !bytes.Equal(got, want) {
		t.Error("MADV_DONTNEED did not zero its range and nothing else")
	}
	fill()
	m.Protect(va+5*proc.PageSize, proc.PageSize, 0, true) // PROT_NONE: not mapped, it parts the run
	before = nu.UnmapCalls()
	if err := m.Unmap(va, pages*proc.PageSize); err != nil || m.Mapped(va, 1) {
		t.Fatalf("munmap: %v", err)
	}
	if n := nu.UnmapCalls() - before; n != 2 {
		t.Errorf("munmap around a PROT_NONE page made %d calls to unmap, want 2", n)
	}
	if nu.FramesInUse() != 0 {
		t.Errorf("%d frames still in use", nu.FramesInUse())
	}
}

// presentFile is cachedFile with ext2's CachedRun.
type presentFile struct{ *cachedFile }

func (f presentFile) CachedRun(off int64, pas []uint64, _ bool) *pagecache.Cache {
	f.c.PinPresent(f.f, f.gen, int64(len(f.data)), off, pas)
	return f.c
}

func TestBUG0275CachedNeighboursAreMapped(t *testing.T) {
	nu := proctest.New()
	c := pagecache.New(nu, 0)
	f := presentFile{&cachedFile{c: c, f: pagecache.File{Vol: c.NewVolume(), ID: 1}, data: bytes.Repeat([]byte("0123456789abcdef"), 40*256)}}
	f.gen = c.Gen(f.f)
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	const pages = 40
	m.ReserveFile(fileVA, pages*proc.PageSize, proc.ProtWrite, false, f, 0)
	if m.QuickFill(fileVA, false) || c.Stats().Misses != 0 {
		t.Fatal("a page not in the cache was answered on the dispatcher, or read there")
	}
	one := make([]byte, 1)
	for pg := int64(0); pg < 20; pg++ { // pages 0-19 and the read-ahead after them
		f.ReadAt(one, pg*proc.PageSize)
	}
	misses := c.Stats().Misses
	if !m.QuickFill(fileVA+3*proc.PageSize, false) {
		t.Fatal("a cached page was not answered on the dispatcher")
	}
	for pg := uint64(0); pg < 17; pg++ {
		if _, mapped := nu.PA(m.Space(), fileVA+pg*proc.PageSize); mapped != (pg < 16) {
			t.Errorf("page %d mapped: %v; want the 16 of the window", pg, mapped)
		}
	}
	if prot, _ := nu.Prot(m.Space(), fileVA); prot&proc.ProtWrite != 0 {
		t.Error("the cache's frame is mapped writable")
	}
	if c.Stats().Misses != misses || c.Stats().Pinned != 16 {
		t.Errorf("%d pages read for the neighbours, %d pinned (want 0, 16)", c.Stats().Misses-misses, c.Stats().Pinned)
	}
	if m.FaultIn(fileVA, true) != proc.FaultResume || c.Stats().Pinned != 15 { // a write: its own copy
		t.Errorf("after a write %d pinned, want 15", c.Stats().Pinned)
	}
	if err := m.Close(); err != nil || c.Stats().Pinned != 0 {
		t.Errorf("exit: %v, %d still pinned", err, c.Stats().Pinned)
	}
	c.DropAll()
	if nu.FramesInUse() != 0 {
		t.Errorf("%d frames in use at the end", nu.FramesInUse())
	}
}
