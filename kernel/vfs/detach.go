package vfs

// detach.go - umount2(MNT_DETACH) that keeps what it takes (BUG-0229).
// Burrow keeps an open directory's place as a path where Linux keeps a
// reference to the mount, so a mount that left the table took every
// descriptor open in it along: bubblewrap's /proc descriptor, opened before
// it pivots and detaches the old root, then found nothing. Detach moves the
// mounts it takes to a name that starts with a NUL byte, which no path from
// user space can spell (the kernel copies names up to their NUL), and
// kernel/proc moves the descriptors' paths after them. Such mounts are left
// out of Mounts (so /proc/mounts and mountinfo), of pivot_root's moves and
// of propagation, and go with the view (the mount namespace) that holds
// them. Never lets a detached mount be found by a path a process can name.
// Docs: BUGS_AND_MITIGATIONS.md (BUG-0229), WAVE-52-alpine-containers.md (S04).

import (
	"fmt"
	"sort"
	"strings"

	"burrow/kernel/fsattr"
)

// Detached says whether point (an io/fs path) lies in a detached tree.
func Detached(point string) bool { return strings.HasPrefix(point, fsattr.DetachedMark) }

// Detach is Unmount(point, true) that keeps the mounts it takes below the
// name it returns, where open descriptors' paths can follow them.
func (v *VFS) Detach(point string) (string, error) { return v.unmount(point, true) }

// hideLocked moves the mounts numbered in gone, whose top is top, below a
// detached name of their own, out of every peer group; it returns the name.
func (v *VFS) hideLocked(gone map[int]bool, top mount) string {
	hidden := fmt.Sprintf("%s%d", fsattr.DetachedMark, top.id)
	for i := range v.mounts {
		m := &v.mounts[i]
		if !gone[m.id] {
			continue
		}
		m.point = inside(hidden, rel(m.point, top.point))
		m.group, m.master = 0, 0
		if m.id == top.id {
			m.parent = 0
		}
	}
	sort.SliceStable(v.mounts, func(i, j int) bool { return depth(v.mounts[i].point) > depth(v.mounts[j].point) })
	return hidden
}

// Within is the kind of the mount name lies in and name's path inside that
// mount's file system ("" and "" when none holds it): /proc's handlers
// find their files by it wherever /proc is mounted (BUG-0229).
func (v *VFS) Within(name string) (kind, rel string) {
	m, r, ok := v.resolve(name)
	if !ok {
		return "", ""
	}
	return m.kind, r
}
