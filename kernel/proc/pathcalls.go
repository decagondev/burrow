package proc

import (
	"errors"
	"io/fs"
	"path"
	"syscall"

	"burrow/kernel/fsattr"
	"burrow/kernel/vfs"
)

// open(2) flags (Linux x86-64)
const (
	oRDONLY    = 0
	oWRONLY    = 1
	oRDWR      = 2
	oAccMode   = 3
	oCreat     = 0x40
	oExcl      = 0x80
	oTrunc     = 0x200
	oAppend    = 0x400
	oDirectory = 0x10000
	oCloexec   = 0x80000

	atFDCWD          = -100
	atRemoveDir      = 0x200
	atSymlinkNofollw = 0x100
	atEmptyPath      = 0x1000
)

// at and atNoFollow (lookup.go, W19-S05) resolve the names of these calls.

func sysOpenFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.p.openAtNet(uint64(atFDCWD&0xFFFFFFFF), a[0], int(a[1]), uint32(a[2]), t.cancel(), t.netNS(), t.caller()))
}

func sysOpenatFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.p.openAtNet(a[0], a[1], int(a[2]), uint32(a[3]), t.cancel(), t.netNS(), t.caller()))
}

// openAt opens or creates (with mode, less the umask) a file; since W19-S04
// with the permission checks of perm.go (terminals, pseudo-terminals and
// /dev/shm are not files of the tree and are not checked).
func (p *Process) openAt(dirfd, nameVA uint64, flags int, mode uint32) int64 {
	return p.openAtCancel(dirfd, nameVA, flags, mode, nil)
}

// openAtCancel is openAt whose wait for a named pipe's other side a
// signal (cancel) ends.
func (p *Process) openAtCancel(dirfd, nameVA uint64, flags int, mode uint32, cancel <-chan struct{}) int64 {
	return p.openAtNet(dirfd, nameVA, flags, mode, cancel, p.netNS(), p.caller())
}

// openAtNet is openAtCancel by the thread who, whose network namespace is
// net (W41-S07: /proc/sys/net is that namespace's, /proc/thread-self who's).
func (p *Process) openAtNet(dirfd, nameVA uint64, flags int, mode uint32, cancel <-chan struct{}, net *netNS, who vfs.Caller) int64 {
	follow := flags&oNofollow == 0 && flags&(oCreat|oExcl) != oCreat|oExcl // O_EXCL creates the link's own name
	// /proc/<pid>/fd/N of a pipe, socket or the like: the same description (W23-S03)
	if res, done := p.openProcFD(dirfd, nameVA, flags, who); done {
		return res
	}
	name, err := p.atBy(dirfd, nameVA, follow, who)
	if err != nil {
		return errno(err)
	}
	return p.openName(name, p.endsInSlash(nameVA), flags, mode, cancel, net, who)
}

