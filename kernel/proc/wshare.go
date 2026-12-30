package proc

// wshare.go - a regular file's contents while it is open for writing
// (W29-S03, BUG-0047): one set per name, shared by every description open
// at that name for writing (each keeps its own offset), and by a read-only
// open while there is one, so all of them see every write at once, as on
// Linux (sqlite's second connection read a stale copy: "no such table").
// unlink detaches the contents from the name: the open descriptions keep
// reading and writing them and nothing is written back (a file removed
// while open had come back at its next write: CPython's TemporaryFile
// unlinks at once). rename moves them, and those under a renamed
// directory, to the new name. The VFS stores whole files, so the bytes are
// written back as wfile.go says. Lock order: System.wmu, then a contents'
// mu; never the other way round. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"io"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"burrow/kernel/fsattr"
)

// contents are one file's bytes and its write-back state.
type contents struct {
	mu      sync.Mutex
	fsys    WritableFS
	name    string      // where they are written back; "" once unlinked: never
	data    []byte      // the whole file, unless blk
	blk     *blockState // in place (W33-S03, wblocks.go), or nil
	dirty   bool        // changed since the last write-back
	flushed int64       // the size at the last write-back
	opens   int         // descriptions sharing them (System.wmu)
	werr    error       // BUG-0128: the last write-back failed (ENOSPC): writes fail until one works
	sh      *shmObj     // W43-S01: the bytes while the file is mapped shared (mapshared.go), or nil
	id      fileID      // the file's device and inode, for readers opened before (readshared.go; System.wmu)
}

// written is the System's table of open contents by name.
type written struct {
	wmu   sync.Mutex
	files map[string]*contents
	byID  map[fileID]*contents // the same by file (BUG-0188, readshared.go)
}

// flushLocked writes the contents back if they changed (c.mu held).
func (c *contents) flushLocked() error {
	if c.sh != nil && c.name != "" { // mapped writes are not seen: copy them (W43-S01)
		if err := c.syncShLocked(); err != nil {
			return err
		}
	}
	if !c.dirty || c.name == "" && c.blk == nil { // a removed file in place is still written (W45-S04)
		return nil
	}
	if c.blk != nil {
		return c.flushBlocksLocked()
	}
	if err := c.fsys.WriteFile(c.name, append([]byte(nil), c.data...)); err != nil {
		return err
	}
	c.dirty, c.flushed = false, int64(len(c.data))
	return nil
}

// open is name's contents for one more description: the shared ones, cut
// to nothing if trunc, or new ones loaded by load: the file in place, or
// its bytes. With create the caller is making the file, and contents that
// are there already are errMadeMeanwhile.
func (w *written) open(fsys WritableFS, name string, trunc, create bool, load func() ([]byte, fsattr.BlockFile, error)) (*contents, error) {
	var zap *shmObj
	defer func() { zap.zapAfter() }() // BUG-0159: after the locks, mapped pages past the end go
	w.wmu.Lock()
	defer w.wmu.Unlock()
	if c := w.files[name]; c != nil {
		if create {
			return nil, errMadeMeanwhile
		}
		c.opens++
		if trunc {
			c.mu.Lock()
			zap = c.sh
			err := c.truncLocked(0)
			if err == nil && c.blk == nil && c.sh == nil {
				err = c.flushLocked()
			}
			c.mu.Unlock()
			if err != nil {
				c.opens--
				return nil, err
			}
		}
		return c, nil
	}
	data, bf, err := load()
	if err != nil {
		return nil, err
	}
	c := &contents{fsys: fsys, name: name, data: data, flushed: int64(len(data)), opens: 1}
	if bf != nil {
		if c.blk, err = newBlockState(bf); err != nil {
			if cl, ok := bf.(io.Closer); ok {
				cl.Close() // its hold (W45-S04)
			}
			return nil, err
		}
	}
	if w.files == nil {
		w.files = map[string]*contents{}
	}
	w.files[name] = c
	return c, nil
}

// has says whether a writer has name's contents open.
func (w *written) has(name string) bool {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	return w.files[name] != nil
}

// share is name's contents for a read-only description, if a writer has
// them (nil otherwise: the reader reads the file system).
func (w *written) share(name string) *contents {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	c := w.files[name]
	if c != nil {
		c.opens++
	}
	return c
}

// size is the size of name's contents if they are open.
func (w *written) size(name string) (int64, bool) {
	w.wmu.Lock()
	c := w.files[name]
	w.wmu.Unlock()
	if c == nil {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sizeLocked(), true
}

// pendingSectors is how much of an open file's contents waits to be written
// back, in 512-byte units (W46-S04: st_blocks counts it as held).
func (w *written) pendingSectors(name string) uint64 {
	w.wmu.Lock()
	c := w.files[name]
	w.wmu.Unlock()
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pendingSectorsLocked()
}

func (c *contents) pendingSectorsLocked() uint64 {
	if c.blk == nil {
		return 0
	}
	return uint64(len(c.blk.pages)) * PageSize / 512
}

// release ends one description's share; the last one's leaves the table.
func (w *written) release(c *contents) {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	if c.opens--; c.opens > 0 {
		return
	}
	for name, o := range w.files {
		if o == c {
			delete(w.files, name)
		}
	}
	if c.id != (fileID{}) && w.byID[c.id] == c {
		delete(w.byID, c.id)
	}
	c.closeBlocks()
}

// change runs op (an unlink or a rename in the file system) with the
// contents at from (and, for a rename, under from/ and at to) locked, so no
// write-back lands between the two; after op succeeds those at from are
// detached (to == "") or moved to to, and those at to detached.
func (w *written) change(from, to string, op func() error) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	var names []string
	for name := range w.files {
		if name == from || name == to && to != "" || to != "" && strings.HasPrefix(name, from+"/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	cs := make([]*contents, len(names))
	for i, name := range names {
		cs[i] = w.files[name]
		cs[i].mu.Lock()
	}
	var err error
	for i, name := range names { // W33-S03: what op frees is read into memory first
		if err == nil && (name == to || to == "") {
			err = cs[i].detachLocked()
		}
	}
	if err == nil {
		err = op()
	}
	if err == nil {
		moved := map[string]*contents{}
		for i, name := range names {
			delete(w.files, name)
			if name == to || to == "" {
				cs[i].name = "" // replaced, or unlinked: never written back
			} else {
				cs[i].name = to + strings.TrimPrefix(name, from)
				moved[cs[i].name] = cs[i]
			}
		}
		for name, c := range moved {
			w.files[name] = c
		}
	}
	for _, c := range cs {
		c.mu.Unlock()
	}
	return err
}

// statSize is info with the size of its open contents, if there are any.
func (w *written) statSize(name string, info fs.FileInfo) fs.FileInfo {
	if info == nil || !info.Mode().IsRegular() {
		return info
	}
	if n, open := w.size(name); open {
		return sizedInfo{info, n, w.pendingSectors(name)}
	}
	return info
}
