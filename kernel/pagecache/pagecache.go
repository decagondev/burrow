// Package pagecache keeps the pages of files read from a disk (W33-S01), so
// a file is read once and every later read is a copy from memory: a GTK
// program's start read 72 MB of libraries from ext2 every time (2.2 s to
// its first frame; 0.4 s with the same libraries in /tmp). A page is 4 KiB
// of one file in one frame from the nucleus (W33-S02 will map these frames
// into programs). File systems read through ReadAt with the file's
// generation, taken when the file was opened; a change to the file
// (Invalidate) or to its volume (InvalidateVolume) starts a new generation
// and drops its pages, and a reader with an old generation reads from the
// disk and caches nothing, so a page in the cache is always the file as it
// is now. Reads in order grow a read-ahead window. The cache stops growing
// while free memory is under its low mark and gives pages back on request
// (Reclaim, Trim). It never writes a file. Docs:
// docs/04-plan/waves/WAVE-33-file-cache.md.
package pagecache

import (
	"container/list"
	"io"
	"sync"
)

// PageBytes is one cached page: a frame.
const PageBytes = 4096

const (
	minAheadBytes = 64 << 10  // the read-ahead window after a jump (fault-around's size)
	maxAheadBytes = 512 << 10 // its size after reads in order
)

// Frames is where pages live: the nucleus's frame allocator (proc.Nucleus
// has these methods).
type Frames interface {
	PageAlloc() (uint64, error)
	PageFree(pa uint64)
	Frame(pa uint64) []byte
	MemInfo() (totalBytes, freeBytes uint64)
}

// File names a file: its volume (NewVolume) and an id unique on it while
// the file exists (an inode number).
type File struct{ Vol, ID uint64 }

// Gen is a file's generation: a reader passes the one it took at open.
type Gen struct{ vol, file uint64 }

type pageKey struct {
	f   File
	idx int64
}

type page struct {
	key   pageKey
	pa    uint64
	ready chan struct{} // closed when the fill ended
	ok    bool          // filled (false while filling or after a failed fill)
	gone  bool          // dropped while filling or pinned: the filler or the last Unpin frees the frame
	elem  *list.Element // in lru once filled, while not pinned
	pins  int           // mappings that hold it (pin.go, W33-S02)
}

type fileState struct {
	gen    uint64
	pages  map[int64]*page
	next   int64 // where a read in order would start
	window int64 // read-ahead bytes
}

// Cache is the page cache of every volume.
type Cache struct {
	mu       sync.Mutex
	fr       Frames
	lowBytes uint64 // grow only while more than this is free
	files    map[File]*fileState
	vols     map[uint64]uint64 // volume -> generation
	nextVol  uint64
	lru      list.List // filled pages, oldest at the back
	nPages   int
	byPA     map[uint64]*page // pinned pages by frame (pin.go)
	hits     uint64
	misses   uint64
}

// New is an empty cache over fr that grows while more than lowBytes of
// memory are free.
func New(fr Frames, lowBytes uint64) *Cache {
	return &Cache{fr: fr, lowBytes: lowBytes, files: map[File]*fileState{}, vols: map[uint64]uint64{}, byPA: map[uint64]*page{}}
}

// NewVolume is a fresh volume number for a mounted file system.
func (c *Cache) NewVolume() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextVol++
	return c.nextVol
}

// Gen is f's generation now; take it when the file is opened.
func (c *Cache) Gen(f File) Gen {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.genLocked(f)
}

func (c *Cache) genLocked(f File) Gen {
	g := Gen{vol: c.vols[f.Vol]}
	if s := c.files[f]; s != nil {
		g.file = s.gen
	}
	return g
}

// Invalidate starts a new generation of f and drops its pages: call it
// when f's data changes, before and after the change.
func (c *Cache) Invalidate(f File) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.state(f)
	s.gen++
	c.dropFileLocked(s)
}

// InvalidateVolume starts a new generation of every file of vol and drops
// their pages (FAT, whose files have no stable number: any write).
func (c *Cache) InvalidateVolume(vol uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vols[vol]++
	for f, s := range c.files {
		if f.Vol == vol {
			c.dropFileLocked(s)
		}
	}
}

func (c *Cache) state(f File) *fileState {
	s := c.files[f]
	if s == nil {
		s = &fileState{pages: map[int64]*page{}, window: minAheadBytes}
		c.files[f] = s
	}
	return s
}

// dropFileLocked drops every page of s.
func (c *Cache) dropFileLocked(s *fileState) {
	for _, p := range s.pages {
		c.dropLocked(s, p)
	}
}

