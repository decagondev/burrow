package proc

// cgcharge.go - a process's cgroup and what it is charged (W39-S04):
// every Mem's frames come through a wrapper of the nucleus that charges
// the Mem's group a page for each frame it hands out and records whose
// the frame is, so the group is given it back whoever frees it (a
// copy-on-write frame's last owner may be another group's process); a
// charge the group's memory.max refuses fails the allocation, which kills
// the process as an out-of-memory frame always has (W14-S01), and counts
// memory.events oom and oom_kill. A process in the root group is charged
// nothing. pids counts a process and each of its threads (charged at
// fork and clone, refused with EAGAIN past pids.max, given back when the
// thread or process ends). Shared objects (/dev/shm, SysV segments), the
// page cache, pipe and socket buffers are not charged.
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S04).

import (
	"errors"
	"sync"
	"sync/atomic"

	"burrow/kernel/cgroup"
)

var errCgroupOOM = errors.New("proc: out of memory in the cgroup")

// frameCharges are the frames charged to a group, by nucleus and frame.
var frameCharges = struct {
	sync.Mutex
	n atomic.Int64
	m map[frameKey]*cgroup.Group
}{m: map[frameKey]*cgroup.Group{}}

type frameKey struct {
	nu Nucleus
	pa uint64
}

// chargedNu is a Mem's nucleus: frames charged to the Mem's group.
type chargedNu struct {
	Nucleus
	m *Mem
}

// chargedBatch keeps the BatchMapper of a nucleus that has one (W36).
type chargedBatch struct {
	*chargedNu
	BatchMapper
}

// charging is m's wrapper of nu.
func charging(nu Nucleus, m *Mem) Nucleus {
	nu = uncharged(nu)
	w := &chargedNu{Nucleus: nu, m: m}
	if b, isB := nu.(BatchMapper); isB {
		return chargedBatch{w, b}
	}
	return w
}

// uncharged is nu without a Mem's charging.
func uncharged(nu Nucleus) Nucleus {
	switch c := nu.(type) {
	case *chargedNu:
		return c.Nucleus
	case chargedBatch:
		return c.chargedNu.Nucleus
	}
	return nu
}

// chargeFilled charges g with the frames the nucleus filled for a Mem of
// its (W55-S02, quickshare.go). They are in use, so nothing is refused.
func chargeFilled(nu Nucleus, g *cgroup.Group, filled []quickLogEntry) {
	g.Tree().ForceMem(g, int64(len(filled))*PageSize)
	frameCharges.Lock()
	for _, e := range filled {
		frameCharges.m[frameKey{nu, pageDown(e.paProt)}] = g
	}
	frameCharges.n.Add(int64(len(filled)))
	frameCharges.Unlock()
}

// setCgroup makes g (nil: the root) the group of m's frames from here on.
func (m *Mem) setCgroup(g *cgroup.Group) {
	m.askForTouches(false) // what is filled is charged as it was, and g's limits asked for the rest
	m.cg.Store(g)
}

// memTouched reads what the nucleus filled for g's processes, before
// memory.current and the like are shown; with limits, g has new ones and
// its processes ask for every touch again until these are looked at.
func (s *System) memTouched(g *cgroup.Group, limits bool) {
	for _, m := range s.memsOf(g.Below()) {
		if limits {
			m.askForTouches(false)
		} else if m.mu.TryLock() { // held: its holder has read the log
			m.mu.Unlock()
		}
	}
}

// memsOf is the memory of the live processes pids.
func (s *System) memsOf(pids []int) []*Mem {
	var mems []*Mem
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pid := range pids {
		if p := s.byPID[pid]; p != nil && !p.zombie {
			p.mu.Lock()
			if p.mem != nil {
				mems = append(mems, p.mem)
			}
			p.mu.Unlock()
		}
	}
	return mems
}

func (c *chargedNu) PageAlloc() (uint64, error) {
	pa, err := c.Nucleus.PageAlloc()
	g := c.m.cg.Load()
	if err != nil || g == nil {
		return pa, err
	}
	t := g.Tree()
	if !t.ChargeMem(g, PageSize) {
		c.Nucleus.PageFree(pa)
		t.OOMKill(g)
		return 0, errCgroupOOM
	}
	frameCharges.Lock()
	frameCharges.m[frameKey{c.Nucleus, pa}] = g
	frameCharges.n.Add(1)
	frameCharges.Unlock()
	return pa, nil
}

func (c *chargedNu) PageFree(pa uint64) {
	if frameCharges.n.Load() > 0 {
		k := frameKey{c.Nucleus, pa}
		frameCharges.Lock()
		g := frameCharges.m[k]
		if g != nil {
			delete(frameCharges.m, k)
			frameCharges.n.Add(-1)
		}
		frameCharges.Unlock()
		if g != nil {
			g.Tree().UnchargeMem(g, PageSize)
		}
	}
	c.Nucleus.PageFree(pa)
}

// cgroupOf is p's group (the tree's root when it was never moved).
func (p *Process) cgroupOf() *cgroup.Group {
	if g := p.cg.Load(); g != nil {
		return g
	}
	return p.sys.cgroups().Root()
}

// cgroups is the system's hierarchy, made on first use.
func (s *System) cgroups() *cgroup.Tree {
	s.cgOnce.Do(func() {
		if s.cgTree == nil {
			s.cgTree = cgroup.New()
		}
		s.cgTree.OnCPU, s.cgTree.OnRmdir, s.cgTree.CPUStat = s.cpuChanged, s.cpuGone, s.cpuStat // W39-S05
		s.cgTree.OnMem = s.memTouched                                                           // W55-S02
	})
	return s.cgTree
}

// Cgroups is the hierarchy, for cmd/kernel's /sys/fs/cgroup.
func (s *System) Cgroups() *cgroup.Tree { return s.cgroups() }

// joinCgroup puts p in g: its pids charge moves with it, its memory
// charges stay where they were made (as Linux), and its new frames are
// g's (none for the root).
func (p *Process) joinCgroup(g *cgroup.Group) error {
	t := p.sys.cgroups()
	from := p.cgroupOf()
	if err := t.Move(p.PID, from, g); err != nil {
		return err
	}
	p.mu.Lock()
	n := int64(len(p.threads))
	mem := p.mem
	p.mu.Unlock()
	n = max(n, 1)
	t.UnchargePids(from, n)
	t.ChargePids(g, n) // a move may pass pids.max, as on Linux; forks after it are refused
	if g == t.Root() {
		g = nil
	}
	p.cg.Store(g)
	if mem != nil {
		mem.setCgroup(g)
	}
	p.placeThreads() // W39-S05: its threads in the group's nucleus group
	return nil
}

// cgroupRoot is the group p's cgroup namespace sees as "/".
func (p *Process) cgroupRoot() *cgroup.Group {
	if ns := p.jail().cg; ns != nil {
		return ns.root
	}
	return p.sys.cgroups().Root()
}

// CgroupFS is the cgroup2 file system a mount by p shows: from its cgroup
// namespace's root (cmd/kernel's mount(2) type "cgroup2").
func (p *Process) CgroupFS() cgroup.FS {
	return cgroup.FS{Tree: p.sys.cgroups(), Base: p.cgroupRoot()}
}

// CgroupLine is /proc/<pid>/cgroup's line: "0::" and the group's path from
// p's cgroup namespace's root.
func (p *Process) cgroupLine() string { return "0::" + p.cgroupOf().Rel(p.cgroupRoot()) + "\n" }