// openName is openAtNet for name, a link-free path already resolved
// (openat2 resolves with its own rules, W52-S02); slash says the name
// given ended in "/".
func (p *Process) openName(name string, slash bool, flags int, mode uint32, cancel <-chan struct{}, net *netNS, who vfs.Caller) int64 {
	follow := flags&oNofollow == 0 && flags&(oCreat|oExcl) != oCreat|oExcl
	var err error
	if flags&oPath != 0 { // W41-S05 (opath.go): a name, not an open file
		return p.openPath(name, follow, flags)
	}
	if name == "dev/tty" && p.cttyNone() { // BUG-0144: no controlling terminal, as Linux's ENXIO
		return -int64(syscall.ENXIO)
	}
	tf, isTTY := p.ttyByPath(name) // the console terminal (W14-S08) or the controlling one
	if isPTYPath(name) {           // a pseudo-terminal (W16-S03)
		c := p.Cred()
		if tf, err = p.sys.openPTY(name, c.UID[idFS], c.GID[idFS]); err != nil {
			return errno(err)
		}
		tf.setPath(name)
		isTTY = true
	}
	if res, isMem := p.openMem(name, flags); isMem { // another process's memory (W35-S02)
		return res
	}
	if flags&oAccMode != oRDONLY { // a thread's name (comm.go), the login uid (loginuid.go, W37-S02)
		cf, e, isComm := p.openComm(name)
		if !isComm {
			cf, e, isComm = p.openLogin(name)
		}
		if !isComm {
			cf, e, isComm = p.openOOM(name) // W41-S05 (oomscore.go)
		}
		if !isComm {
			cf, e, isComm = p.openIDMap(name) // W41-S08 (idmap.go)
		}
		if !isComm {
			cf, e, isComm = p.openCoreFilter(name) // W44-S05 (corepattern.go)
		}
		if isComm {
			if e < 0 {
				return e
			}
			d := newFile(cf, nil)
			d.setPath(name)
			d.flags = flags &^ (oCreat | oExcl | oTrunc | oCloexec)
			n, err := p.fds.add(d, 0, flags&oCloexec != 0)
			if err != nil {
				d.unref()
				return errno(err)
			}
			return int64(n)
		}
	}
	if res, isCg := p.openCgroup(name, flags); isCg { // a cgroup2 file (W39-S04, cgfiles.go)
		return res
	}
	if res, isNet := p.openProcNet(name, flags, net); isNet { // /proc/net (W44-S04, procnet.go)
		return res
	}
	if res, isNet := p.openSysctl(name, flags, net); isNet { // /proc/sys/net (W41-S06, sysctlnet.go)
		return res
	}
	if isShmPath(name) { // POSIX shared memory (W18-S03)
		f, err := p.openShm(name, flags)
		if err != nil {
			return errno(err)
		}
		n, err := p.fds.add(f, 0, flags&oCloexec != 0)
		if err != nil {
			f.unref()
			return errno(err)
		}
		return int64(n)
	}
	if isTTY {
		tf.flags = flags & (oAccMode | oNonblock)
		n, err := p.fds.add(tf, 0, flags&oCloexec != 0)
		if err != nil {
			tf.unref()
			return errno(err)
		}
		return int64(n)
	}
	fsys := p.files()
	c := p.Cred()
	info, statErr := p.statPath(name, follow)
	exists := statErr == nil
	if exists && isLink(info) && flags&oNofollow != 0 {
		return -int64(syscall.ELOOP) // O_NOFOLLOW on a link, as Linux
	}
	if exists && flags&oCreat != 0 && flags&oExcl != 0 {
		return -int64(syscall.EEXIST) // BUG-0205: before EISDIR and permission, as Linux's open_last_lookups
	}
	if exists && info.IsDir() && (flags&oAccMode != oRDONLY || flags&oCreat != 0 && flags&oExcl == 0) {
		return -int64(syscall.EISDIR) // BUG-0187: before permission, as Linux's may_open (touch /)
	}
	if e := p.mayOpen(&c, name, info, exists, flags); e != 0 {
		return e
	}
	if e := p.mayOpenFlags(name, exists, flags); e != 0 { // W37-S04: append-only, immutable
		return e
	}
	if e := p.mayOpenMount(name, info, exists, flags); e != 0 { // W39-S01: nodev, a read-only mount
		return e
	}
	// slash: "name/" is only a directory (W29-S03)
	var f fs.File
	switch {
	case !exists && flags&oCreat == 0:
		return errno(statErr)
	case !exists && slash:
		return -int64(syscall.EISDIR) // O_CREAT of "name/", as Linux (shutil.copyfile to "dir/")
	case exists && slash && !info.IsDir():
		return -int64(syscall.ENOTDIR)
	case exists && flags&oCreat != 0 && flags&oExcl != 0:
		return -int64(syscall.EEXIST)
	case exists && info.IsDir() && flags&oAccMode != oRDONLY:
		return -int64(syscall.EISDIR)
	case exists && !info.IsDir() && flags&oDirectory != 0:
		return -int64(syscall.ENOTDIR)
	case exists && info.Mode().Type() == fs.ModeNamedPipe: // a named pipe (fifo.go)
		if f, err = p.sys.fifos.open(name, flags, cancel); err != nil {
			return errno(err)
		}
	case exists && info.Mode().Type() == fs.ModeSocket:
		return -int64(syscall.ENXIO) // a socket node is reached with connect, not open
	case exists && info.Mode()&fs.ModeDevice != 0 && p.kindOf(name) != "devfs":
		return -int64(syscall.ENXIO) // W41-S03: a device node with no driver behind it, as Linux
	case exists && name == tunPath && p.kindOf(name) == "devfs":
		f = p.openTun(net) // W41-S09 (tun.go): a device in the opener's network namespace
	case flags&oAccMode == oRDONLY && exists && info.Mode().IsRegular() && p.sys.written.has(name):
		f = &wfile{c: p.sys.written.share(name), w: &p.sys.written} // a writer has it: its contents (BUG-0047)
	case flags&oAccMode == oRDONLY && exists, exists && info.Mode()&fs.ModeDevice != 0:
		if f, err = fsys.Open(name); err != nil { // a device opened for writing writes to it
			return errno(err)
		}
	default:
		if f, err = p.writable(name, exists, flags, p.newAttrs(&c, name, unixToMode(mode), false)); err != nil {
			return errno(err)
		}
	}
	d := newFile(f, nil)
	d.setPath(name)
	d.flags = flags &^ (oCreat | oExcl | oTrunc | oCloexec)
	d.notes, d.noteDir = p.sys, exists && info.IsDir()
	d.llNo = c.llDenied(name, info) // W38-S03: TRUNCATE, IOCTL_DEV, decided at open
	n, err := p.fds.add(d, 0, flags&oCloexec != 0)
	if err != nil {
		d.unref()
		return errno(err)
	}
	switch {
	case !exists:
		p.sys.noteCreated(name, false)
	case flags&oTrunc != 0 && flags&oAccMode != oRDONLY:
		p.sys.note(name, inModify, false)
	}
	p.sys.note(name, inOpen, d.noteDir)
	return int64(n)
}

