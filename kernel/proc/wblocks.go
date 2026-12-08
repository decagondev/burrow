package proc

// wblocks.go - an open file's contents on a file system that writes in
// place (W33-S03, fsattr.BlockFile: ext2). They hold only the pages that
// changed since the last write-back, each a whole 4 KiB page (read from the
// file the first time it is written), and the file's size; reads take the
// changed pages and the file system's for the rest. Write-back sends the
// changed pages in runs of pages in a row, clipped to the size, after
// shrinking the file first if it got shorter and before growing it if it
// got longer: when more than wblockDirtyMax is waiting, at fsync, at the
// last close, from the syncer every few seconds (System.FlushWrites), and
// before a truncation. A write-back that fails (a full disk) fails the
// next write until one succeeds, so a writer sees ENOSPC rather than
// filling memory (BUG-0128). So a big file is neither held whole in the kernel's
// memory nor written whole, and has no size cap but the disk's. Contents
// about to be unlinked or replaced are read whole into memory first
// (detachLocked), as whole-file contents already are, so a freed inode is
// never written, unless the file system keeps it until its last close
// (ext2 since W45-S04). c.mu guards everything here. Docs: WAVE-33-file-cache.md.

import (
	"io"
	"sort"

	"burrow/kernel/fsattr"
)

// wblockDirtyMax: changed bytes an open file holds before writing them back.
const wblockDirtyMax = 8 << 20

// blockState is the in-place part of contents (nil for whole-file contents).
type blockState struct {
	f     fsattr.BlockFile
	size  int64            // the file's size as the descriptions see it
	disk  int64            // its size on the file system at the last write-back
	pages map[int64][]byte // changed pages, by page index
}

func newBlockState(f fsattr.BlockFile) (*blockState, error) {
	n, err := f.Size()
	if err != nil {
		return nil, err
	}
	return &blockState{f: f, size: n, disk: n, pages: map[int64][]byte{}}, nil
}

// sizeLocked is the file's size now.
func (c *contents) sizeLocked() int64 {
	if c.sh != nil { // W43-S01
		return c.shSize()
	}
	if c.blk != nil {
		return c.blk.size
	}
	return int64(len(c.data))
}

// readAtLocked reads b at off: short, with io.EOF, at the end.
func (c *contents) readAtLocked(b []byte, off int64) (int, error) {
	if c.sh != nil { // W43-S01
		return c.shRead(b, off)
	}
	size := c.sizeLocked()
	if off >= size {
		return 0, io.EOF
	}
	want := b[:min(int64(len(b)), size-off)]
	if c.blk == nil {
		copy(want, c.data[off:])
	} else if err := c.blk.read(want, off); err != nil {
		return 0, err
	}
	if len(want) < len(b) {
		return len(want), io.EOF
	}
	return len(want), nil
}

// read fills b (inside the size) from the changed pages and the file.
func (s *blockState) read(b []byte, off int64) error {
	done := 0
	for done < len(b) {
		at := off + int64(done)
		pi, in := at/PageSize, at%PageSize
		if pg, dirty := s.pages[pi]; dirty {
			done += copy(b[done:], pg[in:])
			continue
		}
		end := at + 1 // a run of unchanged pages, read at once
		for end < off+int64(len(b)) && s.pages[end/PageSize] == nil {
			end = min((end/PageSize+1)*PageSize, off+int64(len(b)))
		}
		if err := s.readFile(b[done:done+int(end-at)], at); err != nil {
			return err
		}
		done += int(end - at)
	}
	return nil
}

// readFile reads b at off from the file system: zeros past what it has, or
// past the size the descriptions see.
func (s *blockState) readFile(b []byte, off int64) error {
	have := max(0, min(s.disk, s.size)-off)
	n := min(int64(len(b)), have)
	if n > 0 {
		if m, err := s.f.ReadAt(b[:n], off); err != nil && !(err == io.EOF && int64(m) == n) {
			return err
		}
	}
	clear(b[max(n, 0):])
	return nil
}

