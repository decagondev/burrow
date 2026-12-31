package proc

import (
	"burrow/kernel/cgroup"
	"bytes"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"

	"burrow/kernel/pagecache"
)

// ErrFault is EFAULT: an address the process has no (suitable) page at.
var ErrFault = errors.New("proc: bad user address")

// Mem is one process's memory: an address space in the nucleus, the
// frames proc allocated for it page by page, and the areas whose pages get
// frames when first touched (area.go). Since W18 a frame may be shared
// with other processes of the family (copy-on-write fork, cow.go). Safe
// for concurrent use.
type Mem struct {
	mu memLock // with the nucleus's share, if there is one (quickshare.go)
	// placing is held from choosing a mapping's address until it is reserved
	// (BUG-0264: mmap, mremap, shmat, brk), so that two threads never get the
	// same free range, nor one the range another's MAP_FIXED has just
	// cleared. Taken before every other lock of proc.
	placing sync.Mutex
	cg      atomic.Pointer[cgroup.Group] // whose frames these are (W39-S04, cgcharge.go); nil: nobody's
	nu      Nucleus
	as      uint64
	pages   map[uint64]page     // page-aligned va -> its frame
	devices bool                // some pages may be a device's (MapDevice, or the parent's): resident counts them
	areas   []area              // sorted, disjoint
	refs    *frameRefs          // owners of shared frames, one table per family
	sysv    map[uint64]*sysvSeg // SysV segments attached here, by address (W18-S04)

	shmHeld   map[*shmObj]bool // the shared objects its areas map, each held once (shmhold.go)
	filesHeld map[*wfile]bool  // the written files they map (BUG-0152)

	Layout Layout // where execve put the stack, mmap, PIE and interpreter (W38-S05, layout.go)

	// sharers counts the processes beyond the first that use this address
	// space (W41-S09: clone's CLONE_VM without CLONE_THREAD, sharevm.go)
	sharers atomic.Int32

	// barriers holds membarrier's registrations for this address space
	// (W44-S03, membarrier.go): fork and execve start a new Mem without.
	barriers atomic.Uint32

	// asLimit is the soft RLIMIT_AS in bytes plus one, 0 for none (W46-S04,
	// aslimit.go): fork keeps it, execve sets it again
	asLimit atomic.Uint64

	// auxv is the auxiliary vector execve gave the program, AT_NULL last
	// (W44-S05: a core's NT_AUXV, coredump.go)
	auxv []uint64

	// quick is what the nucleus may fill by itself (W55-S02, quickshare.go);
	// noQuick: it has no share and gets none; quickHeld: it is given no range
	quick              *quickShare
	noQuick, quickHeld bool
	// futexOffered: the nucleus answers futex calls that wait for nothing;
	// futexHeld: it never may (W55-S03, quickfutex.go)
	futexOffered, futexHeld atomic.Bool
}

type page struct {
	pa       uint64
	prot     Prot             // what the program may do; the mapping may allow less (cow)
	device   bool             // device memory (a framebuffer): never freed, shared by fork
	cow      bool             // the frame may be shared: mapped read-only until a write
	shm      *shmObj          // the frame is this shared object's (W18-S03): never cow, never freed here
	cache    *pagecache.Cache // the frame is this page cache's (W33-S02, cachemap.go): always cow, unpinned, never freed here
	readOnly bool             // device memory of a read-only descriptor: mprotect gives no writing (BUG-0323)
	none     bool             // PROT_NONE (W38-S05): kept, but not mapped, so any access faults
}

func NewMem(nu Nucleus) (*Mem, error) {
	as, err := nu.NewSpace()
	if err != nil {
		return nil, fmt.Errorf("proc: new address space: %w", err)
	}
	m := &Mem{as: as, pages: map[uint64]page{}, refs: newFrameRefs(), Layout: FixedLayout}
	m.mu.m = m
	m.nu = charging(nu, m) // W39-S04: frames charged to the Mem's cgroup (cgcharge.go)
	return m, nil
}

// Space is the nucleus handle (for StartThread).
func (m *Mem) Space() uint64 { return m.as }

func pageDown(v uint64) uint64 { return v &^ (PageSize - 1) }
func pageUp(v uint64) uint64   { return (v + PageSize - 1) &^ (PageSize - 1) }