// mayOpen checks open's permissions on name (exists: info is its): what
// the flags ask of an existing file (O_EXCL creation of one fails later,
// with EEXIST), or write and search on the directory of a new one. A
// user's write drops a set-user-id bit (and set-group-id with group
// execute), as Linux's first write does.
func (p *Process) mayOpen(c *Cred, name string, info fs.FileInfo, exists bool, flags int) int64 {
	switch {
	case exists && flags&oCreat != 0 && flags&oExcl != 0:
		return 0
	case exists && !c.allows(info, accessWant(flags)):
		return -int64(syscall.EACCES)
	case exists && !p.llAllow(c, name, llOpen(info, flags)): // W38-S03
		return -int64(syscall.EACCES)
	case !exists && flags&oCreat != 0:
		return errno(p.mayMake(c, name, 0))
	case exists && accessWant(flags)&mayWrite != 0 && !c.capable(capFsetid) && info.Mode().IsRegular():
		m := info.Mode()
		drop := m & fs.ModeSetuid
		if m&fs.ModeSetgid != 0 && m&0o010 != 0 {
			drop |= fs.ModeSetgid
		}
		if o, ok := p.owners(); ok && drop != 0 {
			o.Chmod(name, m&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky)&^drop)
		}
	}
	return 0
}

// writable opens (or creates, as n says) a regular file for writing.
func (p *Process) writable(name string, exists bool, flags int, n vfs.NewFile) (fs.File, error) {
	wfs, isW := p.files().(WritableFS)
	if !isW {
		return nil, syscall.EROFS
	}
	// only O_TRUNC truncates: "not there" was seen before the lock, and
	// another opener may have made the file and written to it since
	// (BUG-0172: ten threads appending to one new file lost bytes)
	trunc, create := flags&oTrunc != 0, !exists
	c, err := p.sys.written.open(wfs, name, trunc, func() ([]byte, fsattr.BlockFile, error) {
		if create {
			if _, err := fs.Stat(wfs, name); err == nil {
				create = false // made by another opener, and closed again
			}
		}
		empty := create || trunc
		if empty {
			if err := wfs.WriteFileAs(name, nil, n); err != nil { // create (as n says) or truncate
				return nil, nil, err
			}
		}
		if bo, isB := wfs.(fsattr.BlockOpener); isB { // W33-S03: in place, nothing read now
			if bf, err := bo.OpenBlocks(name); err == nil {
				return nil, bf, nil
			}
		}
		if empty {
			return nil, nil, nil
		}
		data, err := fs.ReadFile(wfs, name)
		return data, nil, err
	})
	if err != nil {
		return nil, err
	}
	p.noteWriter(c, name) // BUG-0188: for descriptions opened before (readshared.go)
	return &wfile{c: c, w: &p.sys.written, append: flags&oAppend != 0}, nil
}

