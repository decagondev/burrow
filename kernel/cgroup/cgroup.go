// Package cgroup is cgroup v2's hierarchy (W39-S04, pure, host-tested):
// groups in a tree with Linux's rules (controllers are enabled for a
// group's children by its cgroup.subtree_control, only from what it has
// itself; a group with processes may not enable any for its children, the
// root aside, and only domain controllers (memory): "no internal processes";
// pids and cpu are threaded controllers, as Linux's; a group with processes or children
// cannot be removed), and the pids and memory controllers' counts and
// limits, charged hierarchically: a charge that any group on the way up
// cannot take fails, and that group's events count it. The cpu controller
// (S05) keeps its numbers here too and asks the nucleus to apply them.
// kernel/proc says which process is where and charges; Files serves the
// cgroup2 file system. Never imports kernel/proc.
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S04).
package cgroup

import (
	"sort"
	"strings"
	"sync"
	"syscall"
)

// Controller bits.
const (
	CPU    = 1 << iota // S05
	Memory             // memory.max, memory.high, memory.current
	Pids               // pids.max, pids.current
	all    = CPU | Memory | Pids
	domain = Memory // the controllers "no internal processes" holds for
)

var names = []struct {
	bit  int
	name string
}{{CPU, "cpu"}, {Memory, "memory"}, {Pids, "pids"}}

// Max is a limit of "max": none.
const Max = -1

// Tree is one hierarchy (the kernel has one).
type Tree struct {
	mu   sync.Mutex
	root *Group
	last int
	// S05 (kernel/proc's cgcpu.go): told when a group's cpu settings change
	// and when a group is removed, and asked for cpu.stat's numbers (µs)
	OnCPU   func(g *Group)
	OnRmdir func(g *Group)
	CPUStat func(g *Group) (usageUsec, throttled, throttledUsec int64)
	// W55-S02 (kernel/proc's cgcharge.go): called before a memory file of g
	// is read, for charges not made yet, and after g's limits change
	OnMem func(g *Group, limits bool)
}

// Group is one cgroup.
type Group struct {
	tree     *Tree
	id       int
	name     string
	parent   *Group
	kids     map[string]*Group
	procs    map[int]bool // global pids of the processes in it
	subtree  int          // controllers enabled for its children
	pidsMax  int64
	pids     int64 // tasks (processes' threads) in it and below
	pidsMaxN int64 // pids.events max: forks refused here
	memMax   int64
	memHigh  int64
	mem      int64 // bytes charged here and below
	memPeak  int64
	ev       Events
	frozen   bool
	cpu      CPUSettings // S05
	// W41-S09 (owner.go): the directory's owner (and its delegable files'),
	// and its maker, who owns the other files
	uid, gid   uint32
	fuid, fgid uint32
}

// Events are memory.events' counts.
type Events struct{ High, Max, OOM, OOMKill int64 }

// CPUSettings are cpu.weight and cpu.max (S05).
type CPUSettings struct {
	Weight        int // 1..10000, 100 by default
	Quota, Period int64
}

// New is a tree with only its root.
func New() *Tree {
	t := &Tree{}
	t.root = t.newGroup("", nil)
	return t
}

func (t *Tree) newGroup(name string, parent *Group) *Group {
	t.last++
	return &Group{tree: t, id: t.last, name: name, parent: parent, kids: map[string]*Group{}, procs: map[int]bool{},
		pidsMax: Max, memMax: Max, memHigh: Max, cpu: CPUSettings{Weight: 100, Quota: Max, Period: 100000}}
}

// Root is the tree's root group.
func (t *Tree) Root() *Group { return t.root }

// ID is a group's number (S05: the nucleus's name for it).
func (g *Group) ID() int { return g.id }

// Parent is the group above g, nil for the root.
func (g *Group) Parent() *Group { return g.parent }

// Path is g's path from the root ("/" for the root, "/a/b").
func (g *Group) Path() string {
	if g.parent == nil {
		return "/"
	}
	var parts []string
	for n := g; n.parent != nil; n = n.parent {
		parts = append([]string{n.name}, parts...)
	}
	return "/" + strings.Join(parts, "/")
}

// Rel is g's path from base, as /proc/<pid>/cgroup and a cgroup
// namespace show it ("/" for base itself; g outside base is "/..").
func (g *Group) Rel(base *Group) string {
	p, b := g.Path(), base.Path()
	switch {
	case b == "/":
		return p
	case p == b:
		return "/"
	case strings.HasPrefix(p, b+"/"):
		return p[len(b):]
	}
	return "/.."
}

// Lookup is the group at path (relative to from, "" or "." for from).
func (t *Tree) Lookup(from *Group, path string) (*Group, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := from
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." {
			continue
		}
		k, ok := g.kids[part]
		if !ok {
			return nil, false
		}
		g = k
	}
	return g, true
}

// Mkdir makes group name below g: EEXIST, EINVAL for a bad name.
func (t *Tree) Mkdir(g *Group, name string) (*Group, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case name == "" || strings.ContainsAny(name, "/\n") || strings.HasPrefix(name, "cgroup.") || isControlName(name):
		return nil, syscall.EINVAL
	case g.kids[name] != nil:
		return nil, syscall.EEXIST
	}
	k := t.newGroup(name, g)
	g.kids[name] = k
	return k, nil
}

// Rmdir removes g: EBUSY while it has processes or children.
func (t *Tree) Rmdir(g *Group) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case g.parent == nil:
		return syscall.EBUSY
	case len(g.procs) > 0 || len(g.kids) > 0:
		return syscall.EBUSY
	}
	delete(g.parent.kids, g.name)
	if t.OnRmdir != nil {
		go t.OnRmdir(g) // not under the tree's lock
	}
	return nil
}

// Kids are g's children, by name.
func (g *Group) Kids() []*Group {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	out := make([]*Group, 0, len(g.kids))
	for _, k := range g.kids {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// Name is g's directory name ("" for the root).
func (g *Group) Name() string { return g.name }

// controllers are what g may use: all for the root, else what its parent
// enables for its children.
func (g *Group) controllers() int {
	if g.parent == nil {
		return all
	}
	return g.parent.subtree
}

// Has says whether controller c is enabled in g (its parent enabled it).
func (g *Group) Has(c int) bool {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	return g.parent != nil && g.controllers()&c != 0
}

// Move puts global pid in g, from wherever it was: EBUSY when g enables
// a domain controller for its children ("no internal processes"; the root aside).
func (t *Tree) Move(pid int, from, g *Group) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g.parent != nil && g.subtree&domain != 0 {
		return syscall.EBUSY
	}
	if from != nil {
		delete(from.procs, pid)
	}
	g.procs[pid] = true
	return nil
}

// Leave takes global pid out of g (its exit).
func (t *Tree) Leave(pid int, g *Group) {
	t.mu.Lock()
	delete(g.procs, pid)
	t.mu.Unlock()
}

// Procs are the global pids in g, ascending.
func (g *Group) Procs() []int {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	out := make([]int, 0, len(g.procs))
	for pid := range g.procs {
		out = append(out, pid)
	}
	sort.Ints(out)
	return out
}

// Populated says whether g or a group below it has a process.
func (g *Group) Populated() bool {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	return g.populatedLocked()
}

func (g *Group) populatedLocked() bool {
	if len(g.procs) > 0 {
		return true
	}
	for _, k := range g.kids {
		if k.populatedLocked() {
			return true
		}
	}
	return false
}

func isControlName(name string) bool {
	for _, n := range names {
		if strings.HasPrefix(name, n.name+".") {
			return true
		}
	}
	return false
}
