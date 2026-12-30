package proc

import (
	"io"
	"io/fs"
	"syscall"
	"time"

	"burrow/kernel/landlock"
	"burrow/kernel/vfs"
)

// WritableFS is the VFS's write side (kernel/vfs.VFS): whole files only;
// since W19-S04 creating calls take the new file's owner and mode.
type WritableFS interface {
	fs.FS
	WriteFile(name string, data []byte) error
	WriteFileAs(name string, data []byte, n vfs.NewFile) error
	MkdirAs(name string, n vfs.NewFile) error
	Remove(name string) error
}

// wfile is a description of a regular file open for writing (or for
// reading while a writer has it: W29-S03). Its bytes are contents shared
// with every other description of the same name (wshare.go); it keeps its
// own offset. On a file system that writes in place (ext2) the contents
// are the changed pages only (W33-S03, wblocks.go). Elsewhere the VFS
// stores whole files, so the contents are the whole file, written back: after every change while the file is small (wfileEagerBytes), and
// for a bigger one when it has doubled since the last write-back, at the
// last close and at fsync (W24-S03: an scp of 1 MiB wrote the whole file
// back for every KiB, O(n^2) on the disk). Until then the file system
// holds an older copy; descriptions of the name never see it.
type wfile struct {
	c      *contents
	w      *written // the table its contents are shared through (nil: alone, in tests)
	off    int64    // c.mu guards it too
	append bool
}

// wfileEagerBytes is the size up to which every change is written back.
const wfileEagerBytes = 64 << 10

// wfileMaxBytes is the largest file a wfile holds: its contents live in the
// kernel's own memory (twice, while written back), so a write or truncate
// past it is EFBIG, as Linux past a file system's largest file (BUG-0040: a
// test's write at 2 GiB grew the buffer until the Go kernel ran out).
const wfileMaxBytes = 256 << 20

// fits says whether a file of size bytes may be held.
func fits(size int64) bool { return size >= 0 && size <= wfileMaxBytes }

// newWfile is a description of name alone, with data: no other
// description shares its contents (tests; the System opens through its
// table).
func newWfile(fsys WritableFS, name string, data []byte) *wfile {
	return &wfile{c: &contents{fsys: fsys, name: name, data: data, flushed: int64(len(data)), opens: 1}}
}

