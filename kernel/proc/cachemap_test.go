package proc_test

// cachemap_test.go - file pages mapped from the page cache (W33-S02): the
// mapping is the cache's frame, fork shares it, a write or CopyOut copies
// it and leaves the cache's untouched, and exit or unmap gives it back.

import (
	"bytes"
	"testing"

	"burrow/kernel/pagecache"
	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

// cachedFile is a file read through a page cache, as ext2's files are.
type cachedFile struct {
	c    *pagecache.Cache
	f    pagecache.File
	gen  pagecache.Gen
	data []byte
}

func (f *cachedFile) ReadAt(p []byte, off int64) (int, error) {
	return f.c.ReadAt(f.f, f.gen, bytes.NewReader(f.data), int64(len(f.data)), p, off)
}

func (f *cachedFile) CachedPage(off int64) (*pagecache.Cache, uint64, error) {
	pa, err := f.c.Pin(f.f, f.gen, bytes.NewReader(f.data), int64(len(f.data)), off)
	return f.c, pa, err
}

func cachedRig(t *testing.T) (*proctest.Fake, *pagecache.Cache, *cachedFile) {
	t.Helper()
	nu := proctest.New()
	c := pagecache.New(nu, 0)
	f := &cachedFile{c: c, f: pagecache.File{Vol: c.NewVolume(), ID: 1}, data: bigFile()}
	f.gen = c.Gen(f.f)
	return nu, c, f
}

const fileVA = 0x40000000

func TestMappedFilePagesAreTheCachesFrames(t *testing.T) {
	nu, c, f := cachedRig(t)
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ReserveFile(fileVA, 4*proc.PageSize, proc.ProtWrite, false, f, 0); err != nil {
		t.Fatal(err)
	}
	if m.FaultIn(fileVA+proc.PageSize, false) != proc.FaultResume {
		t.Fatal("a read fault in the mapping did not resume")
	}
	pa, ok := nu.PA(m.Space(), fileVA+proc.PageSize)
	if !ok || !bytes.Equal(nu.Frame(pa), bigFile()[proc.PageSize:2*proc.PageSize]) || c.Stats().Pinned != 1 {
		t.Fatalf("page 1: mapped %v, pinned %d", ok, c.Stats().Pinned)
	}
	if prot, _ := nu.Prot(m.Space(), fileVA+proc.PageSize); prot&proc.ProtWrite != 0 {
		t.Fatal("the cache's frame is mapped writable")
	}

	kid, err := m.Clone() // fork: the child maps the same frame
	if err != nil {
		t.Fatal(err)
	}
	if kpa, _ := nu.PA(kid.Space(), fileVA+proc.PageSize); kpa != pa {
		t.Fatal("the child does not share the cache's frame")
	}

	if m.FaultIn(fileVA+proc.PageSize, true) != proc.FaultResume { // a write: a copy of its own
		t.Fatal("a write fault did not resume")
	}
	if own, _ := nu.PA(m.Space(), fileVA+proc.PageSize); own == pa {
		t.Fatal("the write was let into the cache's frame")
	}
	if err := kid.CopyOut(fileVA+proc.PageSize, []byte("xx")); err != nil { // the kernel writing: a copy too
		t.Fatal(err)
	}
	if !bytes.Equal(nu.Frame(pa), bigFile()[proc.PageSize:2*proc.PageSize]) {
		t.Fatal("the cache's frame changed")
	}
	if c.Stats().Pinned != 0 {
		t.Fatalf("%d pages still pinned after both copied", c.Stats().Pinned)
	}

	m.FaultIn(fileVA, false)
	kid.FaultIn(fileVA, false)
	for _, x := range []*proc.Mem{m, kid} {
		if err := x.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if c.Stats().Pinned != 0 {
		t.Fatalf("%d pages pinned after exit", c.Stats().Pinned)
	}
	c.DropAll()
	if nu.FramesInUse() != 0 {
		t.Fatalf("%d frames in use after exit and DropAll", nu.FramesInUse())
	}
}

func TestUnmapUnpinsAndAChangedFileIsCopied(t *testing.T) {
	nu, c, f := cachedRig(t)
	m, _ := proc.NewMem(nu)
	m.ReserveFile(fileVA, 4*proc.PageSize, 0, false, f, 0)
	m.FaultIn(fileVA, false)
	if err := m.Unmap(fileVA, 4*proc.PageSize); err != nil || c.Stats().Pinned != 0 {
		t.Fatalf("unmap: %v, %d pinned", err, c.Stats().Pinned)
	}
	c.Invalidate(f.f) // written since it was opened: f.gen is old now
	m.ReserveFile(fileVA, 4*proc.PageSize, 0, false, f, 0)
	if m.FaultIn(fileVA+2*proc.PageSize, false) != proc.FaultResume {
		t.Fatal("a fault on a changed file did not resume")
	}
	got := make([]byte, 3)
	m.CopyIn(fileVA+2*proc.PageSize, got)
	if string(got) != "CCC" || c.Stats().Pinned != 0 {
		t.Fatalf("a changed file's page: %q, %d pinned (want a copy)", got, c.Stats().Pinned)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}
