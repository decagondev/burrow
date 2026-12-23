package ext2

// file.go - open files and directories (W19-S01): a file reads through its
// block map (io.ReaderAt, which lazy execve wants, W18-S02) and seeks; a
// directory lists its entries in on-disk order (fs.ReadDirFile). Never
// writes. BUG-0129: after any change on the volume a file reads its inode
// again before its next read, seek or stat, so it sees what was written
// since its open (tail -f, auditshipd); a file removed since keeps what
// it had. Lock order: a file's mu, then the FS's. Docs: WAVE-19-unix.md.

import (
	"io"
	"io/fs"
	"sync"

	"burrow/kernel/pagecache"
)

type file struct {
	fsys *FS
	name string
	off  int64
	mu   sync.Mutex // in, m, gen and seen: ReadAt runs on many threads at once
	in   *inode
	m    *blockMap
	gen  pagecache.Gen // the file's generation in the page cache (W33-S01)
	seen uint64        // fsys.changes when in was read
	path string        // the name it was opened by, for the last close's free
	held bool          // it holds its inode until Close (BUG-0191, orphan.go); f.mu
}

// state is the file as it is now: its inode read again if the volume
// changed since, its block map new if the inode did.
func (f *file) state() (*inode, *blockMap, pagecache.Gen) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := f.fsys.changes.Load(); n != f.seen && f.in.isReg() {
		f.fsys.mu.RLock()
		in, err := f.fsys.inode(f.in.ino)
		if err == nil && f.fsys.cache != nil {
			f.gen = f.fsys.cache.Gen(f.fsys.cacheFile(in))
		}
		f.fsys.mu.RUnlock()
		if err == nil && in.isReg() && in.links > 0 && in.dtime == 0 && (in.size != f.in.size || in.raw != f.in.raw) {
			f.in, f.m = in, newBlockMap(f.fsys, in)
		}
		f.seen = n
	}
	return f.in, f.m, f.gen
}

func (f *file) Stat() (fs.FileInfo, error) {
	in, _, _ := f.state()
	return f.fsys.info(f.name, in), nil
}

// Close lets go of the inode once; a removed file's last close frees it.
func (f *file) Close() error {
	f.mu.Lock()
	held := f.held
	f.held = false
	f.mu.Unlock()
	if !held {
		return nil
	}
	return f.fsys.letGo(f.in.ino, f.path)
}

func (f *file) Read(p []byte) (int, error) {
	n, err := f.ReadAt(p, f.off)
	f.off += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

func (f *file) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: fs.ErrInvalid}
	}
	in, m, gen := f.state()
	var n int
	var err error
	if c := f.fsys.cache; c != nil && in.isReg() {
		n, err = c.ReadAt(f.fsys.cacheFile(in), gen, readerAt{m}, in.size, p, off)
	} else {
		n, err = m.readAt(p, off)
	}
	if err != nil && err != io.EOF {
		return n, &fs.PathError{Op: "read", Path: f.name, Err: err}
	}
	return n, err
}

// CachedPage holds the file's page at off in the page cache for a mapping
// (W33-S02): proc maps that frame instead of a copy, and gives it back
// with the cache's Unpin. pagecache.ErrNoPage: map a copy instead.
func (f *file) CachedPage(off int64) (*pagecache.Cache, uint64, error) {
	in, m, gen := f.state()
	c := f.fsys.cache
	if c == nil || !in.isReg() {
		return nil, 0, pagecache.ErrNoPage
	}
	pa, err := c.Pin(f.fsys.cacheFile(in), gen, readerAt{m}, in.size, off)
	return c, pa, err
}

// CachedRun pins the pages from off on that the page cache has already
// (BUG-0275; pagecache.PinPresent). Without wait it gives nil rather than
// read the inode again after a change on the volume.
func (f *file) CachedRun(off int64, pas []uint64, wait bool) *pagecache.Cache {
	c := f.fsys.cache
	if c == nil {
		return nil
	}
	var in *inode
	var gen pagecache.Gen
	if wait {
		in, _, gen = f.state()
	} else {
		if !f.mu.TryLock() {
			return nil
		}
		fresh := f.fsys.changes.Load() == f.seen
		in, gen = f.in, f.gen
		f.mu.Unlock()
		if !fresh {
			return nil
		}
	}
	if !in.isReg() {
		return nil
	}
	c.PinPresent(f.fsys.cacheFile(in), gen, in.size, off, pas)
	return c
}

// readerAt is a block map as an io.ReaderAt, the page cache's source.
type readerAt struct{ m *blockMap }

func (r readerAt) ReadAt(p []byte, off int64) (int, error) { return r.m.readAt(p, off) }

func (f *file) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += f.off
	case io.SeekEnd:
		in, _, _ := f.state()
		offset += in.size
	}
	if offset < 0 {
		return 0, &fs.PathError{Op: "seek", Path: f.name, Err: fs.ErrInvalid}
	}
	f.off = offset
	return offset, nil
}

// dir is an open directory. Its entries are read at the first ReadDir, not
// at Open (BUG-0165): the VFS stats a file by opening it, and a create or
// unlink stats its directory, so reading them at Open cost the whole
// directory per file.
type dir struct {
	fsys   *FS
	info   fileInfo
	ino    uint32
	ents   []dirent
	listed bool
	next   int
}

// list reads d's entries as the directory has them now: none once it is
// gone (its inode freed or reused for something else).
func (d *dir) list() error {
	f := d.fsys
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.inode(d.ino)
	if err != nil {
		return err
	}
	d.listed = true
	if !in.isDir() || in.links == 0 {
		return nil
	}
	d.ents, err = f.readDir(in)
	return err
}

func (d *dir) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dir) Close() error               { return nil }
func (d *dir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.info.name, Err: fs.ErrInvalid}
}

// ReadDir follows fs.ReadDirFile.
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.listed {
		if err := d.list(); err != nil {
			return nil, &fs.PathError{Op: "readdir", Path: d.info.name, Err: err}
		}
	}
	left := d.ents[d.next:]
	if n > 0 && len(left) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(left) {
		n = len(left)
	}
	out := make([]fs.DirEntry, 0, n)
	for _, e := range left[:n] {
		de, err := d.fsys.entry(e)
		if err != nil {
			return out, &fs.PathError{Op: "readdir", Path: d.info.name, Err: err}
		}
		out = append(out, de)
	}
	d.next += n
	return out, nil
}