// access/faccessat(path, mode): F_OK (0) asks only whether it exists;
// R_OK, W_OK and X_OK are checked with the real ids (W19-S04), as a
// set-user-id program asks what its caller may do.
func sysAccessFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.accessAt(uint64(atFDCWD&0xFFFFFFFF), a[0], uint32(a[1]), false, true))
}

func sysFaccessatFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.accessAt(a[0], a[1], uint32(a[2]), false, true))
}

// faccessat2(dirfd, path, mode, flags): AT_EACCESS checks with the
// effective ids instead; AT_SYMLINK_NOFOLLOW asks about a final link itself
// (BUG-0100: glib's g_file_query_exists, which Burrow refused), whose own
// permissions are rwx for everyone.
func sysFaccessat2Fn(p *Process, a [6]uint64) (int64, bool) {
	if a[3]&^(atEaccess|atSymlinkNofollw) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.accessAt(a[0], a[1], uint32(a[2]), a[3]&atEaccess != 0, a[3]&atSymlinkNofollw == 0))
}

const atEaccess = 0x200

func (p *Process) accessAt(dirfd, nameVA uint64, mode uint32, effective, follow bool) int64 {
	s, err := p.mem.CString(nameVA, 4096)
	if err != nil {
		return errno(err)
	}
	start, raw, err := p.rawStart(dirfd, s)
	if err != nil {
		return errno(err)
	}
	c := p.Cred()
	if !effective {
		c.UID[idFS], c.GID[idFS] = c.UID[idReal], c.GID[idReal]
		c.accessCaps() // W38-S01: as Linux's access(2), root's capabilities only for a real root
	}
	name, err := p.lookupFrom(&c, start, raw, follow, p.caller()) // the walk is searched with the same ids
	if err != nil {
		return errno(err)
	}
	if !follow {
		info, err := p.statPath(name, false)
		if err != nil || mode&7 == 0 || isLink(info) {
			return errno(err)
		}
	}
	if mode&7 == 0 {
		_, err = fs.Stat(p.files(), name)
		return errno(err)
	}
	return errno(p.permit(&c, name, mode&7))
}

func sysGetcwdFn(p *Process, a [6]uint64) (int64, bool) {
	p.mu.Lock()
	cwd := p.cwd
	p.mu.Unlock()
	if info, err := fs.Stat(p.files(), cleanPath(cwd)); err != nil || !info.IsDir() {
		return ok(-int64(syscall.ENOENT)) // BUG-0184: a removed cwd, as Linux's getcwd says
	}
	if seen, in := seenFrom(p.root(), cwd); in { // W39-S01: as the process's root sees it
		cwd = seen
	} else {
		cwd = "(unreachable)" + cwd // outside the root, as Linux writes it
	}
	b := append([]byte(cwd), 0)
	if uint64(len(b)) > a[1] {
		return ok(-int64(syscall.ERANGE))
	}
	if err := p.mem.CopyOut(a[0], b); err != nil {
		return ok(errno(err))
	}
	return ok(int64(len(b)))
}

func sysChdirFn(p *Process, a [6]uint64) (int64, bool) {
	name, err := p.at(uint64(atFDCWD&0xFFFFFFFF), a[0])
	if err != nil {
		return ok(errno(err))
	}
	return ok(p.chdir(name))
}

func sysFchdirFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil || f.getPath() == "" {
		return ok(-int64(syscall.EBADF))
	}
	return ok(p.chdir(f.getPath()))
}

func (p *Process) chdir(name string) int64 {
	info, err := fs.Stat(p.files(), name)
	if err != nil {
		return errno(err)
	}
	if !info.IsDir() {
		return -int64(syscall.ENOTDIR)
	}
	c := p.Cred()
	if err := p.permit(&c, name, mayExec); err != nil {
		return errno(err)
	}
	p.mu.Lock()
	p.cwd = path.Clean("/" + name)
	p.mu.Unlock()
	return 0
}

func sysMkdirFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.mkdirAt(uint64(atFDCWD&0xFFFFFFFF), a[0], uint32(a[1])))
}

func sysMkdiratFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.mkdirAt(a[0], a[1], uint32(a[2])))
}

func (p *Process) mkdirAt(dirfd, nameVA uint64, mode uint32) int64 {
	wfs, isW := p.files().(WritableFS)
	name, err := p.atNoFollow(dirfd, nameVA)
	switch {
	case err != nil:
		return errno(err)
	case !isW:
		return -int64(syscall.EROFS)
	}
	if _, err := p.statPath(name, false); err == nil {
		return -int64(syscall.EEXIST) // before permission, as Linux: mkdir -p / (BUG-0031)
	}
	c := p.Cred()
	if err := p.mayMake(&c, name, fs.ModeDir); err != nil {
		return errno(err)
	}
	return p.sys.onOK(errno(wfs.MkdirAs(name, p.newAttrs(&c, name, unixToMode(mode&0o1777), true))), func() { p.sys.noteCreated(name, true) })
}

func sysUnlinkFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.unlinkAt(uint64(atFDCWD&0xFFFFFFFF), a[0], 0))
}

func sysRmdirFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.unlinkAt(uint64(atFDCWD&0xFFFFFFFF), a[0], atRemoveDir))
}

func sysUnlinkatFn(p *Process, a [6]uint64) (int64, bool) {
	if uint32(a[2])&^atRemoveDir != 0 { // BUG-0298
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.unlinkAt(a[0], a[1], a[2]))
}

func (p *Process) unlinkAt(dirfd, nameVA, flags uint64) int64 {
	if flags&atRemoveDir != 0 {
		if e := p.rmdirDot(nameVA); e != 0 { // W45-S04 (rmdirdot.go)
			return e
		}
	}
	wfs, isW := p.files().(WritableFS)
	name, err := p.atNoFollow(dirfd, nameVA)
	if err != nil {
		return errno(err)
	}
	if isShmPath(name) { // shm_unlink (W18-S03)
		return p.unlinkShm(name)
	}
	info, err := p.statPath(name, false) // a link goes, not what it points at
	switch {
	case err != nil:
		return errno(err)
	case !isW:
		return -int64(syscall.EROFS)
	case info.IsDir() && flags&atRemoveDir == 0:
		return -int64(syscall.EISDIR)
	case !info.IsDir() && flags&atRemoveDir != 0:
		return -int64(syscall.ENOTDIR)
	}
	c := p.Cred()
	if err := p.mayRemove(&c, name, info); err != nil {
		return errno(err)
	}
	if err := p.sys.written.change(name, "", func() error { return wfs.Remove(name) }); errors.Is(err, fs.ErrExist) {
		return -int64(syscall.ENOTEMPTY) // a directory with entries
	} else if err != nil {
		return errno(err)
	}
	p.sys.noteRemoved(name, info.IsDir())
	return 0
}

// endsInSlash says whether the path at nameVA ends in "/" (a name a
// lookup cleans away, but open must refuse for anything but a directory).
func (p *Process) endsInSlash(nameVA uint64) bool {
	name, err := p.mem.CString(nameVA, 4096)
	return err == nil && len(name) > 1 && name[len(name)-1] == '/'
}

func init() {
	ttable[sysOpen] = sysOpenFn // W29-S03: a named pipe's open waits, and a signal ends it
	ttable[sysOpenat] = sysOpenatFn
}
