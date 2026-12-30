package vfs

// spread.go - carrying a mount or an unmount to the peers and slaves of
// the mount it happened below (W41-S04; the rules are in propagate.go).
// A plan walks the event's peer group, then each group of slaves that is
// itself shared, breadth first, each group once: the event's own group's
// members take copies in the source mounts' groups (peers of them), a
// plain slave takes copies that are slaves of the step's group, and a
// shared slave's group takes copies in fresh groups of their own that are
// slaves of the step it was reached from. A copy goes where the target
// shows the directory the event's mount covers; a target whose root is
// below it gets none. Never decides who may: kernel/proc checks.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md.

// step is one peer group an event reaches; groups maps a source mount's
// group to its copies' group here (the source's own at the first step).
type step struct {
	g      int
	groups map[int]int
	up     *step
}

func (s *step) groupOf(t *views, src int) int {
	if s.up == nil || src == 0 {
		return src
	}
	if n, ok := s.groups[src]; ok {
		return n
	}
	n := t.nextGroup()
	s.groups[src] = n
	return n
}

// target is a mount that takes a copy, as a member of a step's group or
// as a slave of it.
type target struct {
	view  *VFS
	id    int
	at    *step
	slave bool
}

// plan lists the mounts an event below a mount of group g reaches; the
// mounts in skip (of view v) take nothing.
func plan(recs []rec, g int, v *VFS, skip map[int]bool) []target {
	var out []target
	queue := []*step{{g: g}}
	seen := map[int]bool{g: true}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		for _, r := range recs {
			switch {
			case r.view == v && skip[r.id]:
			case r.group == s.g:
				out = append(out, target{r.view, r.id, s, false})
			case r.master == s.g && r.group == 0:
				out = append(out, target{r.view, r.id, s, true})
			case r.master == s.g && !seen[r.group]:
				seen[r.group] = true
				queue = append(queue, &step{g: r.group, groups: map[int]int{}, up: s})
			}
		}
	}
	return out
}

// spreadAddLocked copies tree (mounts just added in v, the root first and
// each mount after its parent) to every mount pm's group reaches.
func (v *VFS) spreadAddLocked(t *views, pm mount, tree []mount) {
	if pm.group == 0 {
		return
	}
	skip := map[int]bool{pm.id: true}
	for _, m := range tree {
		skip[m.id] = true
	}
	fsPath := inside(pm.base, rel(tree[0].point, pm.point))
	for _, tg := range plan(snapshot(t, v), pm.group, v, skip) {
		w := tg.view
		if w != v {
			w.mu.Lock()
		}
		w.copyTreeLocked(t, tg, fsPath, tree, v.unit)
		if w != v {
			w.mu.Unlock()
		}
	}
}

// copyTreeLocked puts a copy of tree where target tg shows fsPath.
func (w *VFS) copyTreeLocked(t *views, tg target, fsPath string, tree []mount, unit int) {
	i := w.byIDLocked(tg.id)
	if i < 0 || !under(fsPath, w.mounts[i].base) {
		return
	}
	m := w.mounts[i]
	root := inside(m.point, rel(fsPath, m.base))
	ids := map[int]int{}
	for k, src := range tree {
		c := src
		c.point = inside(root, rel(src.point, tree[0].point))
		c.id = t.nextID()
		c.parent = m.id
		if k > 0 {
			c.parent = ids[src.parent]
		}
		ids[src.id] = c.id
		c.group, c.master = tg.at.groupOf(t, src.group), src.master
		switch {
		case tg.slave:
			c.group, c.master = 0, tg.at.groupOf(t, src.group)
		case tg.at.up != nil:
			c.master = tg.at.up.groupOf(t, src.group)
		}
		if w.unit != unit { // from another user namespace's (BUG-0326)
			c.kept |= c.flags
			c.locked = k > 0
		}
		w.insertLocked(c)
	}
}

// spreadRemoveLocked takes gone's copies (at its place, from the same
// file system and root) from every mount pm's group reaches: with what is
// below them when detach, else only those with nothing below.
func (v *VFS) spreadRemoveLocked(t *views, pm, gone mount, detach bool) {
	if pm.group == 0 {
		return
	}
	fsPath := inside(pm.base, rel(gone.point, pm.point))
	for _, tg := range plan(snapshot(t, v), pm.group, v, map[int]bool{pm.id: true}) {
		w := tg.view
		if w != v {
			w.mu.Lock()
		}
		w.removeCopyLocked(tg.id, fsPath, gone, detach)
		if w != v {
			w.mu.Unlock()
		}
	}
}

func (w *VFS) removeCopyLocked(id int, fsPath string, gone mount, detach bool) {
	i := w.byIDLocked(id)
	if i < 0 || !under(fsPath, w.mounts[i].base) {
		return
	}
	point := inside(w.mounts[i].point, rel(fsPath, w.mounts[i].base))
	for _, c := range w.mounts {
		if c.point != point || c.parent != id || c.base != gone.base || c.kind != gone.kind || c.source != gone.source {
			continue
		}
		out := w.descendants(c.id)
		if len(out) == 1 || detach {
			w.dropLocked(out)
		}
		return
	}
}

// dropLocked takes the mounts numbered in gone out of the table.
func (w *VFS) dropLocked(gone map[int]bool) {
	var keep []mount
	for _, m := range w.mounts {
		if !gone[m.id] {
			keep = append(keep, m)
		}
	}
	w.mounts = keep
}

// shareLocked puts every mount of tree that has no peer group in a new
// one, in the table too: a tree mounted below a shared mount.
func (v *VFS) shareLocked(t *views, tree []mount) []mount {
	for k := range tree {
		if tree[k].group != 0 {
			continue
		}
		tree[k].group = t.nextGroup()
		if i := v.byIDLocked(tree[k].id); i >= 0 {
			v.mounts[i].group = tree[k].group
		}
	}
	return tree
}
