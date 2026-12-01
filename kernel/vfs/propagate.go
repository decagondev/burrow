package vfs

// propagate.go - mount propagation (W41-S04), Linux's shared subtrees: a
// mount may be in a peer group (shared: a mount or unmount below any peer
// happens below every peer), a slave of one (it receives the group's
// events and sends none back), private (the default: neither) or
// unbindable (private, and never bound elsewhere). Peers and slaves may be
// in any view of one family (views.go), so a mount below a shared mount in
// one namespace appears in the others. A mount made below a shared mount
// is shared itself (Linux's invent_group_ids), and what reaches a peer or
// a slave is a copy of the whole tree mounted (a recursive bind with its
// submounts), at the place that peer shows the same directory. Every
// change that may propagate holds the family's change lock, then its own
// view's lock, then each other view's in turn. Never decides who may:
// kernel/proc checks CAP_SYS_ADMIN. Docs: docs/04-plan/waves/WAVE-41-oci-podman.md.

import (
	"io/fs"
	"syscall"
)

// Propagation is what SetPropagation makes a mount: MS_SHARED, MS_SLAVE,
// MS_PRIVATE or MS_UNBINDABLE.
type Propagation int

const (
	Shared Propagation = iota + 1
	Slave
	Private
	Unbindable
)

// family is v's registry, made on first use, for a change that takes its
// lock before v's own.
func (v *VFS) family() *views {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.tree()
}

func (t *views) nextGroup() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastGroup++
	return t.lastGroup
}

// SetPropagation gives the top mount at point (and, recursive, every mount
// below it) a propagation type, as mount(2) with MS_SHARED.. does.
// Making a slave of a mount alone in its group makes it private, as Linux.
func (v *VFS) SetPropagation(point string, p Propagation, recursive bool) error {
	t := v.family()
	t.change.Lock()
	defer t.change.Unlock()
	size := groupSizes(t.live(), v)
	v.mu.Lock()
	defer v.mu.Unlock()
	top := v.topLocked(point)
	if top < 0 {
		return &fs.PathError{Op: "mount", Path: point, Err: syscall.EINVAL}
	}
	ids := map[int]bool{v.mounts[top].id: true}
	if recursive { // the mounts below it, by parent and by place (one mounted before "/" has no parent)
		ids = v.descendants(v.mounts[top].id)
		for _, m := range v.mounts {
			if under(m.point, point) {
				ids[m.id] = true
			}
		}
	}
	for i := range v.mounts {
		m := &v.mounts[i]
		if !ids[m.id] {
			continue
		}
		switch p {
		case Shared:
			if m.group == 0 {
				m.group = t.nextGroup()
			}
		case Slave:
			if m.group != 0 && size[m.group] > 1 {
				m.master = m.group
			}
			m.group = 0
		default:
			m.group, m.master = 0, 0
		}
		m.unbindable = p == Unbindable
	}
	return nil
}

// groupSizes counts each peer group's mounts in every view; v's lock is
// not held by the caller.
func groupSizes(all []*VFS, v *VFS) map[int]int {
	out := map[int]int{}
	for _, w := range all {
		w.mu.RLock()
		for _, m := range w.mounts {
			if m.group != 0 {
				out[m.group]++
			}
		}
		w.mu.RUnlock()
	}
	return out
}

// topLocked is the index of the top mount at point, or -1.
func (v *VFS) topLocked(point string) int {
	for i, m := range v.mounts {
		if m.point == point {
			return i
		}
	}
	return -1
}

// byIDLocked is the index of the mount numbered id, or -1.
func (v *VFS) byIDLocked(id int) int {
	for i, m := range v.mounts {
		if m.id == id {
			return i
		}
	}
	return -1
}

// rec is one mount of a view, as the planner sees it.
type rec struct {
	view              *VFS
	id, group, master int
}

// snapshot lists every live view's mounts; v's lock is held by the caller.
func snapshot(t *views, v *VFS) []rec {
	var out []rec
	for _, w := range t.live() {
		if w != v {
			w.mu.RLock()
		}
		for _, m := range w.mounts {
			out = append(out, rec{w, m.id, m.group, m.master})
		}
		if w != v {
			w.mu.RUnlock()
		}
	}
	return out
}
