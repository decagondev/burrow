package ext2

// blockfile.go - a regular file written in place (W33-S03, fsattr.BlockFile):
// WriteAt allocates only the blocks its range lacks and writes only the
// blocks it touches, in runs of blocks that lie in a row; a block it
// allocates starts as zeros, and before a file grows the tail of its old
// last block past the end is zeroed (ext2 leaves it as it was). Truncate
// frees what lies past the new end (trunc.go). The file is followed by its
// inode, so a rename does not lose it; a removed one stays readable until Close. Each change
// runs under the write lock as one operation (bitmaps and counts wait for
// Sync, R-11) and drops the file's pages from the page cache. Never writes
// on a read-only mount. A removed file stays the file until Close
// (W45-S04, orphan.go). Docs: docs/04-plan/waves/WAVE-33-file-cache.md.

import (
	"io"
	"syscall"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

type blockFile struct {
	f    *FS
	ino  uint32
	name string // for errors only
}

// OpenBlocks opens the regular file at name (links followed) in place.
func (f *FS) OpenBlocks(name string) (fsattr.BlockFile, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if !f.Writable() {
		return nil, pathErr("open", name, syscall.EROFS)
	}
	in, err := f.walk(name, true)
	switch {
	case err != nil:
		return nil, pathErr("open", name, err)
	case !in.isReg():
		return nil, pathErr("open", name, syscall.EINVAL)
	}
	f.holds.add(in.ino) // until Close (orphan.go)
	return &blockFile{f: f, ino: in.ino, name: name}, nil
}

// inode is the file's inode now (f.mu held), or ESTALE once it is gone;
// a removed one is still the file while it is open (orphan.go).
func (b *blockFile) inode() (*inode, error) {
	in, err := b.f.inode(b.ino)
	if err != nil {
		return nil, err
	}
	if !in.isReg() || in.dtime != 0 {
		return nil, syscall.ESTALE
	}
	return in, nil
}

func (b *blockFile) Size() (int64, error) {
	b.f.mu.RLock()
	defer b.f.mu.RUnlock()
	in, err := b.inode()
	if err != nil {
		return 0, err
	}
	return in.size, nil
}

// ReadAt reads through the page cache when there is one.
func (b *blockFile) ReadAt(p []byte, off int64) (int, error) {
	b.f.mu.RLock()
	in, err := b.inode()
	var c = b.f.cache
	var g pagecache.Gen
	if err == nil && c != nil {
		g = c.Gen(b.f.cacheFile(in))
	}
	b.f.mu.RUnlock()
	if err != nil {
		return 0, err
	}
	if off >= in.size {
		return 0, io.EOF
	}
	m := newBlockMap(b.f, in)
	if c != nil {
		return c.ReadAt(b.f.cacheFile(in), g, readerAt{m}, in.size, p, off)
	}
	return m.readAt(p, off)
}

func (b *blockFile) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, syscall.EINVAL
	}
	n := 0
	err := b.f.change("write", b.name, func() error {
		in, err := b.inode()
		if err != nil {
			return err
		}
		if err := b.f.mayWrite(in, p, off); err != nil { // W37-S04
			return err
		}
		n, err = b.f.writeAt(in, p, off)
		if n > 0 {
			in.size = max(in.size, off+int64(n))
			in.mtime, in.ctime = b.f.stamp(), b.f.stamp()
			if perr := b.f.putInode(in, false); err == nil {
				err = perr
			}
		}
		if b.f.cache != nil {
			b.f.cache.Invalidate(b.f.cacheFile(in))
		}
		return err
	})
	return n, err
}

// writeAt writes p at off into in's blocks (f.mu held): as much as there
// is room for, with ENOSPC after a short write. in's size is the caller's.
func (f *FS) writeAt(in *inode, p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	bs := f.sb.blockSize
	if off > in.size {
		if err := f.zeroTail(in, off); err != nil {
			return 0, err
		}
	}
	t := newTree(f, in, f.goal(in))
	r := run{f: f}
	done := 0
	for done < len(p) {
		at := off + int64(done)
		n := uint64(at / bs)
		blk, isNew, err := t.ensure(n)
		if err != nil {
			if done == 0 { // BUG-0292: a table or node taken on the way goes back
				for _, b := range t.taken {
					f.freeBlock(b)
				}
				return 0, err
			}
			break // short: the volume is full
		}
		in0 := at % bs
		k := min(int64(len(p)-done), bs-in0)
		buf := make([]byte, bs)
		if k < bs && !isNew { // part of a block that has data: keep the rest
			if _, err := f.r.ReadAt(buf, int64(blk)*bs); err != nil {
				return done, err
			}
		}
		copy(buf[in0:], p[done:done+int(k)])
		if err := r.add(blk, buf); err != nil {
			return done, err
		}
		done += int(k)
	}
	if err := r.flush(); err != nil {
		return done, err
	}
	if err := t.flush(); err != nil {
		return done, err
	}
	in.blocks512 += uint64(len(t.taken)) * uint64(bs/512)
	if done < len(p) {
		return done, syscall.ENOSPC
	}
	return done, nil
}

// zeroTail clears the old last block from in's end up to to (or the
// block's end), so a file that grows reads zeros there (f.mu held).
func (f *FS) zeroTail(in *inode, to int64) error {
	bs := f.sb.blockSize
	if in.size%bs == 0 {
		return nil
	}
	blk, err := newBlockMap(f, in).lookup(uint64(in.size / bs))
	if err != nil || blk == 0 {
		return err // a hole reads as zeros already
	}
	end := min(to, (in.size/bs+1)*bs)
	_, err = f.disk.WriteAt(make([]byte, end-in.size), int64(blk)*bs+in.size%bs)
	return err
}

// ensure is the file's block n: the one it has, or a new one (and the
// indirect blocks above it), which the caller fills whole.
func (t *tree) ensure(n uint64) (blk uint32, isNew bool, err error) {
	if t.in.hasExtents() {
		return t.extentBlock(n)
	}
	root, idx, err := t.f.path(n)
	if err != nil {
		return 0, false, err
	}
	p := &t.in.ptr[root]
	for _, i := range idx {
		if *p == 0 {
			b, err := t.alloc()
			if err != nil {
				return 0, false, err
			}
			*p, t.tables[b] = b, make([]uint32, t.f.sb.blockSize/4)
		}
		tab, err := t.table(*p)
		if err != nil {
			return 0, false, err
		}
		p = &tab[i]
	}
	if *p != 0 {
		return *p, false, nil
	}
	b, err := t.alloc()
	if err != nil {
		return 0, false, err
	}
	*p = b
	return b, true, nil
}

// run collects blocks that lie in a row on the disk and writes them at once.
type run struct {
	f     *FS
	first uint32
	data  []byte
}

func (r *run) add(blk uint32, b []byte) error {
	bs := r.f.sb.blockSize
	if len(r.data) > 0 && blk == r.first+uint32(int64(len(r.data))/bs) {
		r.data = append(r.data, b...)
		return nil
	}
	if err := r.flush(); err != nil {
		return err
	}
	r.first, r.data = blk, append(r.data[:0], b...)
	return nil
}

func (r *run) flush() error {
	if len(r.data) == 0 {
		return nil
	}
	_, err := r.f.disk.WriteAt(r.data, int64(r.first)*r.f.sb.blockSize)
	r.data = r.data[:0]
	return err
}
