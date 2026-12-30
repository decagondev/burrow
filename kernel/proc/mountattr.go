package proc

// mountattr.go - mount_setattr(2) (W52-S02; bubblewrap makes its binds
// read-only, nosuid and nodev with it, on an O_PATH descriptor): what a
// bind remount does (mountcalls.go), through a struct mount_attr
// {attr_set, attr_clr, propagation, userns_fd}. The mount is the one at the
// path from dfd (or dfd itself with AT_EMPTY_PATH and an empty path); with
// AT_RECURSIVE every mount below it changes too. MOUNT_ATTR_RDONLY, NOSUID,
// NODEV and NOEXEC are kept as mount(2)'s flags are; the access-time modes
// are accepted with Linux's rule (a mode set only with the whole of
// MOUNT_ATTR__ATIME cleared) and change nothing, as Burrow keeps no access
// times; MOUNT_ATTR_IDMAP and MOUNT_ATTR_NOSYMFOLLOW are EINVAL, as neither
// is on Burrow. The propagation is 0 or one type (W41-S04's). A struct
// smaller than 32 bytes is EINVAL, a larger one with non-zero extra bytes
// E2BIG. CAP_SYS_ADMIN in the mount namespace's owner, as mount(2) wants.
// Never changes a mount a failed call names.
// Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S02).

import (
	"encoding/binary"
	"strings"
	"syscall"

	"burrow/kernel/vfs"
)

// mount_setattr's flags and attributes (Linux's AT_* and MOUNT_ATTR_*).
const (
	atRecursive    = 0x8000
	mountAttrAtime = 0x70 // MOUNT_ATTR__ATIME: relatime 0, noatime 0x10, strictatime 0x20
	mountAttrNodir = 0x80 // MOUNT_ATTR_NODIRATIME
	mountAttrKnown = uint64(vfs.ReadOnly|vfs.NoSuid|vfs.NoDev|vfs.NoExec) | mountAttrAtime | mountAttrNodir
	mountAttrSize0 = 32
)

// mountAttr is struct mount_attr.
type mountAttr struct{ set, clr, propagation, usernsFD uint64 }

// readMountAttr copies in a mount_attr of size bytes, or -errno.
func (p *Process) readMountAttr(va, size uint64) (mountAttr, int64) {
	switch {
	case size < mountAttrSize0:
		return mountAttr{}, -int64(syscall.EINVAL)
	case size > 4096:
		return mountAttr{}, -int64(syscall.E2BIG)
	}
	b := make([]byte, size)
	if err := p.mem.CopyIn(va, b); err != nil {
		return mountAttr{}, -int64(syscall.EFAULT)
	}
	for _, c := range b[mountAttrSize0:] {
		if c != 0 {
			return mountAttr{}, -int64(syscall.E2BIG)
		}
	}
	le := binary.LittleEndian
	return mountAttr{le.Uint64(b), le.Uint64(b[8:]), le.Uint64(b[16:]), le.Uint64(b[24:])}, 0
}

// check is mount_attr's validation, as Linux's build_mount_kattr.
func (m mountAttr) check() int64 {
	switch {
	case (m.set|m.clr)&^mountAttrKnown != 0: // IDMAP, NOSYMFOLLOW and unknown bits
		return -int64(syscall.EINVAL)
	case m.set&mountAttrAtime != 0 && m.clr&mountAttrAtime != mountAttrAtime,
		m.set&mountAttrAtime == mountAttrAtime:
		return -int64(syscall.EINVAL)
	}
	if m.propagation != 0 {
		if _, one := propagationOf(m.propagation); !one || m.propagation&^msPropagation != 0 {
			return -int64(syscall.EINVAL)
		}
	}
	return 0
}

// mount_setattr(dfd, path, flags, attr, size).
func sysMountSetattrFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	m, isM := p.files().(mounter)
	c := p.Cred()
	switch {
	case a[2]&^uint64(atEmptyPath|atRecursive|atSymlinkNofollw|atNoAutomount) != 0:
		return ok(-int64(syscall.EINVAL))
	case !c.nsCapable(p.jail().mnt.owner, capSysAdmin) || c.mountsRefused():
		return ok(-int64(syscall.EPERM))
	case !isM:
		return ok(-int64(syscall.ENOSYS))
	}
	attr, e := p.readMountAttr(a[3], a[4])
	if e == 0 {
		e = attr.check()
	}
	if e != 0 {
		return ok(e)
	}
	name, _ := p.mem.CString(a[1], 4096)
	target, err := p.targetFollow(a[0], a[1], name == "" && a[2]&atEmptyPath != 0, a[2]&atSymlinkNofollw == 0)
	switch {
	case err != nil:
		return ok(errno(err))
	case target == "" || !m.IsMountPoint(target):
		return ok(-int64(syscall.EINVAL))
	}
	rec := a[2]&atRecursive != 0
	set, clr := vfs.MountFlags(attr.set&msFlagsMask), vfs.MountFlags(attr.clr&msFlagsMask)
	for _, point := range mountsAt(p.files(), target, rec) {
		if err := m.SetMountFlags(point, m.FlagsOf(point)&^clr|set); err != nil {
			return ok(errno(err))
		}
	}
	if attr.propagation != 0 {
		kind, _ := propagationOf(attr.propagation)
		return ok(errno(m.SetPropagation(target, kind, rec)))
	}
	return ok(0)
}

// mountsAt are the mount points at target and, with rec, below it.
func mountsAt(files any, target string, rec bool) []string {
	l, isL := files.(interface{ Mounts() []vfs.MountInfo })
	if !rec || !isL {
		return []string{target}
	}
	out := []string{target}
	for _, mi := range l.Mounts() {
		point := cleanPath(strings.TrimPrefix(mi.Point, "/"))
		if point != target && (target == "." || strings.HasPrefix(point, target+"/")) {
			out = append(out, point)
		}
	}
	return out
}

func init() {
	ttable[442] = sysMountSetattrFn
}
