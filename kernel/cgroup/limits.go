package cgroup

// limits.go - cgroup.subtree_control and the pids and memory controllers'
// charges (W39-S04): a charge walks from the group to the root, and the
// first group whose limit it would pass refuses it and counts the event
// (pids.events max, memory.events max); a group's counts include every
// group below it, as Linux's. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"strings"
	"syscall"
)

// SetSubtree applies a cgroup.subtree_control write ("+pids -memory"):
// a controller g has not got is ENOENT; enabling a domain one while g has
// processes is EBUSY (no internal processes; not for the root); disabling one a child
// still enables below is EBUSY.
func (t *Tree) SetSubtree(g *Group, words string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	next := g.subtree
	for _, w := range strings.Fields(words) {
		if len(w) < 2 || w[0] != '+' && w[0] != '-' {
			return syscall.EINVAL
		}
		bit := 0
		for _, n := range names {
			if n.name == w[1:] {
				bit = n.bit
			}
		}
		switch {
		case bit == 0 || g.controllers()&bit == 0:
			return syscall.ENOENT
		case w[0] == '+':
			next |= bit
		default:
			next &^= bit
		}
	}
	switch {
	case next&^g.subtree&domain != 0 && g.parent != nil && len(g.procs) > 0:
		return syscall.EBUSY
	case g.subtree&^next != 0:
		for _, k := range g.kids {
			if k.subtree&(g.subtree&^next) != 0 {
				return syscall.EBUSY
			}
		}
	}
	g.subtree = next
	return nil
}

// ChargePids counts n more tasks (forks and threads) in g and above:
// EAGAIN when one of them would pass its pids.max.
func (t *Tree) ChargePids(g *Group, n int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for x := g; x != nil; x = x.parent {
		if x.pidsMax != Max && x.parent != nil && x.controllers()&Pids != 0 && x.pids+n > x.pidsMax {
			x.pidsMaxN++
			return syscall.EAGAIN
		}
	}
	for x := g; x != nil; x = x.parent {
		x.pids += n
	}
	return nil
}

// UnchargePids gives back n tasks.
func (t *Tree) UnchargePids(g *Group, n int64) {
	t.mu.Lock()
	for x := g; x != nil; x = x.parent {
		x.pids -= n
	}
	t.mu.Unlock()
}

// ChargeMem counts bytes more in g and above; false (and memory.events
// max and oom counted where it failed) when a group would pass memory.max.
// memory.high passed counts a high event and is allowed.
func (t *Tree) ChargeMem(g *Group, bytes int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for x := g; x != nil; x = x.parent {
		if x.parent == nil || x.controllers()&Memory == 0 {
			continue
		}
		if x.memMax != Max && x.mem+bytes > x.memMax {
			x.ev.Max++
			x.ev.OOM++
			return false
		}
		if x.memHigh != Max && x.mem+bytes > x.memHigh {
			x.ev.High++
		}
	}
	for x := g; x != nil; x = x.parent {
		x.mem += bytes
		x.memPeak = max(x.memPeak, x.mem)
	}
	return true
}

// ForceMem counts bytes more in g and above whatever the limits: memory
// already in use (W55-S02). memory.high passed counts a high event.
func (t *Tree) ForceMem(g *Group, bytes int64) {
	t.mu.Lock()
	for x := g; x != nil; x = x.parent {
		x.mem += bytes
		x.memPeak = max(x.memPeak, x.mem)
		if x.parent != nil && x.memHigh != Max && x.mem > x.memHigh {
			x.ev.High++
		}
	}
	t.mu.Unlock()
}

// MemLimited says whether memory.max or memory.high is set for g or above.
// (Set and not yet enabled by the parent counts too: it may be any moment.)
func (t *Tree) MemLimited(g *Group) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for x := g; x != nil; x = x.parent {
		if x.memMax != Max || x.memHigh != Max {
			return true
		}
	}
	return false
}

// UnchargeMem gives back bytes.
func (t *Tree) UnchargeMem(g *Group, bytes int64) {
	t.mu.Lock()
	for x := g; x != nil; x = x.parent {
		x.mem -= bytes
	}
	t.mu.Unlock()
}

// OOMKill counts an out-of-memory kill in g (memory.events oom_kill) and
// in the group above whose limit refused the charge.
func (t *Tree) OOMKill(g *Group) {
	t.mu.Lock()
	for x := g; x != nil && x.parent != nil; x = x.parent {
		x.ev.OOMKill++
	}
	t.mu.Unlock()
}

// SetPidsMax, SetMemMax and SetMemHigh set a limit (Max: none).
func (t *Tree) SetPidsMax(g *Group, v int64) { t.mu.Lock(); g.pidsMax = v; t.mu.Unlock() }
func (t *Tree) SetMemMax(g *Group, v int64)  { t.mu.Lock(); g.memMax = v; t.mu.Unlock() }
func (t *Tree) SetMemHigh(g *Group, v int64) { t.mu.Lock(); g.memHigh = v; t.mu.Unlock() }

// SetFrozen records cgroup.freeze (kernel/proc stops and continues the tasks).
func (t *Tree) SetFrozen(g *Group, on bool) { t.mu.Lock(); g.frozen = on; t.mu.Unlock() }

// Below are the global pids in g and every group below it (cgroup.kill,
// cgroup.freeze).
func (g *Group) Below() []int {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	var out []int
	var walk func(x *Group)
	walk = func(x *Group) {
		for pid := range x.procs {
			out = append(out, pid)
		}
		for _, k := range x.kids {
			walk(k)
		}
	}
	walk(g)
	return out
}

// Stats is a snapshot of g's numbers for its files.
type Stats struct {
	Controllers, Subtree int
	PidsMax, Pids        int64
	PidsEvents           int64
	MemMax, MemHigh      int64
	Mem, MemPeak         int64
	Events               Events
	Frozen, Populated    bool
	CPU                  CPUSettings
}

// Stats is g's snapshot.
func (g *Group) Stats() Stats {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	return Stats{Controllers: g.controllers(), Subtree: g.subtree, PidsMax: g.pidsMax, Pids: g.pids,
		PidsEvents: g.pidsMaxN, MemMax: g.memMax, MemHigh: g.memHigh, Mem: g.mem, MemPeak: g.memPeak,
		Events: g.ev, Frozen: g.frozen, Populated: g.populatedLocked(), CPU: g.cpu}
}

// Tree is the hierarchy g is in.
func (g *Group) Tree() *Tree { return g.tree }

// CanChargePids says whether n more tasks fit in g and above (a fork or a
// thread is refused before it is made); a refusal counts pids.events max.
func (t *Tree) CanChargePids(g *Group, n int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for x := g; x != nil; x = x.parent {
		if x.pidsMax != Max && x.parent != nil && x.controllers()&Pids != 0 && x.pids+n > x.pidsMax {
			x.pidsMaxN++
			return false
		}
	}
	return true
}

// ForcePids counts n more tasks whatever the limits (a move, a task CanChargePids allowed).
func (t *Tree) ForcePids(g *Group, n int64) {
	t.mu.Lock()
	for x := g; x != nil; x = x.parent {
		x.pids += n
	}
	t.mu.Unlock()
}