// writeBlocksLocked changes b at off in the pages, and writes back when
// too much is waiting.
func (c *contents) writeBlocksLocked(b []byte, off int64) (int, error) {
	s := c.blk
	if c.werr != nil { // BUG-0128: a full disk; try again before taking more
		if err := c.flushLocked(); err != nil {
			return 0, err
		}
	}
	done := 0
	for done < len(b) {
		at := off + int64(done)
		pi, in := at/PageSize, at%PageSize
		pg, dirty := s.pages[pi]
		if !dirty {
			pg = make([]byte, PageSize)
			if in != 0 || int64(len(b)-done) < PageSize { // a part: keep the rest
				if err := s.readFile(pg, pi*PageSize); err != nil {
					return done, err
				}
			}
			s.pages[pi] = pg
		}
		done += copy(pg[in:], b[done:])
	}
	s.size = max(s.size, off+int64(len(b)))
	c.dirty = true
	if int64(len(s.pages))*PageSize > wblockDirtyMax {
		if err := c.flushLocked(); err != nil {
			c.werr = err // this write is taken; the next one says why (BUG-0128)
		}
	}
	return len(b), nil
}

// truncateBlocksLocked makes the file n bytes long: what is waiting goes
// back, then the file system cuts or grows it.
func (c *contents) truncateBlocksLocked(n int64) error {
	s := c.blk
	for pi, pg := range s.pages {
		switch start := pi * PageSize; {
		case start >= n:
			delete(s.pages, pi)
		case start+PageSize > n:
			clear(pg[n-start:])
		}
	}
	s.size = n
	c.dirty = true
	return c.flushLocked()
}

// flushBlocksLocked writes the changed pages back (see the file comment).
func (c *contents) flushBlocksLocked() error {
	s := c.blk
	if s.size < s.disk {
		if err := s.f.Truncate(s.size); err != nil {
			return err
		}
		s.disk = s.size
	}
	idx := make([]int64, 0, len(s.pages))
	for pi := range s.pages {
		idx = append(idx, pi)
	}
	sort.Slice(idx, func(i, j int) bool { return idx[i] < idx[j] })
	for i := 0; i < len(idx); {
		j := i + 1
		for j < len(idx) && idx[j] == idx[j-1]+1 {
			j++
		}
		start := idx[i] * PageSize
		buf := make([]byte, 0, (j-i)*PageSize)
		for _, pi := range idx[i:j] {
			buf = append(buf, s.pages[pi]...)
		}
		buf = buf[:min(int64(len(buf)), s.size-start)]
		if _, err := s.f.WriteAt(buf, start); err != nil {
			return err
		}
		s.disk = max(s.disk, start+int64(len(buf)))
		for _, pi := range idx[i:j] {
			delete(s.pages, pi)
		}
		i = j
	}
	if s.size > s.disk {
		if err := s.f.Truncate(s.size); err != nil {
			return err
		}
		s.disk = s.size
	}
	c.dirty, c.werr = false, nil
	return nil
}

// FlushWrites writes back every open file's waiting changes (the syncer,
// every few seconds, and before a restart or a power-off): the first error
// is returned, the rest still tried.
func (s *System) FlushWrites() error {
	w := &s.written
	w.wmu.Lock()
	open := make([]*contents, 0, len(w.files))
	for _, c := range w.files {
		open = append(open, c)
	}
	w.wmu.Unlock()
	var first error
	for _, c := range open {
		c.mu.Lock()
		if err := c.flushLocked(); err != nil && first == nil {
			first = err
		}
		c.mu.Unlock()
	}
	return first
}

// flushName writes back the waiting changes of the file at name, if a
// writer has it open (BUG-0161: before utimensat sets its times, so a later
// write-back, which stamps the time it writes, cannot move them).
func (w *written) flushName(name string) error {
	w.wmu.Lock()
	c := w.files[name]
	w.wmu.Unlock()
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.flushLocked()
}

// detachLocked makes in-place contents whole (before an unlink or a
// replacing rename frees the file): read into memory, never written back.
// A file system that keeps a removed open file until its last close
// (ext2's orphans, W45-S04: an io.Closer) needs none of that: the contents
// stay in place, written back to the nameless file, and close it at the end.
func (c *contents) detachLocked() error {
	if c.blk == nil {
		return nil
	}
	if _, keeps := c.blk.f.(io.Closer); keeps {
		return nil
	}
	data := make([]byte, c.blk.size)
	if err := c.blk.read(data, 0); err != nil {
		return err
	}
	c.data, c.blk, c.flushed = data, nil, int64(len(data))
	return nil
}

// closeBlocks lets the file in place go when the last description and
// mapping have: a removed one is freed then (W45-S04, ext2's orphans).
func (c *contents) closeBlocks() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blk == nil {
		return
	}
	if cl, ok := c.blk.f.(io.Closer); ok {
		if c.name == "" && c.dirty { // nothing will read it again
			c.blk.pages, c.dirty = map[int64][]byte{}, false
		}
		cl.Close()
	}
}
