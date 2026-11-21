package block_test

// cache_test.go - block.Cache (W29-S05, BUG-0065): it passes the same
// conformance tests as any disk, a small read is served from memory the
// second time, runs of missing chunks are one command, big reads bypass it,
// writes reach the disk and what is cached, and it never grows past its size.

import (
	"bytes"
	"testing"

	"burrow/kernel/block"
	"burrow/kernel/block/blocktest"
)

// counting is a RAM disk that counts the commands it gets.
type counting struct {
	*block.RAM
	reads, sectorsRead int
}

func (c *counting) ReadSectors(lba uint64, buf []byte) error {
	c.reads++
	c.sectorsRead += len(buf) / c.SectorSize()
	return c.RAM.ReadSectors(lba, buf)
}

func TestCacheConformance(t *testing.T) {
	data := blocktest.Pattern(61, 512) // not a whole number of chunks
	blocktest.Run(t, block.NewCache(block.NewRAM(data, 512), 64<<10), data)
	blocktest.RunWriter(t, block.NewCache(block.NewRAM(make([]byte, 61*512), 512), 64<<10))
	blocktest.RunWriter(t, block.NewCache(block.NewRAM(make([]byte, 61*512), 512), block.CacheChunkBytes)) // one chunk: evicting all the time
}

func TestBUG0065CacheServesSmallReadsAgain(t *testing.T) {
	disk := &counting{RAM: block.NewRAM(blocktest.Pattern(256, 512), 512)}
	c := block.NewCache(disk, 64<<10)
	buf := make([]byte, 512)
	for i := 0; i < 10; i++ {
		if err := c.ReadSectors(9, buf); err != nil {
			t.Fatal(err)
		}
	}
	if disk.reads != 1 || disk.sectorsRead != 8 {
		t.Errorf("ten reads of one sector: %d commands, %d sectors; want 1 command of one chunk (8 sectors)", disk.reads, disk.sectorsRead)
	}
	disk.reads = 0
	if err := c.ReadSectors(16, make([]byte, 24*512)); err != nil { // chunks 2..4, all missing
		t.Fatal(err)
	}
	if disk.reads != 1 {
		t.Errorf("three missing chunks side by side: %d commands, want 1", disk.reads)
	}
	disk.reads = 0
	big := make([]byte, block.CacheBypassBytes+512)
	for i := 0; i < 2; i++ {
		if err := c.ReadSectors(100, big); err != nil {
			t.Fatal(err)
		}
	}
	if disk.reads != 2 {
		t.Errorf("a big read twice: %d commands, want 2 (not cached)", disk.reads)
	}
}

func TestCacheWritesThrough(t *testing.T) {
	ram := block.NewRAM(make([]byte, 64*512), 512)
	c := block.NewCache(ram, 64<<10)
	before := make([]byte, 1024)
	c.ReadSectors(3, before) // chunk 0 cached
	data := bytes.Repeat([]byte{0xAB}, 2048)
	if err := c.WriteSectors(6, data); err != nil { // crosses into chunk 1, not cached
		t.Fatal(err)
	}
	onDisk, viaCache := make([]byte, 2048), make([]byte, 2048)
	ram.ReadSectors(6, onDisk)
	c.ReadSectors(6, viaCache)
	if !bytes.Equal(onDisk, data) || !bytes.Equal(viaCache, data) {
		t.Errorf("a write did not reach the disk (%v) or the cache (%v)", bytes.Equal(onDisk, data), bytes.Equal(viaCache, data))
	}
	if err := c.Flush(); err != nil {
		t.Errorf("Flush: %v", err)
	}
}

func TestCacheStaysInItsSize(t *testing.T) {
	disk := &counting{RAM: block.NewRAM(blocktest.Pattern(512, 512), 512)}
	c := block.NewCache(disk, 2*block.CacheChunkBytes)
	buf := make([]byte, 512)
	for _, lba := range []uint64{0, 8, 16, 0} { // chunk 0 is evicted by the third
		c.ReadSectors(lba, buf)
	}
	if disk.reads != 4 {
		t.Errorf("a cache of two chunks read chunks 0, 1, 2, 0 with %d commands, want 4", disk.reads)
	}
	disk.reads = 0
	c.ReadSectors(16, buf) // chunk 2 is still there
	if disk.reads != 0 {
		t.Errorf("the most recent chunk was evicted")
	}
}

func TestCacheReadOnly(t *testing.T) {
	c := block.NewCache(readOnly{block.NewRAM(make([]byte, 8*512), 512)}, 64<<10)
	if err := c.WriteSectors(0, make([]byte, 512)); err != block.ErrReadOnly {
		t.Errorf("a write to a read-only disk: %v", err)
	}
}

type readOnly struct{ d block.Device }

func (r readOnly) SectorSize() int                        { return r.d.SectorSize() }
func (r readOnly) Sectors() uint64                        { return r.d.Sectors() }
func (r readOnly) ReadSectors(lba uint64, b []byte) error { return r.d.ReadSectors(lba, b) }
