package proc

import (
	"io"
	"strings"
	"syscall"

	"burrow/kernel/fs/devfs"
	"burrow/kernel/vfs"
)

// brk: grow or shrink the heap that starts after the program's segments.
// Linux semantics: the result is the (new or unchanged) break, never an error.
// Growing stops at a mapping (BUG-0264).
func sysBrkFn(p *Process, a [6]uint64) (int64, bool) {
	p.mem.placing.Lock()
	defer p.mem.placing.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	want := a[0]
	if want < p.brkStart || want >= p.mem.Layout.MmapBase {
		return ok(int64(p.brk))
	}
	oldTop, newTop := pageUp(p.brk), pageUp(want)
	switch {
	case newTop > oldTop:
		if _, busy := p.mem.busyEnd(oldTop, newTop-oldTop); busy {
			return ok(int64(p.brk))
		}
		if err := p.mem.Reserve(oldTop, newTop-oldTop, ProtWrite, false); err != nil {
			return ok(int64(p.brk))
		}
	case newTop < oldTop:
		p.mem.Unmap(newTop, oldTop-newTop)
	}
	p.brk = want
	return ok(int64(p.brk))
}

const (
	protWrite   = 2
	protExec    = 4
	mapShared   = 0x01
	mapPrivate  = 0x02
	mapFixed    = 0x10
	mapAnon     = 0x20
	mmapMaxSize = 1 << 46 // reservations are free (area.go): the Go runtime asks for hundreds of MiB
)

// mmap: anonymous private memory (W9), device memory with MAP_SHARED
// (/dev/fb0, W11), private mappings of regular files (W14-S05), and shared
// anonymous memory and shared objects with MAP_SHARED (W18-S03).
func sysMmapFn(p *Process, a [6]uint64) (int64, bool) {
	p.mem.placing.Lock() // BUG-0264: the address chosen is the address reserved
	defer p.mem.placing.Unlock()
	addr, n, prot, flags := a[0], a[1], a[2], a[3]
	switch {
	case n == 0:
		return ok(-int64(syscall.EINVAL))
	case n > mmapMaxSize:
		return ok(-int64(syscall.ENOMEM))
	}
	n = pageUp(n)
	if e := mmapValidate(flags); e != 0 { // MAP_SYNC (mapsync.go, W45-S04)
		return ok(e)
	}
	if e := p.wxCheck("mmap", prot); e != 0 { // W38-S05
		return ok(e)
	}
	var pr Prot
	if prot&protWrite != 0 {
		pr |= ProtWrite
	}
	if prot&protExec != 0 {
		pr |= ProtExec
	}
	if flags&mapAnon == 0 {
		f := p.fds.get(a[4])
		if f == nil {
			return ok(-int64(syscall.EBADF))
		}
		if _, isDev := device(f).(Mappable); isDev {
			return ok(p.mmapDevice(a[4], a[5], n, flags, pr, flags&mapFixed != 0, addr))
		}
		if d, isBuf := device(f).(bufferMapper); isBuf { // W60-S07
			return ok(p.mmapBuffer(f, d, a[5], n, flags, pr, prot&7 == 0, addr))
		}
		if sf, isShm := f.f.(*shmFile); isShm && flags&mapShared != 0 { // W18-S03
			return ok(p.mmapShm(f, sf.o, a[5], n, flags, pr, prot&7 == 0, addr))
		}
		return ok(p.mmapFile(f, a[5], n, flags, prot, pr, addr))
	}
	if flags&(mapShared|mapPrivate) == 0 { // BUG-0302
		return ok(-int64(syscall.EINVAL))
	}
	if flags&mapShared != 0 { // shared anonymous memory: an unnamed object fork shares (W18-S03)
		return ok(p.mmapShared(newShmObj(p.sys.nu, "", int64(n)), 0, n, flags, pr, prot&7 == 0, addr))
	}
	addr, e := p.pickAddrFlags(addr, n, flags)
	if e != 0 {
		return ok(e)
	}
	if err := p.mem.Reserve(addr, n, pr, prot&7 == 0); err != nil {
		return ok(-int64(syscall.ENOMEM))
	}
	return ok(int64(addr))
}

// mmapFile maps n bytes of a regular file from offset off, privately:
// pages fill from the file at first touch, writes stay in the process.
// A read-only MAP_SHARED mapping of a file no one writes is the same
// thing; one of a file open for writing, and a writable one of a
// descriptor open read-write, share its bytes (W43-S01, mapshared.go); a
// writable one of a read-only descriptor is EACCES, as on Linux.
func (p *Process) mmapFile(f *file, off, n, flags, prot uint64, pr Prot, addr uint64) int64 {
	r, isR := f.f.(io.ReaderAt)
	if _, isDev := f.f.(interface{ Device() devfs.Device }); !isR || isDev {
		return -int64(syscall.ENODEV) // pipes, the terminal, devices without memory
	}
	if st, err := f.f.Stat(); err != nil || st.IsDir() {
		return -int64(syscall.ENODEV)
	}
	switch {
	case off%PageSize != 0 || int64(off) < 0 || flags&(mapShared|mapPrivate) == 0:
		return -int64(syscall.EINVAL)
	case f.flags&oAccMode == oWRONLY:
		return -int64(syscall.EACCES)
	case flags&mapShared != 0 && prot&protWrite != 0 && f.flags&oAccMode != oRDWR:
		return -int64(syscall.EACCES)
	}
	if prot&protExec != 0 && f.getPath() != "" && p.mountFlags(f.getPath())&vfs.NoExec != 0 {
		return -int64(syscall.EPERM) // BUG-0323
	}
	name := "" // BUG-0115: maps names the file
	if f.getPath() != "" {
		name = "/" + f.getPath()
	}
	readOnly := flags&mapShared != 0 && f.flags&oAccMode != oRDWR // for good: mprotect too (BUG-0323)
	if wf, isW := f.f.(*wfile); isW && flags&mapShared != 0 {
		return p.mmapSharedFile(wf, off, n, flags, pr, prot&7 == 0, readOnly, addr, name)
	}
	if flags&mapShared != 0 && prot&protWrite != 0 {
		return -int64(syscall.ENODEV) // a regular file Burrow cannot write in place
	}
	addr, e := p.pickAddrFlags(addr, n, flags)
	if e != 0 {
		return e
	}
	a := area{start: addr, end: addr + n, prot: pr, none: prot&7 == 0, file: r, off: int64(off), name: name, readOnly: readOnly}
	if err := p.mem.reserve(a); err != nil {
		return -int64(syscall.ENOMEM)
	}
	return int64(addr)
}

