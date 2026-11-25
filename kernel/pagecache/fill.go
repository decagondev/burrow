package pagecache

// fill.go - reading missing pages from the disk (W33-S01): the run of
// missing pages from the first one a read wants, through the read-ahead
// window, is read with one ReadAt of the file system (so one disk command
// per run of blocks in a row) while the pages wait, marked filling, for
// other readers to wait on. Never holds the cache's lock across the read.

import "io"

// fill reads the run of missing pages from off's page on, caches them, and
// copies what p wants of the run into p.
func (c *Cache) fill(f File, g Gen, src io.ReaderAt, size int64, p []byte, off int64) (int, error) {
	c.mu.Lock()
	if c.genLocked(f) != g {
		c.mu.Unlock()
		return readFull(src, p, off)
	}
	s := c.state(f)
	first := off / PageBytes
	lastPage := (size - 1) / PageBytes
	end := min(lastPage, (off+int64(len(p))-1)/PageBytes+s.window/PageBytes)
	var run []*page
	for idx := first; idx <= end && s.pages[idx] == nil; idx++ {
		pa, ok := c.frameLocked()
		if !ok {
			break
		}
		pg := &page{key: pageKey{f, idx}, pa: pa, ready: make(chan struct{})}
		s.pages[idx] = pg
		run = append(run, pg)
	}
	if len(run) == 0 { // no memory to cache in: read past the cache
		c.mu.Unlock()
		return readFull(src, p, off)
	}
	c.mu.Unlock()

	start := first * PageBytes
	want := min(int64(len(run))*PageBytes, size-start) // the run's bytes that are in the file
	buf := make([]byte, int64(len(run))*PageBytes)
	n, err := src.ReadAt(buf[:want], start)
	if int64(n) == want {
		err = nil
	} else if err == nil || err == io.EOF {
		err = io.ErrUnexpectedEOF // the file is shorter than its size said
	}

	c.mu.Lock()
	keep := err == nil && c.genLocked(f) == g
	for i, pg := range run {
		if !keep || pg.gone {
			if !pg.gone {
				delete(s.pages, pg.key.idx)
			}
			c.fr.PageFree(pg.pa)
			c.nPages--
		} else {
			copy(c.fr.Frame(pg.pa), buf[int64(i)*PageBytes:int64(i+1)*PageBytes])
			pg.ok = true
			pg.elem = c.lru.PushFront(pg)
			c.misses++
		}
		close(pg.ready)
	}
	if keep {
		s.window = min(2*s.window, maxAheadBytes)
	}
	if err != nil {
		c.mu.Unlock()
		return 0, err
	}
	got := copy(p, buf[off-start:want])
	s.next = off + int64(got)
	c.mu.Unlock()
	return got, nil
}

// readFull is a read past the cache: all of p, which ReadAt's caller has
// already cut to the file's size.
func readFull(src io.ReaderAt, p []byte, off int64) (int, error) {
	n, err := src.ReadAt(p, off)
	if n == len(p) {
		return n, nil
	}
	if err == nil || err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}
