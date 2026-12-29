package ntfs

// file.go - open files and directories (fs.FS, fs.StatFS, fs.ReadLinkFS).
// A file's data is found when it is opened and never changes after. A file
// this package cannot read whole and right is refused at open, with its
// reason told to FS.Warn: a wrong byte is worse than none.

import (
	"io"
	"io/fs"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

func pathErr(op, name string, err error) error { return &fs.PathError{Op: op, Path: name, Err: err} }

// meta is what a file's record says of it.
type meta struct {
	attrs        []attr
	flags        uint32 // file attributes
	mtime, atime time.Time
	ctime        time.Time
	links        uint32
	dir          bool
	tag          uint32
}

func (f *FS) meta(ref uint64) (*meta, error) {
	r, err := f.record(ref)
	if err != nil {
		return nil, err
	}
	m := &meta{dir: r.flags&recDirectory != 0}
	if m.attrs, err = f.attrs(r); err != nil {
		return nil, err
	}
	for _, a := range m.attrs {
		switch v := a.value; {
		case a.kind == typeStandardInfo && len(v) >= 0x24:
			m.mtime, m.ctime = unpackTime(le.Uint64(v[8:])), unpackTime(le.Uint64(v[0x10:]))
			m.atime, m.flags = unpackTime(le.Uint64(v[0x18:])), le.Uint32(v[0x20:])
		case a.kind == typeFileName && len(v) > fnNamespace && v[fnNamespace] != spaceDOS:
			m.links++
		case a.kind == typeReparse && len(v) >= 8:
			m.tag = le.Uint32(v)
		}
	}
	m.links = max(m.links, 1)
	return m, nil
}

// contents is the file's data, or why it cannot be read.
func (f *FS) contents(m *meta) (*stream, error) {
	s, err := f.stream(m.attrs, typeData, "")
	if err != nil {
		return nil, err
	}
	if s == nil {
		s = &stream{f: f}
	}
	switch {
	case s.flags&attrEncrypted != 0:
		f.warn("files encrypted by Windows (EFS) cannot be read: only the user's key on that Windows opens them")
		return nil, syscall.EACCES
	case m.tag == tagWOF, m.tag == tagDedup:
		f.warn("files Windows compressed as a program's (compact /exe) or deduplicated cannot be read")
		return nil, syscall.EOPNOTSUPP
	case m.flags&(faOffline|faRecall) != 0:
		f.warn("files kept in the cloud, with only their names here, cannot be read")
		return nil, syscall.EOPNOTSUPP
	}
	return s, nil
}

// fileInfo is a file as the volume has it.
type fileInfo struct {
	name   string
	ino    uint64
	size   int64
	blocks uint64 // storage in 512-byte units
	mode   fs.FileMode
	m      *meta
}

func (i fileInfo) Name() string       { return i.name }
func (i fileInfo) Size() int64        { return i.size }
func (i fileInfo) ModTime() time.Time { return i.m.mtime }
func (i fileInfo) IsDir() bool        { return i.mode.IsDir() }
func (i fileInfo) Mode() fs.FileMode  { return i.mode }
func (i fileInfo) Sys() any {
	return fsattr.Attr{Nlink: i.m.links, Ino: i.ino, Atime: i.m.atime, Ctime: i.m.ctime, Blocks: i.blocks, HasBlocks: true}
}

// info describes e. Windows' owners and permissions are not Unix's: all is
// root's and readable, as Linux's ntfs3 shows it with a umask of 022.
func (f *FS) info(e *dirent) (fs.FileInfo, error) {
	m, err := f.meta(e.ref)
	if err != nil {
		return nil, err
	}
	i := fileInfo{name: e.name, ino: e.ref & refMask, mode: 0o755, m: m}
	if m.flags&faReadOnly != 0 && !m.dir { // on a directory it means something else
		i.mode = 0o555
	}
	switch {
	case e.isLink():
		i.mode = fs.ModeSymlink | 0o777
		target, err := f.linkTarget(e)
		if err != nil {
			return nil, err
		}
		i.size = int64(len(target))
	case m.dir:
		i.mode |= fs.ModeDir
	default:
		s, err := f.stream(m.attrs, typeData, "")
		if err != nil {
			return nil, err
		}
		if s != nil {
			i.size, i.blocks = s.size, s.stored512()
		}
	}
	return i, nil
}

// stored512 is what the stream takes on the disk; holes take nothing.
func (s *stream) stored512() uint64 {
	n := uint64(0)
	for _, e := range s.extents {
		if e.lcn != hole {
			n += e.n
		}
	}
	return n * uint64(s.f.clusterBytes) / 512
}

// Stat describes name, a final link followed.
func (f *FS) Stat(name string) (fs.FileInfo, error) { return f.stat("stat", name, true) }

// Lstat describes name; a final link is described itself.
func (f *FS) Lstat(name string) (fs.FileInfo, error) { return f.stat("lstat", name, false) }

func (f *FS) stat(op, name string, follow bool) (fs.FileInfo, error) {
	e, err := f.walk(name, follow)
	if err != nil {
		return nil, pathErr(op, name, err)
	}
	info, err := f.info(e)
	if err != nil {
		return nil, pathErr(op, name, err)
	}
	return info, nil
}

// Open implements fs.FS.
func (f *FS) Open(name string) (fs.File, error) {
	e, err := f.walk(name, true)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	info, err := f.info(e)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	i := info.(fileInfo)
	if i.IsDir() {
		return &dir{f: f, e: e, info: i}, nil
	}
	s, err := f.contents(i.m)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	i.m = &meta{mtime: i.m.mtime, atime: i.m.atime, ctime: i.m.ctime, links: i.m.links} // the attributes' bytes go
	return &file{f: f, info: i, s: s}, nil
}

type file struct {
	f    *FS
	info fileInfo
	s    *stream
	off  int64
}

func (h *file) Stat() (fs.FileInfo, error) { return h.info, nil }
func (h *file) Close() error               { return nil }

func (h *file) cacheFile() pagecache.File { return pagecache.File{Vol: h.f.vol, ID: h.info.ino} }

func (h *file) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, pathErr("read", h.info.name, fs.ErrInvalid)
	}
	var n int
	var err error
	if c := h.f.cache; c != nil {
		n, err = c.ReadAt(h.cacheFile(), c.Gen(h.cacheFile()), h.s, h.s.size, p, off)
	} else {
		n, err = h.s.ReadAt(p, off)
	}
	if err != nil && err != io.EOF {
		err = pathErr("read", h.info.name, err)
	}
	return n, err
}

// CachedPage holds the file's page at off in the page cache for a mapping
// (W33-S02), given back with the cache's Unpin.
func (h *file) CachedPage(off int64) (*pagecache.Cache, uint64, error) {
	c := h.f.cache
	if c == nil {
		return nil, 0, pagecache.ErrNoPage
	}
	pa, err := c.Pin(h.cacheFile(), c.Gen(h.cacheFile()), h.s, h.s.size, off)
	return c, pa, err
}

// CachedRun pins the pages from off on that the page cache has already
// (BUG-0275).
func (h *file) CachedRun(off int64, pas []uint64, _ bool) *pagecache.Cache {
	c := h.f.cache
	if c == nil {
		return nil
	}
	c.PinPresent(h.cacheFile(), c.Gen(h.cacheFile()), h.s.size, off, pas)
	return c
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
		offset += h.s.size
	}
	if offset < 0 {
		return 0, pathErr("seek", h.info.name, fs.ErrInvalid)
	}
	h.off = offset
	return offset, nil
}
