package block_test

// cachewb_test.go - W47-S02: a write-back Cache passes the writer's
// conformance tests, keeps small writes until Flush and writes them in
// merged runs, never evicts a dirty chunk, writes early past its cap,
// overlays big reads, keeps what a partial write does not cover, and keeps
// a chunk dirty when its write fails; a big read a flush overtakes reads
// again (BUG-0198).

import (
	"bytes"
	"errors"
	"testing"

	"burrow/kernel/block"
	"burrow/kernel/block/blocktest"
)

// writes is a RAM disk that counts writes and can fail them.
type writes struct {
	*block.RAM
	n    int
	fail bool
}

func (w *writes) WriteSectors(lba uint64, buf []byte) error {
	if w.fail {
		return errors.New("write failed")
	}
	w.n++
	return w.RAM.WriteSectors(lba, buf)
}

func newWB(sectors int, cacheBytes, dirtyBytes int) (*block.Cache, *writes) {
	w := &writes{RAM: block.NewRAM(make([]byte, sectors*512), 512)}
	return block.NewWriteBackCache(w, cacheBytes, dirtyBytes), w
}

func TestWriteBackConformance(t *testing.T) {
	c, _ := newWB(61, 64<<10, 64<<10)
	blocktest.RunWriter(t, c)
	c, _ = newWB(61, block.CacheChunkBytes, block.CacheChunkBytes) // evicting and writing early all the time
	blocktest.RunWriter(t, c)
}

func TestWriteBackWaitsForFlush(t *testing.T) {
	c, w := newWB(64, 64<<10, 64<<10)
	data := bytes.Repeat([]byte{0xCD}, 3*block.CacheChunkBytes) // chunks 1-3, whole
	if err := c.WriteSectors(8, data); err != nil {
		t.Fatal(err)
	}
	c.WriteSectors(40, data[:512]) // chunk 5, in part
	onDisk := make([]byte, len(data))
	w.RAM.ReadSectors(8, onDisk)
	if w.n != 0 || bytes.Equal(onDisk, data) {
		t.Fatalf("small writes reached the disk before Flush (%d commands)", w.n)
	}
	viaCache := make([]byte, len(data))
	c.ReadSectors(8, viaCache)
	if !bytes.Equal(viaCache, data) {
		t.Error("the cache does not read back what was written")
	}
	if c.Dirty() != 4*block.CacheChunkBytes {
		t.Errorf("Dirty = %d, want four chunks", c.Dirty())
	}
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	w.RAM.ReadSectors(8, onDisk)
	if !bytes.Equal(onDisk, data) || w.n != 2 || c.Dirty() != 0 {
		t.Errorf("Flush: on disk %v, %d commands (want 2: chunks 1-3 merged, then 5), dirty %d",
			bytes.Equal(onDisk, data), w.n, c.Dirty())
	}
}

func TestWriteBackKeepsDirtyChunks(t *testing.T) {
	c, w := newWB(64, block.CacheChunkBytes, 64<<10) // room for one chunk
	data := bytes.Repeat([]byte{0x5A}, 512)
	c.WriteSectors(0, data)
	buf := make([]byte, 512)
	for lba := uint64(8); lba < 64; lba += 8 { // reads that evict
		c.ReadSectors(lba, buf)
	}
	c.Flush()
	w.RAM.ReadSectors(0, buf)
	if !bytes.Equal(buf, data) {
		t.Error("a dirty chunk was evicted before it was written")
	}
}

func TestWriteBackPartialChunk(t *testing.T) {
	c, w := newWB(16, 64<<10, 64<<10)
	w.RAM.WriteSectors(0, bytes.Repeat([]byte{1}, 8*512))
	c.WriteSectors(2, bytes.Repeat([]byte{2}, 512))
	c.Flush()
	got := make([]byte, 8*512)
	w.RAM.ReadSectors(0, got)
	want := bytes.Repeat([]byte{1}, 8*512)
	copy(want[2*512:], bytes.Repeat([]byte{2}, 512))
	if !bytes.Equal(got, want) {
		t.Error("a write into part of a chunk lost the rest of the chunk")
	}
}

func TestWriteBackCap(t *testing.T) {
	c, w := newWB(64, 64<<10, 2*block.CacheChunkBytes)
	for _, lba := range []uint64{0, 16, 32} { // three chunks, not neighbours
		c.WriteSectors(lba, make([]byte, 512))
	}
	if w.n != 3 || c.Dirty() != 0 {
		t.Errorf("past the cap: %d commands, %d bytes dirty; want 3 and 0", w.n, c.Dirty())
	}
}

func TestWriteBackOverlaysBigReads(t *testing.T) {
	c, _ := newWB(512, 64<<10, 64<<10)
	data := bytes.Repeat([]byte{0x77}, 512)
	c.WriteSectors(100, data)
	big := make([]byte, block.CacheBypassBytes+512) // read past the cache
	if err := c.ReadSectors(0, big); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(big[100*512:101*512], data) {
		t.Error("a big read missed a write the cache holds")
	}
}

func TestWriteBackFailedWriteStaysDirty(t *testing.T) {
	c, w := newWB(64, 64<<10, 64<<10)
	data := bytes.Repeat([]byte{9}, 512)
	c.WriteSectors(8, data)
	w.fail = true
	if err := c.Flush(); err == nil {
		t.Fatal("Flush hid a failed write")
	}
	w.fail = false
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 512)
	w.RAM.ReadSectors(8, got)
	if !bytes.Equal(got, data) {
		t.Error("a chunk whose write failed was not written again")
	}
}

// flushMidRead is a disk whose big reads let a flush run after the data is
// read and before the cache overlays it, as the syncer can.
type flushMidRead struct {
	*writes
	c    *block.Cache
	once bool
}

func (d *flushMidRead) ReadSectors(lba uint64, buf []byte) error {
	err := d.RAM.ReadSectors(lba, buf)
	if len(buf) > block.CacheBypassBytes && !d.once {
		d.once = true
		d.c.Flush()
	}
	return err
}

// BUG-0198: a file appended into its last block (a dirty chunk) and read
// back in one big read while the syncer flushed came back with the old
// block: go's build cache kept an archive whose assembly was zeros.
func TestBUG0198BigReadDuringFlush(t *testing.T) {
	d := &flushMidRead{writes: &writes{RAM: block.NewRAM(make([]byte, 512*512), 512)}}
	c := block.NewWriteBackCache(d, 64<<10, 64<<10)
	d.c = c
	data := bytes.Repeat([]byte{0x5a}, 512)
	if err := c.WriteSectors(100, data); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, block.CacheBypassBytes+512)
	if err := c.ReadSectors(0, big); err != nil {
		t.Fatal(err)
	}
	if !d.once {
		t.Fatal("the flush did not run during the read")
	}
	if !bytes.Equal(big[100*512:101*512], data) {
		t.Error("a big read lost a write a flush wrote while it read")
	}
}
