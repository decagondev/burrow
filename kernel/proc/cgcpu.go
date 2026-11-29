package proc

// cgcpu.go - the cpu controller's Go half (W39-S05): a group that uses cpu
// (its parent enables it) gets a nucleus group, 1..255, when its settings
// are first written or a process joins it; its weight and cpu.max go to the
// nucleus as they are written; every user thread of a process in it is put
// in that nucleus group when it starts or its process moves, and taken out
// when the process leaves; rmdir gives the slot back. The hierarchy is
// flattened: each group is weighed on its own beside the others and the
// threads in none (one level, as nucleus/cgsched.h says). Without a nucleus
// that schedules groups (host tests) the numbers are kept and nothing is
// applied. Docs: docs/04-plan/waves/WAVE-39-jails.md (S05).

import (
	"sync"

	"burrow/kernel/cgroup"
)

// CgroupScheduler is a nucleus that schedules cpu cgroups (arch/amd64).
type CgroupScheduler interface {
	CgroupSet(id uint32, weight int, quotaNS, periodNS int64) error
	CgroupMove(nt uint64, id uint32) error
	CgroupDestroy(id uint32) error
	CgroupStat(id uint32) ([4]uint64, error)
}

const cgSlots = 255

// cpuSlots maps groups that use cpu to their nucleus groups.
type cpuSlots struct {
	mu   sync.Mutex
	of   map[*cgroup.Group]uint32
	used [cgSlots + 1]bool
}

// cgSched is the nucleus's cpu groups, or nil.
func (s *System) cgSched() CgroupScheduler {
	c, _ := s.nu.(CgroupScheduler)
	return c
}

// cpuSlot is g's nucleus group, made (with g's settings) when it has none;
// 0 when g does not use cpu, there is no room, or no nucleus schedules groups.
func (s *System) cpuSlot(g *cgroup.Group) uint32 {
	c := s.cgSched()
	if c == nil || g.Parent() == nil || !g.Has(cgroup.CPU) {
		return 0
	}
	s.slots.mu.Lock()
	defer s.slots.mu.Unlock()
	if s.slots.of == nil {
		s.slots.of = map[*cgroup.Group]uint32{}
	}
	if id, ok := s.slots.of[g]; ok {
		return id
	}
	for id := uint32(1); id <= cgSlots; id++ {
		if !s.slots.used[id] {
			cs := g.CPU()
			if c.CgroupSet(id, cs.Weight, quotaNS(cs.Quota), cs.Period*1000) != nil {
				return 0
			}
			s.slots.used[id], s.slots.of[g] = true, id
			return id
		}
	}
	return 0
}

// cpuChanged gives the nucleus g's new weight or cpu.max (cgroup's OnCPU).
func (s *System) cpuChanged(g *cgroup.Group) {
	if id := s.cpuSlot(g); id != 0 {
		cs := g.CPU()
		s.cgSched().CgroupSet(id, cs.Weight, quotaNS(cs.Quota), cs.Period*1000)
	}
}

// quotaNS is cpu.max's quota (µs) in ns; "max" stays -1 (the nucleus's none).
func quotaNS(us int64) int64 {
	if us == cgroup.Max {
		return -1
	}
	return us * 1000
}

// cpuGone gives back g's nucleus group (cgroup's OnRmdir).
func (s *System) cpuGone(g *cgroup.Group) {
	s.slots.mu.Lock()
	id, ok := s.slots.of[g]
	delete(s.slots.of, g)
	if ok {
		s.slots.used[id] = false
	}
	s.slots.mu.Unlock()
	if ok {
		s.cgSched().CgroupDestroy(id)
	}
}

// cpuStat is cpu.stat's numbers for g (cgroup's CPUStat): µs.
func (s *System) cpuStat(g *cgroup.Group) (usage, throttled, throttledUsec int64) {
	s.slots.mu.Lock()
	id := s.slots.of[g]
	s.slots.mu.Unlock()
	c := s.cgSched()
	if id == 0 || c == nil {
		return 0, 0, 0
	}
	st, err := c.CgroupStat(id)
	if err != nil {
		return 0, 0, 0
	}
	return int64(st[0] / 1000), int64(st[2]), int64(st[3] / 1000)
}

// placeThreads puts every thread of p in its group's nucleus group (0: none).
func (p *Process) placeThreads() {
	c := p.sys.cgSched()
	if c == nil {
		return
	}
	id := p.sys.cpuSlot(p.cgroupOf())
	p.mu.Lock()
	nts := make([]uint64, 0, len(p.threads))
	for _, t := range p.threads {
		nts = append(nts, t.nt)
	}
	p.mu.Unlock()
	for _, nt := range nts {
		c.CgroupMove(nt, id)
	}
}

// placeThread puts one new thread of p in its group's nucleus group.
func (p *Process) placeThread(nt uint64) {
	if c := p.sys.cgSched(); c != nil {
		if id := p.sys.cpuSlot(p.cgroupOf()); id != 0 {
			c.CgroupMove(nt, id)
		}
	}
}
