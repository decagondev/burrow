package vfs

// mounts.go - what mount(2) and umount2(2) change in the table (W39-S01):
// a file system mounted over a point (stacked: the newest hides the ones
// below until it is unmounted), a bind mount (the same file system again,
// starting at the source's directory or file; with its submounts when
// recursive), a mount's flags changed by a remount, and a mount taken
// away, alone or with everything below it (MNT_DETACH: open files keep
// working, as Linux's lazy unmount). The flags' numbers are Linux's MS_*
// ones. Never decides who may: kernel/proc checks CAP_SYS_ADMIN and that
// nothing holds a mount it unmounts. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"io/fs"
	"sort"
	"strings"
	"syscall"

	"burrow/kernel/fsattr"
)

// MountFlags are a mount's own flags, numbered as Linux's MS_* (and its
// MNT_* inside the kernel).
type MountFlags uint32

const (
	ReadOnly MountFlags = 1 << 0 // MS_RDONLY: no change through this mount (EROFS)
	NoSuid   MountFlags = 1 << 1 // MS_NOSUID: execve ignores set-id bits
	NoDev    MountFlags = 1 << 2 // MS_NODEV: devices cannot be opened
	NoExec   MountFlags = 1 << 3 // MS_NOEXEC: nothing is executed
)

// Names are the flags as /proc/<pid>/mountinfo writes them after rw or ro.
func (f MountFlags) Names() string {
	var b strings.Builder
	b.WriteString("rw")
	if f&ReadOnly != 0 {
		b.Reset()
		b.WriteString("ro")
	}
	for _, n := range []struct {
		f    MountFlags
		name string
	}{{NoSuid, "nosuid"}, {NoDev, "nodev"}, {NoExec, "noexec"}} {
		if f&n.f != 0 {
			b.WriteString("," + n.name)
		}
	}
	return b.String()
}

// MountOver mounts fsys at point (which must exist) above whatever is
// there; source is what /proc/mounts names as the device.
func (v *VFS) MountOver(point string, fsys fs.FS, kind, source string, flags MountFlags) error {
	if !fsattr.ValidPath(point) {
		return &fs.PathError{Op: "mount", Path: point, Err: fs.ErrInvalid}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.addLocked(mount{point: point, fsys: fsys, kind: kind, base: ".", source: source, flags: flags})
	return nil
}

// Bind mounts what src names (a directory or a file, link-free) again at
// point, with the source mount's flags; recursive takes the mounts below
// src along, each at its place below point.
func (v *VFS) Bind(src, point string, recursive bool) error {
	if !fsattr.ValidPath(src) || !fsattr.ValidPath(point) || point == "." {
		return &fs.PathError{Op: "mount", Path: point, Err: fs.ErrInvalid}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	m, inner, ok := v.resolveLocked(src)
	if !ok {
		return &fs.PathError{Op: "mount", Path: src, Err: fs.ErrNotExist}
	}
	var below []mount
	if recursive {
		for _, mm := range v.mounts {
			if mm.point != src && under(mm.point, src) {
				below = append(below, mm)
			}
		}
	}
	v.addLocked(mount{point: point, fsys: m.fsys, kind: m.kind, base: inner, source: m.source, flags: m.flags})
	for i := len(below) - 1; i >= 0; i-- { // the shallowest first, so each finds its parent
		mm := below[i]
		mm.point = point + strings.TrimPrefix(mm.point, src)
		if src == "." {
			mm.point = point + "/" + below[i].point
		}
		v.addLocked(mm)
	}
	return nil
}

// under says whether name is dir or below it (io/fs paths).
func under(name, dir string) bool {
	return dir == "." || name == dir || strings.HasPrefix(name, dir+"/")
}

// SetMountFlags gives the mount at point (the top one) flags: a remount.
func (v *VFS) SetMountFlags(point string, flags MountFlags) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i, m := range v.mounts {
		if m.point == point {
			v.mounts[i].flags = flags
			return nil
		}
	}
	return &fs.PathError{Op: "mount", Path: point, Err: syscall.EINVAL}
}

// FlagsOf are the flags of the mount that holds name.
func (v *VFS) FlagsOf(name string) MountFlags {
	m, _, _ := v.resolve(name)
	return m.flags
}

// IsMountPoint says whether something is mounted at name.
func (v *VFS) IsMountPoint(name string) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	for _, m := range v.mounts {
		if m.point == name {
			return true
		}
	}
	return false
}

// Unmount takes away the top mount at point: EINVAL when nothing is
// mounted there, EBUSY for the root and, unless detach, for a mount with
// mounts below it (detach takes those too).
func (v *VFS) Unmount(point string, detach bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	top := -1
	for i, m := range v.mounts {
		if m.point == point {
			top = i
			break
		}
	}
	switch {
	case top < 0:
		return &fs.PathError{Op: "umount", Path: point, Err: syscall.EINVAL}
	case point == ".":
		return &fs.PathError{Op: "umount", Path: point, Err: syscall.EBUSY}
	}
	var keep []mount
	for i, m := range v.mounts {
		below := m.point != point && under(m.point, point)
		switch {
		case i == top:
		case below && v.stackedAbove(i, top): // on top's tree; one on an older mount hidden at point stays
			if !detach {
				return &fs.PathError{Op: "umount", Path: point, Err: syscall.EBUSY}
			}
		default:
			keep = append(keep, m)
		}
	}
	v.mounts = keep
	return nil
}

// stackedAbove says whether mount i (below the point of mount top) was made
// after top, so that it lies on top's tree and not on an older one hidden there.
func (v *VFS) stackedAbove(i, top int) bool { return v.mounts[i].id > v.mounts[top].id }

// addLocked numbers m, finds its parent and puts it first among the mounts
// at its point, keeping the longest points first.
func (v *VFS) addLocked(m mount) {
	v.lastID++
	m.id = v.lastID
	if p, _, ok := v.resolveLocked(m.point); ok {
		m.parent = p.id
	}
	v.mounts = append([]mount{m}, v.mounts...)
	sort.SliceStable(v.mounts, func(i, j int) bool { return depth(v.mounts[i].point) > depth(v.mounts[j].point) })
}

// inside is rel below base, both io/fs paths.
func inside(base, rel string) string {
	switch {
	case base == "" || base == ".":
		return rel
	case rel == ".":
		return base
	}
	return base + "/" + rel
}
