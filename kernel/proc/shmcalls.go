package proc

// shmcalls.go - the calls over shared objects (W18-S03, shm.go): open and
// unlink under /dev/shm (shm_open, shm_unlink), memfd_create, and
// mmap(MAP_SHARED) of such an object or of anonymous memory. Never maps an
// object's frame copy-on-write. Docs: POSIX_COVERAGE.md.

import (
	"strings"
	"syscall"
)

const (
	mfdCloexec      = 1
	mfdAllowSealing = 2
	memfdNameMax    = 249 // as Linux: 255 less "memfd:"
)

// openShm opens /dev/shm/<name> (path is its io/fs path), creating it with
// O_CREAT (and failing with O_EXCL if it exists), with an owner and a mode
// as a file has (BUG-0321: any user could open another's).
func (p *Process) openShm(path string, flags int, mode uint32) (*file, error) {
	s, t := p.sys, &p.jail().ipc.shmNames // W39-S02: the IPC namespace's
	name := strings.TrimPrefix(path, shmPrefix)
	if strings.Contains(name, "/") {
		return nil, syscall.EINVAL
	}
	c := p.Cred()
	n := p.newAttrs(&c, path, unixToMode(mode), false)
	t.mu.Lock()
	o := t.m[name]
	switch {
	case o != nil && flags&(oCreat|oExcl) != oCreat|oExcl && !c.allows(o.info(), accessWant(flags)):
		t.mu.Unlock()
		return nil, syscall.EACCES
	case o != nil && flags&oCreat != 0 && flags&oExcl != 0:
		t.mu.Unlock()
		return nil, syscall.EEXIST
	case o == nil && flags&oCreat == 0:
		t.mu.Unlock()
		return nil, syscall.ENOENT
	case o == nil:
		o = newShmObj(s.nu, name, 0)
		o.names, o.uid, o.gid, o.mode = 1, n.UID, n.GID, n.Mode
		if t.m == nil {
			t.m = map[string]*shmObj{}
		}
		t.m[name] = o
	}
	t.mu.Unlock()
	if flags&oTrunc != 0 && flags&oAccMode != oRDONLY {
		o.truncate(0)
		o.zapPastEnd() // BUG-0159
	}
	f := newFile(openShm(o), nil)
	f.setPath(path)
	f.flags = flags & (oAccMode | oNonblock)
	return f, nil
}

// unlinkShm removes /dev/shm/<name>; the object lives on while open or mapped.
func (p *Process) unlinkShm(path string) int64 {
	t := &p.jail().ipc.shmNames // W39-S02
	name := strings.TrimPrefix(path, shmPrefix)
	c := p.Cred()
	t.mu.Lock()
	o := t.m[name]
	if o != nil && !c.owns(o.info()) { // the directory is sticky, as Linux's
		t.mu.Unlock()
		return -int64(syscall.EPERM)
	}
	delete(t.m, name)
	t.mu.Unlock()
	if o == nil {
		return -int64(syscall.ENOENT)
	}
	o.mu.Lock()
	o.names--
	o.refs++ // dropped at once: frees the frames if nothing else holds it
	o.mu.Unlock()
	o.unref()
	return 0
}

// linkShm gives the object /dev/shm/<from> the name /dev/shm/<to> too
// (W29-S02: musl's sem_open makes a semaphore as a temporary object and
// links it to its name, so the name appears only once it is whole).
func (p *Process) linkShm(fromPath, toPath string) int64 {
	t := &p.jail().ipc.shmNames // W39-S02
	from, to := strings.TrimPrefix(fromPath, shmPrefix), strings.TrimPrefix(toPath, shmPrefix)
	if strings.Contains(to, "/") {
		return -int64(syscall.EINVAL)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	o := t.m[from]
	switch {
	case o == nil:
		return -int64(syscall.ENOENT)
	case t.m[to] != nil:
		return -int64(syscall.EEXIST)
	}
	o.mu.Lock()
	o.names++
	o.mu.Unlock()
	t.m[to] = o
	return 0
}

// memfd_create(name, flags): an object with no name in any directory.
func sysMemfdCreateFn(p *Process, a [6]uint64) (int64, bool) {
	if a[1]&^(mfdCloexec|mfdAllowSealing|mfdNoexecSeal|mfdExec) != 0 || a[1]&(mfdNoexecSeal|mfdExec) == mfdNoexecSeal|mfdExec {
		return ok(-int64(syscall.EINVAL))
	}
	name, err := p.mem.CString(a[0], memfdNameMax+1)
	if err != nil {
		return ok(-int64(syscall.EINVAL))
	}
	o := newShmObj(p.sys.nu, "memfd:"+name, 0)
	o.seals = memfdSeals(a[1]) // BUG-0230
	c := p.Cred()
	o.uid, o.gid = c.UID[idFS], c.GID[idFS]
	f := newFile(openShm(o), nil)
	f.flags = oRDWR
	n, err := p.fds.add(f, 0, a[1]&mfdCloexec != 0)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

// mmapShared maps n bytes of o from offset off at addr (or where there is
// room), MAP_SHARED: every process mapping o sees the same frames.
func (p *Process) mmapShared(o *shmObj, off, n, flags uint64, pr Prot, none bool, addr uint64) int64 {
	return p.mmapObject(o, off, n, flags, pr, none, false, addr)
}

// mmapObject is mmapShared; readOnly keeps mprotect from making it writable.
func (p *Process) mmapObject(o *shmObj, off, n, flags uint64, pr Prot, none, readOnly bool, addr uint64) int64 {
	if off%PageSize != 0 || int64(off) < 0 {
		return -int64(syscall.EINVAL)
	}
	if pr&ProtWrite != 0 && o.sealedAgainstWrites() { // BUG-0230
		return -int64(syscall.EPERM)
	}
	addr, e := p.pickAddrFlags(addr, n, flags)
	if e != 0 {
		return e
	}
	if err := p.mem.ReserveShared(addr, n, pr, none, readOnly, o, int64(off)); err != nil {
		return -int64(syscall.ENOMEM)
	}
	return int64(addr)
}

func init() {
	table[319] = sysMemfdCreateFn
}
