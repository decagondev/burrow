package proc

// mountcalls.go - mount(2) and umount2(2) (W39-S01), both CAP_SYS_ADMIN's:
// a new file system of a kind the kernel registered (AddFSType: tmpfs,
// proc, sysfs, the data disks' ext2 and vfat) over an existing directory,
// a bind mount of a directory or a file (MS_REC with its submounts), a
// remount that changes a mount's flags (MS_RDONLY, MS_NOSUID, MS_NODEV,
// MS_NOEXEC; with or without MS_BIND), and the propagation types (since
// W41-S04 vfs/propagate.go's: MS_SHARED, MS_SLAVE, MS_PRIVATE and
// MS_UNBINDABLE, one at a time, with MS_REC for the mounts below; MS_MOVE
// is EINVAL). umount2 takes the top mount at a point away: EBUSY
// while a process's root, working directory, program or descriptor lies
// on it, unless MNT_DETACH, which leaves open files working; MNT_FORCE
// unmounts as plainly, as Linux does for a file system without a forced
// path. The flags are checked where they matter: open (nodev, and EROFS
// for writing through a read-only mount), execve (noexec, nosuid; exec.go).
// Never mounts for a caller without CAP_SYS_ADMIN.
// Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"io/fs"
	"strings"
	"syscall"

	"burrow/kernel/vfs"
)

// mount(2)'s flags (Linux's MS_*).
const (
	msFlagsMask    = uint64(vfs.ReadOnly | vfs.NoSuid | vfs.NoDev | vfs.NoExec)
	msRemount      = 1 << 5
	msBind         = 1 << 12
	msMove         = 1 << 13
	msRec          = 1 << 14
	msUnbindable   = 1 << 17
	msPrivate      = 1 << 18
	msSlave        = 1 << 19
	msShared       = 1 << 20
	msPropagation  = msUnbindable | msPrivate | msSlave | msShared
	mntForce       = 1 // umount2's flags
	mntDetach      = 2
	mntExpire      = 4
	umountNofollow = 8
)

// FSMaker makes a file system for mount(2) from the source it was given (a
// device such as /dev/vdb, or any name) and its options string, for the
// process by (W39-S03: a proc mount shows by's pid namespace).
type FSMaker func(source, data string, by *Process) (fs.FS, error)

// AddFSType lets mount(2) make file systems of kind.
func (s *System) AddFSType(kind string, mk FSMaker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fsTypes == nil {
		s.fsTypes = map[string]FSMaker{}
	}
	s.fsTypes[kind] = mk
}

// mounter is what mount(2) needs of the tree (the VFS).
type mounter interface {
	MountOver(point string, fsys fs.FS, kind, source string, flags vfs.MountFlags) error
	Bind(src, point string, recursive bool) error
	SetMountFlags(point string, flags vfs.MountFlags) error
	IsMountPoint(name string) bool
	Unmount(point string, detach bool) error
	FlagsOf(name string) vfs.MountFlags
	SetPropagation(point string, p vfs.Propagation, recursive bool) error
}

// optString is the string at va, or "" for a null pointer.
func (p *Process) optString(va uint64) (string, error) {
	if va == 0 {
		return "", nil
	}
	return p.mem.CString(va, 4096)
}

func sysMountFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	c := p.Cred()
	m, isM := p.files().(mounter)
	switch {
	case !c.nsCapable(p.jail().mnt.owner, capSysAdmin) || c.mountsRefused(): // W41-S08: in the mount namespace's owner
		return ok(-int64(syscall.EPERM))
	case !isM:
		return ok(-int64(syscall.ENOSYS))
	}
	target, err := p.atBy(uint64(atFDCWD&0xFFFFFFFF), a[1], true, t.caller())
	if err != nil {
		return ok(errno(err))
	}
	tinfo, err := p.statPath(target, true)
	if err != nil {
		return ok(errno(err))
	}
	flags := a[3]
	switch { // Linux's order (W41-S07: podman binds with MS_BIND|MS_SHARED|MS_REC)
	case flags&msRemount != 0:
		if !m.IsMountPoint(target) {
			return ok(-int64(syscall.EINVAL))
		}
		return ok(errno(m.SetMountFlags(target, vfs.MountFlags(flags&msFlagsMask))))
	case flags&msBind != 0:
		return ok(t.bindMount(m, a[0], target, tinfo, flags&msRec != 0))
	case flags&msPropagation != 0:
		kind, one := propagationOf(flags)
		if !one || !m.IsMountPoint(target) {
			return ok(-int64(syscall.EINVAL))
		}
		return ok(errno(m.SetPropagation(target, kind, flags&msRec != 0)))
	case flags&msMove != 0:
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.newMount(m, a, target, tinfo, vfs.MountFlags(flags&msFlagsMask), t.netNS()))
}