// dropLocked takes p out of the cache; its frame is freed now, or by its
// filler when the fill ends.
func (c *Cache) dropLocked(s *fileState, p *page) {
	delete(s.pages, p.key.idx)
	if p.elem != nil {
		c.lru.Remove(p.elem)
		p.elem = nil
	}
	if p.ok && p.pins == 0 {
		c.fr.PageFree(p.pa)
		c.nPages--
	} else {
		p.gone = true // its filler, or its last Unpin, frees it
	}
}

// Bytes is how much the cache holds.
func (c *Cache) Bytes() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return uint64(c.nPages) * PageBytes
}

// Stats are the cache's counts since boot.
type Stats struct {
	Pages          int
	Pinned         int    // pages mappings hold
	Hits, Misses   uint64 // pages copied out, pages read from a disk
	Files, Volumes int
}

// Stats counts what the cache holds and has done.
func (c *Cache) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Stats{Pages: c.nPages, Pinned: len(c.byPA), Hits: c.hits, Misses: c.misses, Files: len(c.files), Volumes: int(c.nextVol)}
}

// DropAll empties the cache (drop_caches); generations are kept.
func (c *Cache) DropAll() {
	c.Reclaim(-1)
}

// Reclaim gives back up to n of the oldest pages (all, for n < 0) and says
// how many it gave: a program's allocation that found memory short.
func (c *Cache) Reclaim(n int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reclaimLocked(n)
}

func (c *Cache) reclaimLocked(n int) int {
	got := 0
	for e := c.lru.Back(); e != nil && (n < 0 || got < n); {
		prev := e.Prev()
		p := e.Value.(*page)
		c.dropLocked(c.files[p.key.f], p)
		got++
		e = prev
	}
	return got
}

// Trim gives back the oldest pages until more than the low mark is free,
// or the cache is empty (the syncer calls it every few seconds).
func (c *Cache) Trim() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	got := 0
	for c.lru.Len() > 0 {
		_, free := c.fr.MemInfo()
		if free > c.lowBytes {
			break
		}
		got += c.reclaimLocked(256)
	}
	return got
}

// frameLocked is a zeroed frame for a new page: a fresh one while memory is
// above the low mark, else the oldest page's; false when there is neither.
func (c *Cache) frameLocked() (uint64, bool) {
	if _, free := c.fr.MemInfo(); free > c.lowBytes {
		if pa, err := c.fr.PageAlloc(); err == nil {
			c.nPages++
			return pa, true
		}
	}
	e := c.lru.Back()
	if e == nil {
		return 0, false
	}
	p := e.Value.(*page)
	s := c.files[p.key.f]
	delete(s.pages, p.key.idx)
	c.lru.Remove(e)
	p.elem = nil
	clear(c.fr.Frame(p.pa))
	return p.pa, true
}

// ReadAt reads len(p) bytes of f at off through the cache. src reads the
// file, which is size bytes long in generation g; with a g that is not f's
// now, it reads from src and caches nothing.
func (c *Cache) ReadAt(f File, g Gen, src io.ReaderAt, size int64, p []byte, off int64) (int, error) {
	if off >= size {
		return 0, io.EOF
	}
	want := p[:min(int64(len(p)), size-off)]
	done := 0
	for done < len(want) {
		n, err := c.readSome(f, g, src, size, want[done:], off+int64(done))
		done += n
		if err != nil {
			return done, err
		}
	}
	if done < len(p) {
		return done, io.EOF
	}
	return done, nil
}

// readSome copies what is cached from off on, starting a fill for the first
// page that is missing and waiting for one that is filling; it returns
// after making progress or with an error.
func (c *Cache) readSome(f File, g Gen, src io.ReaderAt, size int64, p []byte, off int64) (int, error) {
	c.mu.Lock()
	if c.genLocked(f) != g {
		c.mu.Unlock()
		return readFull(src, p, off)
	}
	s := c.state(f)
	if off != s.next {
		s.window = minAheadBytes
	}
	done := 0
	for done < len(p) {
		at := off + int64(done)
		pg := s.pages[at/PageBytes]
		if pg == nil || !pg.ok {
			if done > 0 { // progress: the caller comes back for the rest, in order
				s.next = at
				c.mu.Unlock()
				return done, nil
			}
		}
		switch {
		case pg == nil:
			c.mu.Unlock()
			return c.fill(f, g, src, size, p, off)
		case !pg.ok:
			ready := pg.ready
			c.mu.Unlock()
			<-ready
			return 0, nil
		}
		in := at % PageBytes
		n := copy(p[done:], c.fr.Frame(pg.pa)[in:])
		if pg.elem != nil { // pinned pages are out of the LRU
			c.lru.MoveToFront(pg.elem)
		}
		c.hits++
		done += n
	}
	s.next = off + int64(done)
	c.mu.Unlock()
	return done, nil
}
