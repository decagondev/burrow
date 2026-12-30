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
	t := v.family()
	t.change.Lock()
	defer t.change.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.attachLocked(t, []mount{{point: point, fsys: fsys, kind: kind, base: ".", source: source, flags: flags}})
	return nil
}

// attachLocked adds tree (the root first, each mount after its parent,
// points in v): below a shared mount every mount of it is shared and the
// tree is copied to that mount's peers and slaves (W41-S04).
func (v *VFS) attachLocked(t *views, tree []mount) {
	for k := range tree {
		tree[k] = v.addLocked(tree[k])
	}
	i := v.byIDLocked(tree[0].parent)
	if i < 0 || v.mounts[i].group == 0 {
		return
	}
	pm := v.mounts[i]
	v.spreadAddLocked(t, pm, v.shareLocked(t, tree))
}

// Bind mounts what src names (a directory or a file, link-free) again at
// point, with the source mount's flags and propagation (a shared source's
// bind is its peer, a slave's a slave of the same master); recursive takes
// the mounts below src along, each at its place below point, but none that
// is unbindable. An unbindable source is EINVAL (W41-S04).
func (v *VFS) Bind(src, point string, recursive bool) error {
	if !fsattr.ValidPath(src) || !fsattr.ValidPath(point) || point == "." {
		return &fs.PathError{Op: "mount", Path: point, Err: fs.ErrInvalid}
	}
	t := v.family()
	t.change.Lock()
	defer t.change.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	m, inner, ok := v.resolveLocked(src)
	switch {
	case !ok:
		return &fs.PathError{Op: "mount", Path: src, Err: fs.ErrNotExist}
	case m.unbindable:
		return &fs.PathError{Op: "mount", Path: src, Err: syscall.EINVAL}
	case !recursive && v.locksBelowLocked(m, src): // BUG-0326: the bind would show what they hide
		return &fs.PathError{Op: "mount", Path: src, Err: syscall.EINVAL}
	}
	tree := []mount{{point: point, fsys: m.fsys, kind: m.kind, base: inner, source: m.source, flags: m.flags,
		group: m.group, master: m.master, dev: m.dev, kept: m.kept}}
	if recursive {
		tree = append(tree, v.belowLocked(src, point)...)
	}
	v.attachLocked(t, tree)
	return nil
}

// locksBelowLocked says whether a locked mount lies on m at or below src.
func (v *VFS) locksBelowLocked(m mount, src string) bool {
	for _, c := range v.mounts {
		if c.locked && c.parent == m.id && c.point != src && under(c.point, src) {
			return true
		}
	}
	return false
}

// belowLocked are the mounts below src, the shallowest first, moved to
// their places below point; an unbindable one and what is below it stay.
func (v *VFS) belowLocked(src, point string) []mount {
	skip := map[int]bool{}
	for _, mm := range v.mounts {
		if mm.unbindable && mm.point != src && under(mm.point, src) {
			for id := range v.descendants(mm.id) {
				skip[id] = true
			}
		}
	}
	var out []mount
	for i := len(v.mounts) - 1; i >= 0; i-- {
		mm := v.mounts[i]
		if mm.point == src || !under(mm.point, src) || skip[mm.id] {
			continue
		}
		old := mm.point
		mm.point = point + strings.TrimPrefix(old, src)
		if src == "." {
			mm.point = point + "/" + old
		}
		out = append(out, mm)
	}
	return out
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
			if m.kept&^flags != 0 { // BUG-0326: not this user namespace's to clear
				return &fs.PathError{Op: "mount", Path: point, Err: syscall.EPERM}
			}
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
// mounted there, EBUSY for the namespace's root (a mount with no parent:
// after pivot_root the old root on top of "." has one) and, unless detach,
// for a mount with mounts on it (detach takes those too: every mount whose
// parents lead to it). W47-S02: what a taken file system holds back
// (ext2's write-back cache) is written out once the locks are dropped.
func (v *VFS) Unmount(point string, detach bool) error {
	_, err := v.unmount(point, detach)
	return err
}

// unmount is Unmount; with detach the mounts taken stay below the name it
// returns (Detach, BUG-0229).
func (v *VFS) unmount(point string, detach bool) (hidden string, err error) {
	var leaving []Syncer
	defer func() {
		for _, s := range leaving {
			settle(s)
		}
	}()
	t := v.family()
	t.change.Lock()
	defer t.change.Unlock()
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
		return "", &fs.PathError{Op: "umount", Path: point, Err: syscall.EINVAL}
	case v.mounts[top].locked: // BUG-0326: it would show what it hides
		return "", &fs.PathError{Op: "umount", Path: point, Err: syscall.EINVAL}
	case v.mounts[top].parent == 0:
		return "", &fs.PathError{Op: "umount", Path: point, Err: syscall.EBUSY}
	}
	gone := v.descendants(v.mounts[top].id)
	if len(gone) > 1 && !detach {
		return "", &fs.PathError{Op: "umount", Path: point, Err: syscall.EBUSY}
	}
	was := v.mounts[top]
	for _, m := range v.mounts {
		if s, ok := m.fsys.(Syncer); ok && gone[m.id] {
			leaving = append(leaving, s)
		}
	}
	if pm, ok := v.mountByID(was.parent); ok { // W41-S04: its copies below the parent's peers and slaves go too
		defer v.spreadRemoveLocked(t, pm, was, detach)
	}
	if detach {
		return v.hideLocked(gone, was), nil
	}
	v.dropLocked(gone)
	return "", nil
}

// mountByID is the mount numbered id.
func (v *VFS) mountByID(id int) (mount, bool) {
	if i := v.byIDLocked(id); i >= 0 {
		return v.mounts[i], true
	}
	return mount{}, false
}

// descendants are the mount id and every mount whose parents lead to it.
func (v *VFS) descendants(id int) map[int]bool {
	out := map[int]bool{id: true}
	for grew := true; grew; {
		grew = false
		for _, m := range v.mounts {
			if !out[m.id] && out[m.parent] {
				out[m.id], grew = true, true
			}
		}
	}
	return out
}

// addLocked numbers m, finds its parent and puts it first among the mounts
// at its point, keeping the longest points first.
func (v *VFS) addLocked(m mount) mount {
	m.id = v.tree().nextID()
	if p, _, ok := v.resolveLocked(m.point); ok {
		m.parent = p.id
	}
	v.insertLocked(m)
	return m
}

// insertLocked puts m, numbered and parented, first at its point.
func (v *VFS) insertLocked(m mount) {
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
