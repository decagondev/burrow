package exfat

// file.go - open files and directories: a file is read through the runs it
// has now, from the page cache when the volume has one, with zeros past
// what was ever written of it (its valid length); a directory lists its
// entries at its first ReadDir. A handle keeps its file: a rename does not
// lose it, a removal leaves it readable until Close. Never writes.

import (
	"io"
	"io/fs"
	"sync"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

// fileInfo is a file as it was when asked about.
type fileInfo struct {
	name         string
	size         int64
	attr         uint16
	mtime, atime time.Time
	clusters     uint64 // storage, in bytes
}

func (f *FS) info(n *node) fileInfo {
	return fileInfo{n.name, n.size, n.attr, n.mtime, n.atime, uint64(f.clustersFor(n.size)) * uint64(f.clusterBytes)}
}

func (i fileInfo) Name() string       { return i.name }
func (i fileInfo) Size() int64        { return i.size }
func (i fileInfo) ModTime() time.Time { return i.mtime }
func (i fileInfo) IsDir() bool        { return i.attr&attrDirectory != 0 }

// Mode is what Linux's exfat shows with a umask of 022, as fs/fat's: exFAT
// keeps no modes and no owners, so everything is root's and may be run.
func (i fileInfo) Mode() fs.FileMode {
	mode := fs.FileMode(0o755)
	if i.attr&attrReadOnly != 0 {
		mode = 0o555
	}
	if i.IsDir() {
		mode |= fs.ModeDir
	}
	return mode
}

// Sys has no inode number: the kernel takes the path's.
func (i fileInfo) Sys() any {
	return fsattr.Attr{Nlink: 1, Atime: i.atime, Ctime: i.mtime, Blocks: i.clusters / 512, HasBlocks: true}
}

// Stat describes name without opening it (fs.StatFS).
func (f *FS) Stat(name string) (fs.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(name)
	if err != nil {
		return nil, pathErr("stat", name, err)
	}
	return f.info(n), nil
}

// Open implements fs.FS.
func (f *FS) Open(name string) (fs.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(name)
	if err == nil {
		err = f.mapRuns(n)
	}
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	n.opens++
	if n.isDir() {
		return &dir{f: f, n: n}, nil
	}
	return &file{handle: handle{f: f, n: n}}, nil
}

// handle is one open file, for reading (file) or in place (blockFile).
type handle struct {
	own  *fsattr.Owned // BUG-0289: as mount(2) named them, nil for root's
	f    *FS
	n    *node
	once sync.Once
}

// Close lets the file go; closing twice counts once.
func (h *handle) Close() (err error) {
	h.once.Do(func() { err = h.f.letGo(h.n) })
	return err
}

func (h *handle) Stat() (fs.FileInfo, error) {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	return shown(h.f.info(h.n), h.own), nil
}

// view is a file's clusters at one moment, the page cache's source.
type view struct {
	f           *FS
	runs        []run
	size, valid int64
}

func (h *handle) view() (view, pagecache.File, pagecache.Gen) {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	v := view{h.f, h.n.runs, h.n.size, h.n.valid}
	if h.f.cache == nil {
		return v, pagecache.File{}, pagecache.Gen{}
	}
	id := h.f.cacheFile(h.n)
	return v, id, h.f.cache.Gen(id)
}

func (v view) ReadAt(p []byte, off int64) (int, error) {
	want := p[:max(0, min(int64(len(p)), v.size-off))]
	got := max(0, min(int64(len(want)), v.valid-off))
	if got > 0 {
		if err := v.f.readRuns(v.runs, want[:got], off); err != nil {
			return 0, err
		}
	}
	clear(want[got:])
	if len(want) < len(p) {
		return len(want), io.EOF
	}
	return len(want), nil
}

func (h *handle) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, pathErr("read", h.n.name, fs.ErrInvalid)
	}
	v, id, gen := h.view()
	if h.f.cache != nil {
		return h.f.cache.ReadAt(id, gen, v, v.size, p, off)
	}
	return v.ReadAt(p, off)
}

// CachedPage holds the file's page at off in the page cache for a mapping
// (W33-S02), given back with the cache's Unpin. pagecache.ErrNoPage: map a
// copy instead.
func (h *handle) CachedPage(off int64) (*pagecache.Cache, uint64, error) {
	if h.f.cache == nil {
		return nil, 0, pagecache.ErrNoPage
	}
	v, id, gen := h.view()
	pa, err := h.f.cache.Pin(id, gen, v, v.size, off)
	return h.f.cache, pa, err
}

// CachedRun pins the pages from off on that the page cache has already
// (BUG-0275). Without wait it gives nil rather than wait for the volume.
func (h *handle) CachedRun(off int64, pas []uint64, wait bool) *pagecache.Cache {
	if h.f.cache == nil {
		return nil
	}
	if !wait {
		if !h.f.mu.TryLock() {
			return nil
		}
		h.f.mu.Unlock()
	}
	v, id, gen := h.view()
	h.f.cache.PinPresent(id, gen, v.size, off, pas)
	return h.f.cache
}

type file struct {
	handle
	off int64
}

func (h *file) Read(p []byte) (int, error) {
	n, err := h.ReadAt(p, h.off)
	h.off += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

func (h *file) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += h.off
	case io.SeekEnd:
		v, _, _ := h.view()
		offset += v.size
	}
	if offset < 0 {
		return 0, pathErr("seek", h.n.name, fs.ErrInvalid)
	}
	h.off = offset
	return offset, nil
}

// dir is an open directory.
type dir struct {
	own    *fsattr.Owned
	f      *FS
	n      *node
	once   sync.Once
	ents   []fs.DirEntry
	listed bool
	next   int
}

func (d *dir) Close() (err error) {
	d.once.Do(func() { err = d.f.letGo(d.n) })
	return err
}

func (d *dir) Stat() (fs.FileInfo, error) {
	d.f.mu.Lock()
	defer d.f.mu.Unlock()
	return shown(d.f.info(d.n), d.own), nil
}

func (d *dir) Read([]byte) (int, error) { return 0, pathErr("read", d.n.name, fs.ErrInvalid) }

func (d *dir) list() error {
	d.f.mu.Lock()
	defer d.f.mu.Unlock()
	d.listed = true
	if d.n.gone {
		return nil
	}
	st, err := d.f.load(d.n)
	if err != nil {
		return err
	}
	for _, n := range st.ents {
		d.ents = append(d.ents, fs.FileInfoToDirEntry(shown(d.f.info(n), d.own)))
	}
	return nil
}

// ReadDir follows fs.ReadDirFile, in on-disk order.
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.listed {
		if err := d.list(); err != nil {
			return nil, pathErr("readdir", d.n.name, err)
		}
	}
	left := d.ents[d.next:]
	if n > 0 && len(left) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(left) {
		n = len(left)
	}
	d.next += n
	return append([]fs.DirEntry{}, left[:n]...), nil
}
