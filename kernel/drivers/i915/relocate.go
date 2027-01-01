package i915

// relocate.go - work that names its buffers by relocations (Haswell; what
// Mesa's crocus does): the program says where in its commands the address
// of which buffer stands, and what it took the address to be. The driver
// places the buffers, writes the addresses that are not as supposed, and
// tells the program where everything is for the next time (Linux's
// i915_gem_execbuffer.c, whose errors these are).

import (
	"syscall"

	"burrow/kernel/drm"
)

const (
	objectFence    = 1 << 0 // through a view of a tiled buffer: this chip's engines need none
	objectGlobal   = 1 << 1 // in the kernel's addresses too
	maxRelocations = 1 << 20
	drawDomains    = 0x3E // the chip's own, of the old "domains"

	objectBytes, objectAtAt = 56, 24 // execObject, and its At
	relocBytes, supposedAt  = 32, 16 // relocation, and its Supposed
)

type relocation struct {
	Target   uint32 // a handle, or a place in the list
	Delta    uint32
	At       uint64 // in the buffer
	Supposed uint64
	Read     uint32
	Write    uint32
}

// moving is what a task must know of a buffer whose place the driver picks.
type moving struct {
	hint, align uint64
	relocs      []relocation
	relocsAt    uint64
	told        []bool // relocs whose Supposed changed
}

// named is what a task has more of then.
type named struct {
	list    uint64 // where the program's list is
	byIndex bool   // relocations count the list's entries
	sure    bool   // the commands are right if every buffer is where the list says
	index   map[uint32]int
	moves   []moving // as bufs
	keep    map[*drm.Object]bool
}

// namedBuffers is task.buffers for a shared set of addresses.
func (t *task) namedBuffers(c *drm.Client, q *execbuffer, list []execObject) error {
	nm := &named{list: q.Objects, byIndex: q.Flags&execByIndex != 0, sure: q.Flags&execNoReloc != 0,
		index: make(map[uint32]int, len(list)), moves: make([]moving, len(list)), keep: make(map[*drm.Object]bool, len(list))}
	t.named = nm
	for i := range list {
		x := &list[i]
		if x.Flags&^objectKnown != 0 || x.Flags&(objectPinned|objectGlobal) != 0 || x.Alignment&(x.Alignment-1) != 0 || x.Relocations > maxRelocations {
			return syscall.EINVAL
		}
		if _, twice := nm.index[x.Handle]; twice {
			return syscall.EINVAL
		}
		o := c.Object(x.Handle)
		if o == nil {
			return syscall.ENOENT
		}
		nm.index[x.Handle] = i
		nm.keep[o] = true
		t.bufs = append(t.bufs, used{o: o, write: x.Flags&objectWrite != 0, async: x.Flags&objectAsync != 0})
		if x.Flags&objectPadded != 0 && x.Padded > uint64(o.Bytes) {
			return syscall.EINVAL
		}
		m := &nm.moves[i]
		m.hint, m.align, m.relocsAt = x.At, x.Alignment, x.RelocationsAt
		if x.Relocations == 0 {
			continue
		}
		var err error
		if m.relocs, err = drm.InSlice[relocation](t.u, x.RelocationsAt, x.Relocations, maxRelocations); err != nil {
			return err
		}
		m.told = make([]bool, len(m.relocs))
	}
	return t.checkRelocations()
}

// target is the buffer a relocation means.
func (t *task) target(r *relocation) (int, bool) {
	if t.named.byIndex {
		return int(r.Target), uint64(r.Target) < uint64(len(t.bufs))
	}
	i, ok := t.named.index[r.Target]
	return i, ok
}

// checkRelocations also learns from them what is written to.
func (t *task) checkRelocations() error {
	const word = 4
	for i := range t.named.moves {
		for j := range t.named.moves[i].relocs {
			r := &t.named.moves[i].relocs[j]
			to, ok := t.target(r)
			switch {
			case !ok:
				return syscall.ENOENT
			case r.Write&(r.Write-1) != 0, (r.Write|r.Read)&^drawDomains != 0,
				r.At%word != 0, r.At > uint64(t.bufs[i].o.Bytes)-word:
				return syscall.EINVAL
			}
			if r.Write != 0 {
				t.bufs[to].write = true
			}
		}
	}
	return nil
}

// settle places every buffer and makes the commands say so. g.placeMu is
// held. errUsed: something must end first; then all of it again.
func (t *task) settle(r *room) error {
	stay := t.named.sure
	for i := range t.bufs {
		m := &t.named.moves[i]
		va, err := r.settle(t.bufs[i].o, m.hint, m.align, t.named.keep)
		if err != nil {
			return err
		}
		t.bufs[i].va = va
		stay = stay && va == m.hint
	}
	if stay {
		return nil // the program says that its commands have these addresses
	}
	for i := range t.named.moves {
		if err := t.relocate(i); err != nil {
			return err
		}
	}
	return nil
}

// relocate writes the addresses into buffer i. Nobody may be at work with
// it: the chip may be reading them.
func (t *task) relocate(i int) error {
	m, o := &t.named.moves[i], t.bufs[i].o
	quiet := false
	for j := range m.relocs {
		r := &m.relocs[j]
		to, _ := t.target(r)
		va := t.bufs[to].va
		if va == r.Supposed {
			continue
		}
		if !quiet {
			if f := o.Resv.Fences(true); !drm.Over(f) {
				return errUsed{f}
			}
			quiet = true
		}
		if _, err := o.Mem.WriteAt(le.AppendUint32(nil, uint32(va)+r.Delta), int64(r.At)); err != nil {
			return syscall.EINVAL
		}
		r.Supposed, m.told[j] = va, true
	}
	return nil
}

// tell writes back where everything is now. A program that cannot be told
// only has more to do the next time.
func (t *task) tell() {
	for i := range t.named.moves {
		m := &t.named.moves[i]
		if va := t.bufs[i].va; va != 0 && va != m.hint {
			t.u.Out(t.named.list+uint64(i)*objectBytes+objectAtAt, le.AppendUint64(nil, va))
		}
		for j, told := range m.told {
			if told {
				t.u.Out(m.relocsAt+uint64(j)*relocBytes+supposedAt, le.AppendUint64(nil, m.relocs[j].Supposed))
			}
		}
	}
}
