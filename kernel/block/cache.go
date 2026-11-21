package block

// cache.go - a write-through cache of a disk's small reads (W29-S05,
// BUG-0065). ext2 reads its metadata (inodes, directory and indirect
// blocks) from the disk every time, about 40 reads for each small file
// written, and a command to QEMU's IDE disk costs milliseconds: pip
// unpacking itself on an ext2 home took ten minutes. Cache keeps the
// chunks small reads touch (CacheChunkBytes each, least recently used out
// first); a read
// bigger than CacheBypassBytes (file data) goes to the disk and leaves the
// cache alone. Writes go to the disk first and then into any cached chunk
// they overlap, so the disk and the cache never differ: Flush means what it
// meant. It must never be put under a disk something else writes to
// without going through it. Docs: docs/living/BUGS_AND_MITIGATIONS.md
// (BUG-0065).

import (
	"container/list"
	"errors"
	"sync"
)

const (
	CacheChunkBytes  = 4096     // what one cached read fetches and keeps
	CacheBypassBytes = 64 << 10 // reads bigger than this are not cached
)

// Cache is a Device (and, over a Writer, a Writer) that keeps small reads.
type Cache struct {
	d         Device
	w         Writer // nil: read-only
	perChunk  uint64 // sectors per chunk
	maxChunks int

	mu     sync.Mutex
	chunks map[uint64]*list.Element // chunk index -> its entry in lru
	lru    *list.List               // front: most recently used
}

type chunk struct {
	index uint64
	data  []byte // a whole chunk, or less at the end of the disk
}

// NewCache caches up to sizeBytes of d's small reads.
func NewCache(d Device, sizeBytes int) *Cache {
	per := uint64(max(1, CacheChunkBytes/d.SectorSize()))
	c := &Cache{d: d, perChunk: per, maxChunks: max(1, sizeBytes/CacheChunkBytes),
		chunks: map[uint64]*list.Element{}, lru: list.New()}
	c.w, _ = d.(Writer)
	return c
}

func (c *Cache) SectorSize() int { return c.d.SectorSize() }
func (c *Cache) Sectors() uint64 { return c.d.Sectors() }

// ReadSectors serves buf from cached chunks, reading each run of missing
// chunks from the disk in one command.
func (c *Cache) ReadSectors(lba uint64, buf []byte) error {
	if err := CheckRange(c, lba, buf); err != nil {
		return err
	}
	if len(buf) > CacheBypassBytes {
		return c.d.ReadSectors(lba, buf)
	}
	ss := uint64(c.d.SectorSize())
	end := lba + uint64(len(buf))/ss
	c.mu.Lock()
	defer c.mu.Unlock()
	first, last := lba/c.perChunk, (end-1)/c.perChunk
	chunkBytes := c.perChunk * ss
	for i := first; i <= last; {
		if e, ok := c.chunks[i]; ok {
			c.lru.MoveToFront(e)
			copyChunk(buf, lba*ss, e.Value.(*chunk).data, i*chunkBytes)
			i++
			continue
		}
		j := i // a run of missing chunks: i..j-1
		for j <= last {
			if _, ok := c.chunks[j]; ok {
				break
			}
			j++
		}
		data, err := c.fill(i, j)
		if err != nil {
			return err
		}
		copyChunk(buf, lba*ss, data, i*chunkBytes)
		i = j
	}
	return nil
}

// fill reads chunks [from, to) from the disk (fewer sectors at its end),
// keeps them, and returns what it read.
func (c *Cache) fill(from, to uint64) ([]byte, error) {
	ss := uint64(c.d.SectorSize())
	start, stop := from*c.perChunk, min(to*c.perChunk, c.d.Sectors())
	data := make([]byte, (stop-start)*ss)
	if err := c.d.ReadSectors(start, data); err != nil {
		return nil, err
	}
	chunkBytes := c.perChunk * ss
	for i := from; i < to; i++ {
		off := (i - from) * chunkBytes
		ch := &chunk{index: i, data: data[off:min(off+chunkBytes, uint64(len(data)))]}
		c.chunks[i] = c.lru.PushFront(ch)
	}
	for c.lru.Len() > c.maxChunks {
		old := c.lru.Remove(c.lru.Back()).(*chunk)
		delete(c.chunks, old.index)
	}
	return data, nil
}

// copyChunk copies the overlap of dst (at byte dstOff of the disk) and src
// (at byte srcOff) into dst.
func copyChunk(dst []byte, dstOff uint64, src []byte, srcOff uint64) {
	lo, hi := max(dstOff, srcOff), min(dstOff+uint64(len(dst)), srcOff+uint64(len(src)))
	if lo < hi {
		copy(dst[lo-dstOff:hi-dstOff], src[lo-srcOff:hi-srcOff])
	}
}

// ErrReadOnly is a write to a Cache over a Device that is not a Writer.
var ErrReadOnly = errors.New("block: the cached disk is read-only")

// WriteSectors writes buf to the disk, then into the chunks it overlaps.
func (c *Cache) WriteSectors(lba uint64, buf []byte) error {
	if c.w == nil {
		return ErrReadOnly
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.w.WriteSectors(lba, buf); err != nil {
		c.forget(lba, buf) // the disk may hold part of it: read it again
		return err
	}
	ss := uint64(c.d.SectorSize())
	if len(buf) == 0 {
		return nil
	}
	end := lba + uint64(len(buf))/ss
	for i := lba / c.perChunk; i <= (end-1)/c.perChunk; i++ {
		if e, ok := c.chunks[i]; ok {
			ch := e.Value.(*chunk)
			copyChunk(ch.data, i*c.perChunk*ss, buf, lba*ss)
		}
	}
	return nil
}

// forget drops the chunks buf overlaps.
func (c *Cache) forget(lba uint64, buf []byte) {
	ss := uint64(c.d.SectorSize())
	end := lba + max(1, uint64(len(buf))/ss)
	for i := lba / c.perChunk; i <= (end-1)/c.perChunk; i++ {
		if e, ok := c.chunks[i]; ok {
			c.lru.Remove(e)
			delete(c.chunks, i)
		}
	}
}

// Flush flushes the disk: the cache holds nothing the disk lacks.
func (c *Cache) Flush() error {
	if c.w == nil {
		return ErrReadOnly
	}
	return c.w.Flush()
}