// MapAnon backs [va, va+n) with fresh zeroed pages now (ELF segments, the
// first stack). Pages already there keep their contents and get prot added
// (segments may share a page). mmap and brk use Reserve instead.
func (m *Mem) MapAnon(va, n uint64, prot Prot) error {
	if n == 0 || va >= UserTop || n > UserTop-va {
		return ErrFault
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for p := pageDown(va); p < va+n; p += PageSize {
		if old, ok := m.pages[p]; ok {
			if old.device {
				return ErrFault // device memory is never widened or replaced here
			}
			if old.prot|prot != old.prot { // widen: remap the same frame
				old.prot |= prot
				if err := m.remapLocked(p, old); err != nil {
					return err
				}
				m.pages[p] = old
			}
			continue
		}
		pa, err := m.nu.PageAlloc()
		if err != nil {
			return err
		}
		if err := m.nu.Map(m.as, p, pa, PageSize, prot); err != nil {
			m.nu.PageFree(pa)
			return err
		}
		m.pages[p] = page{pa: pa, prot: prot}
	}
	return nil
}

// MapDevice maps n bytes of device memory at physical pa to va, replacing
// nothing: [va, va+n) must be free. The pages stay the device's.
func (m *Mem) MapDevice(va, pa, n uint64, prot Prot) error {
	if n == 0 || va%PageSize != 0 || pa%PageSize != 0 || va >= UserTop || n > UserTop-va {
		return ErrFault
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for off := uint64(0); off < n; off += PageSize {
		if _, taken := m.pages[va+off]; taken {
			return ErrFault
		}
	}
	if err := m.nu.Map(m.as, va, pa, n, prot); err != nil {
		return err
	}
	m.devices = true
	for off := uint64(0); off < n; off += PageSize {
		m.pages[va+off] = page{pa: pa + off, prot: prot, device: true}
	}
	return nil
}

// keepReadOnly marks the pages in [va, va+n) as never to be made writable:
// device memory from a descriptor opened for reading.
func (m *Mem) keepReadOnly(va, n uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.pagesIn(va, va+n) {
		pg := m.pages[p]
		pg.readOnly = true
		m.pages[p] = pg
	}
}

// Unmap removes the areas and frees the pages in [va, va+n) (absent ones
// are skipped).
func (m *Mem) Unmap(va, n uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.unmapLocked(va, n)
}

// unmapPageLocked takes pg's mapping at va away; a PROT_NONE page has
// none (W38-S05), and the nucleus refuses to unmap what is not mapped.
func (m *Mem) unmapPageLocked(va uint64, pg page) error {
	if pg.none {
		return nil
	}
	return m.nu.Unmap(m.as, va, PageSize)
}

func (m *Mem) unmapLocked(va, n uint64) error {
	m.replaceAreasLocked(pageDown(va), pageUp(va+n))
	return m.dropPagesLocked(m.pagesIn(va, va+n))
}

// dropPagesLocked unmaps the backed pages vas (ascending) and lets their
// frames go, a run of neighbours in one call to the nucleus (BUG-0275: a
// call a page interrupts every other CPU of the process once a page).
func (m *Mem) dropPagesLocked(vas []uint64) error {
	for i := 0; i < len(vas); {
		none := m.pages[vas[i]].none // PROT_NONE: nothing mapped (W38-S05)
		j := i + 1
		for j < len(vas) && vas[j] == vas[j-1]+PageSize && m.pages[vas[j]].none == none {
			j++
		}
		if !none {
			if err := m.nu.Unmap(m.as, vas[i], uint64(j-i)*PageSize); err != nil {
				return err
			}
		}
		for ; i < j; i++ {
			m.releaseLocked(m.pages[vas[i]])
			delete(m.pages, vas[i])
		}
	}
	return nil
}

// Mapped reports whether every page of [va, va+n) is backed or reserved.
func (m *Mem) Mapped(va, n uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.coveredLocked(va, va+n)
}

// access walks [va, va+len(buf)) page by page; each needs `need` in its
// prot. writes: the kernel writes the pages, so a cow page is made this
// process's own first (W18-S01).
func (m *Mem) access(va uint64, n int, need Prot, writes bool, each func(frame []byte, off, done, k int)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for done := 0; done < n; {
		cur := va + uint64(done)
		pg, ok := m.pages[pageDown(cur)]
		if !ok && cur < UserTop { // first touch of an area page: back it now
			a, inArea := m.areaAt(cur)
			if !inArea || a.none || a.prot&need != need {
				return ErrFault
			}
			var err error
			if pg, err = m.fillLocked(pageDown(cur), a); err != nil {
				return err
			}
			ok = true
		}
		if !ok || pg.prot&need != need || pg.none || cur >= UserTop {
			return ErrFault
		}
		// Device memory is not through the physmap, but [vdso] is RAM: read for
		// ptrace and /proc/<pid>/mem, as Linux does (W48-S02: gdb), never written.
		if pg.device && (writes || m.Layout.vdsoName(pageDown(cur)) != "[vdso]") {
			return ErrFault
		}
		if writes && pg.cow {
			var err error
			if pg, err = m.breakLocked(pageDown(cur), pg); err != nil {
				return err
			}
		}
		off := int(cur % PageSize)
		k := min(n-done, PageSize-off)
		each(m.nu.Frame(pg.pa), off, done, k)
		done += k
	}
	return nil
}

// CopyIn reads user memory into dst.
func (m *Mem) CopyIn(va uint64, dst []byte) error {
	return m.access(va, len(dst), 0, false, func(f []byte, off, done, k int) { copy(dst[done:done+k], f[off:off+k]) })
}

// CopyOut writes src to user memory the process may write.
func (m *Mem) CopyOut(va uint64, src []byte) error {
	return m.access(va, len(src), ProtWrite, true, func(f []byte, off, done, k int) { copy(f[off:off+k], src[done:done+k]) })
}

// load writes into any mapped page (the ELF loader filling read-only code).
func (m *Mem) load(va uint64, src []byte) error {
	return m.access(va, len(src), 0, true, func(f []byte, off, done, k int) { copy(f[off:off+k], src[done:done+k]) })
}

// CString reads a NUL-terminated string of fewer than max bytes; one
// with no NUL in max bytes is ENAMETOOLONG, as Linux says for a path of
// PATH_MAX (callers reading other strings map it to their own errno:
// E2BIG, EINVAL). It was EFAULT, which tarfile's CVE-2025-4517 test took
// for a bad address (W29-S03).
func (m *Mem) CString(va uint64, max int) (string, error) {
	var out []byte
	var page [4096]byte
	for len(out) < max { // a page's rest at a time, never past a page it may not have
		at := va + uint64(len(out))
		chunk := page[:min(4096-int(at&4095), max-len(out))]
		if err := m.CopyIn(at, chunk); err != nil {
			return "", err
		}
		if i := bytes.IndexByte(chunk, 0); i >= 0 {
			return string(append(out, chunk[:i]...)), nil
		}
		out = append(out, chunk...)
	}
	return "", syscall.ENAMETOOLONG
}

// Pages lists the mapped pages in address order (for tests and `ps`).
func (m *Mem) Pages() []uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]uint64, 0, len(m.pages))
	for va := range m.pages {
		out = append(out, va)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Clone makes the child's memory for fork: the same areas, and every page
// shared with m copy-on-write (W18-S01; until then an eager copy, W10).
func (m *Mem) Clone() (*Mem, error) {
	c, err := NewMem(m.nu)
	if err != nil {
		return nil, err
	}
	c.refs, c.Layout = m.refs, m.Layout // W38-S05: fork keeps the layout
	c.cg.Store(m.cg.Load())             // W39-S04: and the cgroup its frames are charged to
	c.asLimit.Store(m.asLimit.Load())   // W46-S04: and its RLIMIT_AS
	m.mu.Lock()
	defer m.mu.Unlock()
	var skip func(va uint64) bool
	c.devices = m.devices
	c.areas, skip = m.forkAreasLocked() // W44-S03: MADV_DONTFORK and WIPEONFORK left out
	c.holdAreasLocked()                 // the child's areas hold their objects too (BUG-0039)
	for at, g := range m.sysv {         // the child is attached too (shm_nattch counts it)
		if c.sysv == nil {
			c.sysv = map[uint64]*sysvSeg{}
		}
		c.sysv[at] = g
		g.attach(0)
	}
	if bm, ok := m.nu.(BatchMapper); ok {
		if err := m.cloneBatchedLocked(c, bm, skip); err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	}
	for va, pg := range m.pages {
		if skip != nil && skip(va) {
			continue
		}
		if err := m.shareInto(c, va, pg); err != nil {
			c.Close()
			return nil, err
		}
	}
	return c, nil
}

// Close frees every frame and the address space. The process's threads
// must be gone (the nucleus refuses with EBUSY otherwise).
func (m *Mem) Close() error {
	if m.sharers.Add(-1) >= 0 { // W41-S09: another process still runs in it
		return nil
	}
	m.sharers.Store(0)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.nu.DestroySpace(m.as); err != nil {
		return err
	}
	m.stopQuickLocked()
	own := make([]uint64, 0, len(m.pages))
	for _, pg := range m.pages {
		switch {
		case pg.shm != nil:
			pg.shm.unref()
		case pg.cache != nil:
			pg.cache.Unpin(pg.pa)
		case !pg.device:
			own = append(own, pg.pa)
		}
	}
	for _, pa := range m.refs.releaseAll(own) { // one lock for every frame (W18-S06)
		m.nu.PageFree(pa)
	}
	m.pages = map[uint64]page{}
	for at, g := range m.sysv { // exit and execve detach every SysV segment
		delete(m.sysv, at)
		g.detach(0)
	}
	m.areas = nil
	m.holdAreasLocked() // after the pages: the last holder frees the frames
	return nil
}
