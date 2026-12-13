package proc

// readshared.go - a description opened before a writer (W46-S04,
// BUG-0188): Linux's readers and writers share one page cache, so what a
// writer wrote is there for every reader at once, but Burrow's writer
// keeps its changed pages to itself until write-back (wblocks.go, and
// whole-file contents until the last close), and a description opened
// before it reads the file system. While a writer holds a file's contents,
// such a description reads, preads and fstats through them (BUG-0047
// already gives them to descriptions opened later). The two are matched by
// the file, its device and inode, never by path: a description keeps the
// path it was opened at through a rename, and another file may take that
// name (tail -f across mv). Files without inode numbers of their own are
// never matched. Never writes. Docs:
// docs/04-plan/waves/WAVE-46-bash-gnu.md (S04).

import (
	"encoding/binary"
	"io"
	"io/fs"

	"burrow/kernel/vfs"
)

// fileID names a file as stat does: st_dev and st_ino (zero: unknown).
type fileID struct{ dev, ino uint64 }

// idOf is the identity of info, a regular file at name; zero for anything
// else, or a file whose inode number would be made up from its name.
func (p *Process) idOf(name string, info fs.FileInfo) fileID {
	a, ok := vfs.AttrOf(info)
	if !ok || a.Ino == 0 || !info.Mode().IsRegular() {
		return fileID{}
	}
	var st [144]byte
	p.withDev(st[:], name)
	return fileID{dev: binary.LittleEndian.Uint64(st[0:]), ino: a.Ino}
}

// noteWriter records the identity of c, name's contents, for readers
// opened before them (pathcalls.go's writable).
func (p *Process) noteWriter(c *contents, name string) {
	info, err := fs.Stat(p.files(), name)
	if err != nil {
		return
	}
	id := p.idOf(name, info)
	if id == (fileID{}) {
		return
	}
	w := &p.sys.written
	w.wmu.Lock()
	defer w.wmu.Unlock()
	if c.opens == 0 || c.id != (fileID{}) {
		return // closed already, or known
	}
	c.id = id
	if w.byID == nil {
		w.byID = map[fileID]*contents{}
	}
	w.byID[id] = c
}

// sharedFor is the contents a writer holds of f's file, if f reads the
// file system itself and a writer does (nil otherwise).
func (p *Process) sharedFor(f *file) *contents {
	w := &p.sys.written
	if f.getPath() == "" {
		return nil
	}
	w.wmu.Lock()
	none := len(w.byID) == 0
	w.wmu.Unlock()
	if none {
		return nil
	}
	if _, isW := f.f.(*wfile); isW {
		return nil // a share of the contents already
	}
	id := p.ownID(f)
	if id == (fileID{}) {
		return nil
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	return w.byID[id]
}

// ownID is f's file's identity, found once.
func (p *Process) ownID(f *file) fileID {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.idKnown {
		if info, err := f.f.Stat(); err == nil {
			f.id = p.idOf(f.getPath(), info)
		}
		f.idKnown = true
	}
	return f.id
}

// readThrough reads b at off from c.
func readThrough(c *contents, b []byte, off int64) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, _ := c.readAtLocked(b, off)
	return n
}

// readShared is read(2) on f through a writer's contents, moving f's
// offset as its own read would (false: no writer, or f cannot seek).
func (p *Process) readShared(f *file, b []byte) (int, bool) {
	c := p.sharedFor(f)
	if c == nil {
		return 0, false
	}
	s, isS := f.f.(io.Seeker)
	if !isS {
		return 0, false
	}
	off, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, false
	}
	n := readThrough(c, b, off)
	s.Seek(off+int64(n), io.SeekStart)
	return n, true
}

// sharedReaderAt is f's pread through a writer's contents, if one holds them.
type sharedReaderAt struct {
	p   *Process
	f   *file
	own io.ReaderAt
}

func (r sharedReaderAt) ReadAt(b []byte, off int64) (int, error) {
	if c := r.p.sharedFor(r.f); c != nil {
		n := readThrough(c, b, off)
		if n < len(b) {
			return n, io.EOF
		}
		return n, nil
	}
	return r.own.ReadAt(b, off)
}

// sharedAt wraps f's own ReaderAt so pread sees a writer's contents.
func (p *Process) sharedAt(f *file, r io.ReaderAt) io.ReaderAt {
	if _, isW := f.f.(*wfile); isW || f.getPath() == "" {
		return r
	}
	return sharedReaderAt{p: p, f: f, own: r}
}

// sharedStat is info with a writer's size and pending pages, for f.
func (p *Process) sharedStat(f *file, info fs.FileInfo) fs.FileInfo {
	c := p.sharedFor(f)
	if c == nil || info == nil || !info.Mode().IsRegular() {
		return info
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return sizedInfo{info, c.sizeLocked(), c.pendingSectorsLocked()}
}