// userMountable are the kinds a user namespace's root may mount (W41-S08,
// Linux's FS_USERNS_MOUNT): none reads a block device.
var userMountable = map[string]bool{"tmpfs": true, "proc": true, "sysfs": true, "devpts": true,
	"mqueue": true, "overlay": true, "cgroup2": true}

// shownOwner is the owner of the namespace a mount of kind shows: proc
// its pid namespace, sysfs its network one, cgroup2 its cgroup one; the
// mount namespace's for the rest (W41-S08). net is the mounting thread's
// network namespace (W41-S09: burrow-oci's init joins its container's on
// one thread, and mounts the container's sysfs there).
func (p *Process) shownOwner(kind string, net *netNS) *userNS {
	j := p.jail()
	switch kind {
	case "proc":
		return p.pidSpace().owner
	case "sysfs":
		return net.owner
	case "cgroup2":
		if j.cg == nil {
			return nil
		}
		return j.cg.owner
	}
	return j.mnt.owner
}

// propagationOf is the one propagation type flags ask for (W41-S04).
func propagationOf(flags uint64) (vfs.Propagation, bool) {
	var kind vfs.Propagation
	n := 0
	for _, f := range []struct {
		flag uint64
		kind vfs.Propagation
	}{{msShared, vfs.Shared}, {msSlave, vfs.Slave}, {msPrivate, vfs.Private}, {msUnbindable, vfs.Unbindable}} {
		if flags&f.flag != 0 {
			kind, n = f.kind, n+1
		}
	}
	return kind, n == 1
}

// bindMount mounts what srcVA names again at target (a file onto a file, a
// directory onto a directory).
func (t *Thread) bindMount(m mounter, srcVA uint64, target string, tinfo fs.FileInfo, rec bool) int64 {
	p := t.p
	// W41-S07 (nsbind.go): a namespace's link is bound itself, never followed
	if ns, err := p.atBy(uint64(atFDCWD&0xFFFFFFFF), srcVA, false, t.caller()); err == nil {
		if done, e := p.bindNS(m, ns, target, tinfo); done {
			return e
		}
	}
	src, err := p.atBy(uint64(atFDCWD&0xFFFFFFFF), srcVA, true, t.caller())
	if err != nil {
		return errno(err)
	}
	sinfo, err := p.statPath(src, true)
	switch {
	case err != nil:
		return errno(err)
	case sinfo.IsDir() != tinfo.IsDir():
		return -int64(syscall.ENOTDIR)
	}
	return errno(m.Bind(src, target, rec))
}

// newMount makes a file system of the kind a[2] names over target.
func (p *Process) newMount(m mounter, a [6]uint64, target string, tinfo fs.FileInfo, flags vfs.MountFlags, net *netNS) int64 {
	kind, err := p.optString(a[2])
	if err != nil {
		return errno(err)
	}
	source, err := p.optString(a[0])
	if err != nil {
		return errno(err)
	}
	data, err := p.optString(a[4])
	if err != nil {
		return errno(err)
	}
	p.sys.mu.Lock()
	mk := p.sys.fsTypes[kind]
	p.sys.mu.Unlock()
	c := p.Cred()
	switch {
	case mk == nil:
		return -int64(syscall.ENODEV)
	case !c.capable(capSysAdmin) && !userMountable[kind]:
		return -int64(syscall.EPERM) // W41-S08: a user namespace's root never mounts a disk's file system
	case !c.capable(capSysAdmin) && !c.nsCapable(p.shownOwner(kind, net), capSysAdmin):
		return -int64(syscall.EPERM) // proc, sysfs and cgroup2 show namespaces the mounter's must own
	case !tinfo.IsDir():
		return -int64(syscall.ENOTDIR)
	}
	fsys, err := mk(source, data, p)
	if err != nil {
		return errno(err)
	}
	if source == "" {
		source = kind
	}
	return errno(m.MountOver(target, fsys, kind, source, flags))
}

