package proc

// mapshared.go - writable MAP_SHARED mappings of regular files (W43-S01,
// BUG-0150: Go's linker maps its output file read-write and shared, and
// has no other way to write it). A file open for writing has shared
// contents (wshare.go); a shared mapping of it gives the contents a shared
// memory object (shm.go) filled with the file's bytes, and while the object
// is there every read, write, truncate and stat of the file goes to it, so
// the descriptors and every process mapping it see the same bytes, as
// Linux's page cache gives. The bytes go back to the file at msync, fsync,
// the last close, the syncer's flush, and when the last mapping goes (the
// object's holds drop to the contents' own: unref calls unmapped); then
// the object is dropped and its frames freed. The mapping holds the
// contents open, so they outlive the descriptor that made it.
// Lock order: a Mem's mu, then System.wmu, then a contents' mu, then the
// object's mu (rw and unref are called under the ones before them).
// Never maps a file that is not a writer's contents shared; a read-only
// MAP_SHARED of a file no one writes stays a private mapping (memcalls.go).
// Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md, POSIX_COVERAGE.md.

import (
	"io"
	"slices"
	"syscall"
)

// fileMap ties a shared object to the contents it holds while mapped.
type fileMap struct {
	c *contents
	w *written // nil in tests: nothing to release
}

// mmapSharedFile maps n bytes of wf's contents from off, shared.
// name is the file's path for /proc/<pid>/maps (W45-S03: HotSpot's
// System.map looks for its hsperfdata file there).
func (p *Process) mmapSharedFile(wf *wfile, off, n, flags uint64, pr Prot, none, readOnly bool, addr uint64, name string) int64 {
	if off%PageSize != 0 || int64(off) < 0 {
		return -int64(syscall.EINVAL)
	}
	o, err := wf.c.mapShared(p.sys.nu, wf.w)
	if err != nil {
		return -int64(syscall.ENOMEM)
	}
	defer o.unref() // the hold mapShared took for this call
	addr, e := p.pickAddrFlags(addr, n, flags)
	if e != 0 {
		return e
	}
	a := area{start: addr, end: addr + n, prot: pr, none: none, shm: o, off: int64(off), name: name, readOnly: readOnly}
	if err := p.mem.reserve(a); err != nil {
		return -int64(syscall.ENOMEM)
	}
	return int64(addr)
}

// mapShared is c's shared object, made and filled the first time, with one
// more hold on it for the caller (dropped once its mapping holds it). The
// object's first mapping holds the contents open, taken before c.mu (the
// table's lock comes first) and given back if the object was there already.
func (c *contents) mapShared(nu Nucleus, w *written) (*shmObj, error) {
	if w != nil {
		w.wmu.Lock()
		c.opens++
		w.wmu.Unlock()
	}
	o, made, err := c.mapSharedLocked(nu, w)
	if (!made || err != nil) && w != nil {
		w.release(c)
	}
	return o, err
}

func (c *contents) mapSharedLocked(nu Nucleus, w *written) (*shmObj, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sh != nil {
		c.sh.ref()
		return c.sh, false, nil
	}
	o := newShmObj(nu, "", 0)
	buf := make([]byte, 1<<20)
	for off, size := int64(0), c.sizeLocked(); off < size; {
		n, err := c.readAtLocked(buf, off)
		if n > 0 {
			if _, werr := o.rw(buf[:n], off, true); werr != nil {
				o.refs = 1
				o.unref()
				return nil, false, werr
			}
			off += int64(n)
		}
		if err == io.EOF || n == 0 {
			break
		}
		if err != nil {
			o.refs = 1
			o.unref()
			return nil, false, err
		}
	}
	o.truncate(c.sizeLocked())
	o.low = o.size
	o.refs = 2 // the contents' own, and the caller's
	o.fm = &fileMap{c: c, w: w}
	c.sh = o
	return o, true, nil
}

// unmapped runs when o's holds have dropped to the contents' own: the
// bytes go back to the file and the object goes.
func (fm *fileMap) unmapped(o *shmObj) {
	c := fm.c
	c.mu.Lock()
	o.mu.Lock()
	idle := o.refs == 1 && c.sh == o
	if idle {
		o.fm = nil
	}
	o.mu.Unlock()
	if !idle {
		c.mu.Unlock()
		return
	}
	err := c.syncShLocked()
	c.sh = nil
	if err == nil {
		err = c.flushLocked()
	}
	if err != nil {
		c.werr = err // BUG-0128: the next write says so
	}
	c.mu.Unlock()
	o.unref() // the contents' own hold: the frames go
	if fm.w != nil {
		fm.w.release(c)
	}
}

// syncShLocked copies the shared object's bytes into the contents' own
// (the memory copy, or the changed pages of a file written in place), from
// where flushLocked writes them back (c.mu held). Only the object's pages
// go: one without a frame was a hole or zeros in the file when it was
// filled and has not been written since, and the file is first cut to the
// smallest size the object reached, so what a shrink cleared reads as zero
// (W45-S04: a 10-byte file mapped at 4 GiB wrote 4 GiB of zeros back).
func (c *contents) syncShLocked() error {
	o := c.sh
	if o == nil {
		return nil
	}
	c.sh = nil
	defer func() { c.sh = o }()
	o.mu.Lock()
	size, low := o.size, min(o.low, o.size)
	pages := make([]int64, 0, len(o.frames))
	for i := range o.frames {
		if i*PageSize < size {
			pages = append(pages, i)
		}
	}
	o.low = size
	o.mu.Unlock()
	slices.Sort(pages)
	if err := c.truncLocked(low); err != nil {
		return err
	}
	if err := c.truncLocked(size); err != nil {
		return err
	}
	buf := make([]byte, PageSize)
	for _, i := range pages {
		off := i * PageSize
		n, err := o.rw(buf[:min(PageSize, size-off)], off, false)
		if n > 0 {
			if _, err := c.writeAtLocked(buf[:n], off); err != nil {
				return err
			}
		}
		if err != nil && err != io.EOF {
			return err
		}
	}
	c.dirty = true
	return nil
}

// shRead and the others serve the contents from the shared object while
// there is one (c.mu held).
func (c *contents) shSize() int64 {
	c.sh.mu.Lock()
	defer c.sh.mu.Unlock()
	return c.sh.size
}

func (c *contents) shRead(b []byte, off int64) (int, error) {
	n, err := c.sh.rw(b, off, false)
	if err == nil && n < len(b) {
		err = io.EOF
	}
	return n, err
}

// msyncFiles writes back the files mapped shared in [va, va+n).
func (m *Mem) sharedNames(va, n uint64) (names []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.areas {
		if a.shm != nil && a.name != "" && a.start < va+n && va < a.end && !slices.Contains(names, a.name) {
			names = append(names, a.name)
		}
	}
	return names
}

func (m *Mem) msyncFiles(va, n uint64) error {
	m.mu.Lock()
	var maps []*fileMap
	for _, a := range m.areas {
		if a.shm != nil && a.start < va+n && va < a.end {
			a.shm.mu.Lock()
			if fm := a.shm.fm; fm != nil {
				maps = append(maps, fm)
			}
			a.shm.mu.Unlock()
		}
	}
	m.mu.Unlock()
	var first error
	for _, fm := range maps {
		fm.c.mu.Lock()
		if err := fm.c.flushLocked(); err != nil && first == nil {
			first = err
		}
		fm.c.mu.Unlock()
	}
	return first
}