func (w *wfile) Read(b []byte) (int, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	n, err := w.c.readAtLocked(b, w.off)
	w.off += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

func (w *wfile) Write(b []byte) (int, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	if w.append {
		w.off = w.c.sizeLocked()
	}
	n, err := w.c.writeAtLocked(b, w.off)
	w.off += int64(n)
	return n, err
}

// WriteAt is pwrite (W18-S03): at off, the offset unmoved.
func (w *wfile) WriteAt(b []byte, off int64) (int, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	return w.c.writeAtLocked(b, off)
}

func (c *contents) writeAtLocked(b []byte, off int64) (int, error) {
	if c.sh != nil { // mapped shared (W43-S01): the mappings see it at once
		return c.sh.rw(b, off, true)
	}
	if c.blk != nil { // in place (W33-S03): no cap but the file system's
		return c.writeBlocksLocked(b, off)
	}
	if off > wfileMaxBytes || !fits(off+int64(len(b))) {
		return 0, syscall.EFBIG
	}
	end := off + int64(len(b))
	if end > int64(len(c.data)) {
		c.data = append(c.data, make([]byte, end-int64(len(c.data)))...)
	}
	copy(c.data[off:], b)
	c.dirty = true
	size := int64(len(c.data))
	if size > wfileEagerBytes && size < 2*c.flushed {
		return len(b), nil
	}
	if err := c.flushLocked(); err != nil {
		return 0, err
	}
	return len(b), nil
}

// Sync is fsync: what is unwritten goes back now.
func (w *wfile) Sync() error {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	return w.c.flushLocked()
}

func (w *wfile) Seek(offset int64, whence int) (int64, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	switch whence {
	case io.SeekCurrent:
		offset += w.off
	case io.SeekEnd:
		offset += w.c.sizeLocked()
	}
	if offset < 0 {
		return 0, fs.ErrInvalid
	}
	w.off = offset
	return offset, nil
}

// Truncate makes the file n bytes long (cut, or zero-filled) and writes it back.
func (w *wfile) Truncate(n int64) error {
	var zap *shmObj
	defer func() { zap.zapAfter() }() // BUG-0159: after c.mu, mapped pages past the end go
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	zap = w.c.sh
	if err := w.c.truncLocked(n); err != nil || w.c.blk != nil || w.c.sh != nil {
		return err
	}
	return w.c.flushLocked()
}

// truncLocked makes the contents n bytes long (cut, or zero-filled): in the
// shared object while mapped (W43-S01), in place (W33-S03), or in memory,
// where the caller writes them back (c.mu held).
func (c *contents) truncLocked(n int64) error {
	switch {
	case n < 0:
		return fs.ErrInvalid
	case c.sh != nil:
		c.sh.truncate(n)
		return nil
	case c.blk != nil:
		return c.truncateBlocksLocked(n)
	case !fits(n):
		return syscall.EFBIG
	}
	if n <= int64(len(c.data)) {
		c.data = c.data[:n]
	} else {
		c.data = append(c.data, make([]byte, n-int64(len(c.data)))...)
	}
	c.dirty = true
	return nil
}

// ReadAt serves pread and mmap (W14-S05): a mapped page fills from the
// file as it is at the first touch.
func (w *wfile) ReadAt(b []byte, off int64) (int, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	return w.c.readAtLocked(b, off)
}

// Close is the last close of the description: what is unwritten goes back,
// and its share of the contents ends.
func (w *wfile) Close() error {
	err := w.Sync()
	if w.w != nil {
		w.w.release(w.c)
	}
	return err
}

// Stat is the file system's description of the file (its owner, mode and
// inode: BUG-0025, busybox's passwd copies them from it), with the size of
// the contents; a file removed while open is described as before.
func (w *wfile) Stat() (fs.FileInfo, error) {
	w.c.mu.Lock()
	size, name := w.c.sizeLocked(), w.c.name
	pending := w.c.pendingSectorsLocked() // W46-S04: pages not yet written back count as held
	w.c.mu.Unlock()
	if name != "" {
		if info, err := fs.Stat(w.c.fsys, name); err == nil && info.Mode().IsRegular() {
			return sizedInfo{info, size, pending}, nil
		}
	}
	return wfileInfo{size: size}, nil
}

// sizedInfo is a file's info with the size of an open file's buffer.
type sizedInfo struct {
	fs.FileInfo
	size    int64
	pending uint64 // 512-byte units in pages not yet written back
}

func (i sizedInfo) Size() int64            { return i.size }
func (i sizedInfo) PendingSectors() uint64 { return i.pending }

type wfileInfo struct {
	name string
	size int64
}

func (i wfileInfo) Name() string       { return i.name }
func (i wfileInfo) Size() int64        { return i.size }
func (i wfileInfo) Mode() fs.FileMode  { return 0o644 }
func (i wfileInfo) ModTime() time.Time { return time.Now() }
func (i wfileInfo) IsDir() bool        { return false }
func (i wfileInfo) Sys() any           { return nil }

func baseName(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '/' {
			return name[i+1:]
		}
	}
	return name
}

// ftruncate(fd, length): a regular file open for writing (EINVAL otherwise,
// EBADF if not open for writing), as Linux.
func sysFtruncateFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	switch {
	case f == nil:
		return ok(-int64(syscall.EBADF))
	case int64(a[1]) < 0 || f.flags&oAccMode == oRDONLY: // as Linux: not EBADF
		return ok(-int64(syscall.EINVAL))
	case f.llNo&landlock.Truncate != 0: // W38-S03: decided at open
		return ok(-int64(syscall.EACCES))
	}
	t, isT := f.f.(interface{ Truncate(int64) error })
	if !isT {
		return ok(-int64(syscall.EINVAL))
	}
	info, err := f.f.Stat()
	if n := int64(a[1]); err == nil && n > info.Size() { // longer than RLIMIT_FSIZE lets a file be: SIGXFSZ, EFBIG (fsize.go)
		if _, e := p.fsizeLimited(f, []byte{0}, n-1); e < 0 {
			return ok(e)
		}
	}
	return ok(p.sys.onOK(errno(t.Truncate(int64(a[1]))), func() { f.modified(1) }))
}

// truncate(path, length): open for writing, truncate, close.
func sysTruncateFn(p *Process, a [6]uint64) (int64, bool) {
	name, err := p.at(atFDCWDArg, a[0])
	if err != nil {
		return ok(errno(err))
	}
	if info, err := p.statPath(name, true); err == nil && !info.IsDir() && !info.Mode().IsRegular() {
		return ok(-int64(syscall.EINVAL)) // a FIFO's open would wait for its reader (BUG-0322)
	}
	fd := p.openAt(atFDCWDArg, a[0], oWRONLY, 0)
	if fd < 0 {
		return ok(fd)
	}
	defer p.fds.closeQuietly(uint64(fd)) // the caller's record locks stay
	return sysFtruncateFn(p, [6]uint64{uint64(fd), a[1]})
}

func init() {
	table[76] = sysTruncateFn
	table[77] = sysFtruncateFn
}