func sysUmount2Fn(p *Process, a [6]uint64) (int64, bool) {
	c := p.Cred()
	m, isM := p.files().(mounter)
	flags := a[1]
	switch {
	case !c.nsCapable(p.jail().mnt.owner, capSysAdmin) || c.mountsRefused(): // W41-S08
		return ok(-int64(syscall.EPERM))
	case !isM:
		return ok(-int64(syscall.ENOSYS))
	case flags&^uint64(mntForce|mntDetach|mntExpire|umountNofollow) != 0,
		flags&mntExpire != 0: // expiry marks are not kept
		return ok(-int64(syscall.EINVAL))
	}
	target, err := p.atFollow(uint64(atFDCWD&0xFFFFFFFF), a[0], flags&umountNofollow == 0)
	if err != nil {
		return ok(errno(err))
	}
	switch {
	case !m.IsMountPoint(target):
		return ok(-int64(syscall.EINVAL))
	case flags&mntDetach == 0 && p.sys.mountBusy(target, p.jail().mnt):
		return ok(-int64(syscall.EBUSY))
	}
	bound := p.nsBindAt(target)
	if d, isD := m.(detacher); isD && flags&mntDetach != 0 {
		hidden, err := d.Detach(target)
		if err != nil {
			return ok(errno(err))
		}
		p.sys.mapPaths(p.files(), func(name string) (string, bool) { return movedName(name, target, hidden) }, true) // BUG-0229, BUG-0252
	} else if err := m.Unmount(target, flags&mntDetach != 0); err != nil {
		return ok(errno(err))
	}
	if bound != nil {
		bound.release()
	}
	return ok(0)
}

// mountBusy says whether a process of the mount namespace ns (W39-S02: the
// others see other tables) has its root, working directory, program or an
// open file at or below point (an io/fs path).
func (s *System) mountBusy(point string, ns *mntNS) bool {
	s.mu.Lock()
	procs := make([]*Process, 0, len(s.byPID))
	for _, p := range s.byPID {
		procs = append(procs, p)
	}
	s.mu.Unlock()
	on := func(name string) bool {
		name = vfs.Clean(name)
		return point == "." || name == point || strings.HasPrefix(name, point+"/")
	}
	for _, p := range procs {
		if p.jail().mnt != ns {
			continue
		}
		p.mu.Lock()
		cwd, exe := p.cwd, p.Path
		p.mu.Unlock()
		if (cwd != "" && on(cwd)) || (exe != "" && on(exe)) || (p.root() != "/" && on(p.root())) {
			return true
		}
		if p.fds != nil && p.fds.holds(on) {
			return true
		}
	}
	return false
}

// holds says whether a descriptor's file has a path on says yes to.
func (t *fdTable) holds(on func(string) bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, e := range t.fds {
		if e.file != nil && e.file.getPath() != "" && on(e.file.getPath()) {
			return true
		}
	}
	return false
}

// mountFlags are the flags of the mount holding name (none without a VFS).
func (p *Process) mountFlags(name string) vfs.MountFlags {
	if m, isM := p.files().(mounter); isM {
		return m.FlagsOf(name)
	}
	return 0
}

// mayOpenMount refuses what name's mount forbids: a device on a nodev
// mount, and writing a file or directory through a read-only one.
func (p *Process) mayOpenMount(name string, info fs.FileInfo, exists bool, flags int) int64 {
	mf := p.mountFlags(name)
	special := exists && info.Mode()&(fs.ModeDevice|fs.ModeCharDevice|fs.ModeNamedPipe|fs.ModeSocket) != 0
	switch {
	case mf&vfs.NoDev != 0 && exists && info.Mode()&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return -int64(syscall.EACCES)
	case mf&vfs.ReadOnly != 0 && !special && (flags&oAccMode != oRDONLY || flags&oTrunc != 0 || !exists && flags&oCreat != 0):
		return -int64(syscall.EROFS)
	}
	return 0
}

func init() {
	ttable[165] = sysMountFn // W41-S07: a thread's /proc/thread-self
	table[166] = sysUmount2Fn
}
