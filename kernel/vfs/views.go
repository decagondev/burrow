package vfs

// views.go - mount namespaces (W39-S02): NewView copies a mount table
// whole, sharing its file systems but not the table, so a mount or an
// unmount in one view is unseen in the other. Views made from one another
// share a registry: mount numbers are unique across them, and Sync reaches
// every file system any live view mounts (a view is held weakly, so one
// whose processes are gone is not kept). PivotRoot is pivot_root(2) on a
// view. Never decides who may: kernel/proc checks CAP_SYS_ADMIN.
// Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"io/fs"
	"sort"
	"strings"
	"sync"
	"syscall"
	"weak"
)

// views is what a family of views shares.
type views struct {
	mu     sync.Mutex
	lastID int
	all    []weak.Pointer[VFS]
	// W41-S04: peer group numbers, and the lock every change that may
	// propagate holds (taken before any view's own lock)
	lastGroup int
	change    sync.Mutex
}

// tree is v's registry, made on first use.
func (v *VFS) tree() *views {
	if v.views == nil {
		v.views = &views{}
		v.views.all = append(v.views.all, weak.Make(v))
	}
	return v.views
}

func (t *views) nextID() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastID++
	return t.lastID
}

// live are the views still in use.
func (t *views) live() []*VFS {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []*VFS
	kept := t.all[:0]
	for _, w := range t.all {
		if v := w.Value(); v != nil {
			out = append(out, v)
			kept = append(kept, w)
		}
	}
	t.all = kept
	return out
}

// NewView is a copy of v's mount table: a new mount namespace. A shared
// mount's copy is its peer, a slave's a slave of the same master (W41-S04).
func (v *VFS) NewView() *VFS { return v.newView(false) }

// NewViewLocked is NewView for a mount namespace of another user
// namespace, whose root did not make these mounts (BUG-0326, Linux's
// CL_SHARED_TO_SLAVE and lock_mnt_tree): its mounts do not spread back,
// their flags may only grow, and none but the root may be unmounted alone.
func (v *VFS) NewViewLocked() *VFS { return v.newView(true) }

func (v *VFS) newView(lock bool) *VFS {
	t := v.family()
	t.change.Lock()
	defer t.change.Unlock()
	v.mu.Lock()
	n := &VFS{now: v.now, views: t, mounts: append([]mount(nil), v.mounts...), unit: v.unit}
	v.mu.Unlock()
	if lock {
		n.unit = t.nextGroup() // any number of its own
		for i := range n.mounts {
			m := &n.mounts[i]
			if m.group != 0 {
				m.group, m.master = 0, m.group
			}
			m.kept |= m.flags
			m.locked = m.locked || m.point != "." || m.parent != 0
		}
	}
	t.mu.Lock()
	t.all = append(t.all, weak.Make(n))
	t.mu.Unlock()
	return n
}

// syncers are the Syncers v's whole family mounts, each once.
func (v *VFS) syncers() []Syncer {
	v.mu.Lock()
	t := v.tree()
	v.mu.Unlock()
	seen := map[Syncer]bool{}
	var out []Syncer
	for _, w := range t.live() {
		w.mu.RLock()
		for _, m := range w.mounts {
			if s, ok := m.fsys.(Syncer); ok && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		w.mu.RUnlock()
	}
	return out
}

// PivotRoot makes the mount at newRoot the view's root and puts the old
// root at putOld (a directory at or below newRoot, both link-free io/fs
// paths from the old root): mounts below newRoot move up with it, every
// other mount moves below putOld. With putOld equal to newRoot (crun's
// pivot_root(".", ".")) the old root lies on top of the new one at "/"
// until it is unmounted. As Linux, EINVAL when newRoot's parent or the
// mount putOld lies in is shared (W41-S04).
func (v *VFS) PivotRoot(newRoot, putOld string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	nr := -1
	for i, m := range v.mounts {
		if m.point == newRoot {
			nr = i
			break
		}
	}
	switch {
	case nr < 0 || newRoot == ".":
		return &fs.PathError{Op: "pivot_root", Path: newRoot, Err: syscall.EINVAL}
	case v.mounts[nr].locked: // BUG-0326
		return &fs.PathError{Op: "pivot_root", Path: newRoot, Err: syscall.EINVAL}
	case !under(putOld, newRoot):
		return &fs.PathError{Op: "pivot_root", Path: putOld, Err: syscall.EINVAL}
	}
	if pm, ok := v.mountByID(v.mounts[nr].parent); ok && pm.group != 0 {
		return &fs.PathError{Op: "pivot_root", Path: newRoot, Err: syscall.EINVAL}
	}
	if om, _, ok := v.resolveLocked(putOld); ok && om.group != 0 {
		return &fs.PathError{Op: "pivot_root", Path: putOld, Err: syscall.EINVAL}
	}
	newID, oldRoot := v.mounts[nr].id, v.rootIDLocked()
	old := rel(putOld, newRoot)
	var moved, above []mount
	for _, m := range v.mounts {
		switch {
		case m.id == newID:
			m.point, m.parent = ".", 0
			moved = append(moved, m)
		case m.point != newRoot && under(m.point, newRoot):
			m.point = rel(m.point, newRoot)
			moved = append(moved, m)
		case Detached(m.point): // BUG-0229: not in the tree; stays where descriptors find it
			above = append(above, m)
		default: // the old tree, below putOld
			if m.id == oldRoot {
				m.parent = newID
			}
			m.point = inside(old, m.point)
			above = append(above, m)
		}
	}
	v.mounts = append(above, moved...) // at one point the old tree's mount lies on top
	sort.SliceStable(v.mounts, func(i, j int) bool { return depth(v.mounts[i].point) > depth(v.mounts[j].point) })
	return nil
}

// rootIDLocked is the number of the mount at "." with no parent.
func (v *VFS) rootIDLocked() int {
	for _, m := range v.mounts {
		if m.point == "." && m.parent == 0 {
			return m.id
		}
	}
	return 0
}

// rel is name (at or below dir) relative to dir ("." for dir itself).
func rel(name, dir string) string {
	switch {
	case name == dir:
		return "."
	case dir == ".":
		return name
	}
	return strings.TrimPrefix(name, dir+"/")
}