// pickAddr chooses where n bytes go: addr itself for MAP_FIXED (what was
// there is unmapped), else a free hint (mmaphint.go), else the next free
// range above mmapBase. The caller holds mem.placing until it has reserved
// the range (BUG-0264).
func (p *Process) pickAddr(addr, n uint64, fixed bool) (uint64, int64) {
	if !fixed && addr != 0 {
		return p.pickAddrFlags(addr, n, 0)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if fixed {
		if addr%PageSize != 0 || addr >= UserTop || n > UserTop-addr {
			return 0, -int64(syscall.EINVAL)
		}
		p.mem.Unmap(addr, n) // MAP_FIXED replaces what was there
		return addr, 0
	}
	// past MAP_FIXED leftovers and mappings made at hints, all of the range;
	// at the top, from the bottom again: what was unmapped is free (BUG-0323)
	va, found := p.mem.findFree(p.mmapNext, UserTop, n)
	if !found {
		low := p.mem.Layout.MmapBase
		if low == 0 {
			low = mmapBase
		}
		if va, found = p.mem.findFree(low, UserTop, n); !found {
			return 0, -int64(syscall.ENOMEM)
		}
	}
	p.mmapNext = va + n + PageSize // one unmapped guard page between mappings
	return va, 0
}

// mprotect: new protection for mapped memory (musl opens a thread's stack
// with it). PROT_NONE makes every page inaccessible, touched or not (W38-S05:
// touched ones used to stay readable).
func sysMprotectFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0]%PageSize != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	if e := p.wxCheck("mprotect", a[2]); e != 0 { // W38-S05
		return ok(e)
	}
	var pr Prot
	if a[2]&protWrite != 0 {
		pr |= ProtWrite
	}
	if a[2]&protExec != 0 {
		pr |= ProtExec
	}
	switch err := p.mem.Protect(a[0], pageUp(a[1]), pr, a[2]&7 == 0); {
	case err == errNotMapped:
		return ok(-int64(syscall.ENOMEM))
	case err == errSealed: // BUG-0230
		return ok(-int64(syscall.EACCES))
	case err != nil:
		return ok(-int64(syscall.EINVAL))
	}
	return ok(0)
}

func init() { table[10] = sysMprotectFn }

func sysMunmapFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0]%PageSize != 0 || a[0] >= UserTop || a[1] == 0 || a[1] > UserTop-a[0] {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(errno(p.mem.Unmap(a[0], pageUp(a[1]))))
}

// msync(addr, len, flags) (W29-S03): since W43-S01 the files mapped
// shared in the range are written back (mapshared.go); the arguments are
// checked as Linux checks them: addr page-aligned, flags
// MS_ASYNC (1), MS_INVALIDATE (2), MS_SYNC (4) but not both ASYNC and
// SYNC, and the range mapped (ENOMEM).
func sysMsyncFn(p *Process, a [6]uint64) (int64, bool) {
	const msAsync, msInvalidate, msSync = 1, 2, 4
	switch {
	case a[0]%PageSize != 0, a[2]&^(msAsync|msInvalidate|msSync) != 0, a[2]&msAsync != 0 && a[2]&msSync != 0:
		return ok(-int64(syscall.EINVAL))
	case a[1] == 0:
		return ok(0)
	}
	if !p.mem.Covered(a[0], pageUp(a[1])) {
		return ok(-int64(syscall.ENOMEM))
	}
	if err := p.mem.msyncFiles(a[0], pageUp(a[1])); err != nil { // W43-S01: shared file mappings
		return ok(errno(err))
	}
	if a[2]&msSync != 0 { // to the disk, as fsync (BUG-0323)
		return ok(errno(p.syncMapped(a[0], pageUp(a[1]))))
	}
	return ok(0)
}

// syncMapped syncs the file systems of the files mapped shared in
// [va, va+n).
func (p *Process) syncMapped(va, n uint64) error {
	one, can := p.files().(interface{ SyncAt(string) error })
	for _, name := range p.mem.sharedNames(va, n) {
		if can && one.SyncAt(strings.TrimPrefix(name, "/")) == nil {
			continue
		}
		return p.sys.syncFiles() // renamed or removed since: every file system
	}
	return nil
}

func init() { table[26] = sysMsyncFn }
