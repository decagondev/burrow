package i915

// contextparam.go - making a context and what may be set of one (Linux's
// gem/i915_gem_context.c, whose errors these are).

import (
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const (
	createExtended    = 1 << 0
	createOneTimeline = 1 << 1 // all its work in order: so it is here anyway
	extensionSet      = 0
	maxExtensions     = 512

	paramSpaceBytes  = 0x3
	paramNoCapture   = 0x4
	paramBannable    = 0x5
	paramPriority    = 0x6
	paramRecoverable = 0x8
	paramSpace       = 0x9
	paramEngines     = 0xA
	paramPersistence = 0xB
	paramProtected   = 0xD

	capSysAdmin = 21
	slotNone    = 0xFFFF // no engine in this place
)

func (s *session) contextCreate(_ *drm.Client, q *contextCreate, u devfs.Caller) error {
	if q.Flags&^(createExtended|createOneTimeline) != 0 {
		return syscall.EINVAL
	}
	if s.g.dead.Load() {
		return syscall.EIO
	}
	p, err := s.g.newProgram()
	if err != nil {
		return err
	}
	if q.Flags&createExtended != 0 {
		err = s.extend(p, q.Extensions, u)
	}
	if err == nil {
		q.ID, err = s.addProgram(p)
	}
	if err != nil {
		p.close()
	}
	return err
}

// extend does what the chain of extensions at va says.
func (s *session) extend(p *program, va uint64, u devfs.Caller) error {
	type set struct {
		extension
		Param contextParam
	}
	for n := 0; va != 0; n++ {
		if n == maxExtensions {
			return syscall.E2BIG
		}
		head, err := drm.InSlice[extension](u, va, 1, 1)
		if err != nil {
			return err
		}
		if head[0].Flags != 0 || head[0].Reserved != [4]uint32{} {
			return syscall.EINVAL
		}
		if head[0].Name != extensionSet {
			return syscall.EINVAL
		}
		q, err := drm.InSlice[set](u, va, 1, 1)
		if err != nil {
			return err
		}
		if q[0].Param.ID != 0 {
			return syscall.EINVAL
		}
		if err := s.set(p, &q[0].Param, u); err != nil {
			return err
		}
		va = head[0].Next
	}
	return nil
}

func (s *session) contextSet(_ *drm.Client, q *contextParam, u devfs.Caller) error {
	p, err := s.program(q.ID)
	if err != nil {
		return err
	}
	return s.set(p, q, u)
}

func (s *session) set(p *program, q *contextParam, u devfs.Caller) error {
	if q.Size != 0 && q.Param != paramEngines {
		return syscall.EINVAL
	}
	if q.Param == paramSpace {
		if s.g.gen.shared() {
			return syscall.ENODEV
		}
		return s.setSpace(p, q)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch q.Param {
	case paramNoCapture:
		p.noCapture = q.Value != 0
	case paramBannable:
		if q.Value == 0 {
			return syscall.EPERM // whoever it is: a chip that hangs for ever helps nobody
		}
	case paramRecoverable:
		p.recoverable = q.Value != 0
	case paramPersistence:
		p.persistent = q.Value != 0
	case paramPriority:
		return syscall.ENODEV // work is done in the order it comes
	case paramEngines:
		return p.setEngines(q, u)
	case paramProtected:
		if q.Value != 0 {
			return syscall.ENODEV
		}
	default:
		return syscall.EINVAL
	}
	return nil
}

// setSpace has p use another set of addresses; only before its first work.
func (s *session) setSpace(p *program, q *contextParam) error {
	s.mu.Lock()
	r := s.rooms[uint32(q.Value)]
	if r == nil || q.Value>>32 != 0 {
		s.mu.Unlock()
		return syscall.ENOENT
	}
	r.ref()
	s.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hw != nil || p.closed {
		r.unref()
		return syscall.EINVAL
	}
	p.room.Swap(r).unref()
	return nil
}

// setEngines names the engines work may be given to, by their places.
func (p *program) setEngines(q *contextParam, u devfs.Caller) error {
	const head, each = 8, 4
	if p.hw != nil || q.Size < head || (q.Size-head)%each != 0 || (q.Size-head)/each > maxSlots {
		return syscall.EINVAL
	}
	ext, err := drm.InSlice[uint64](u, q.Value, 1, 1)
	if err != nil {
		return err
	}
	if ext[0] != 0 {
		return syscall.EINVAL // several engines as one
	}
	type engine struct{ Class, Instance uint16 }
	es, err := drm.InSlice[engine](u, q.Value+head, (q.Size-head)/each, maxSlots)
	if err != nil {
		return err
	}
	slots := make([]bool, len(es))
	for i, e := range es {
		switch e {
		case engine{classRender, 0}:
			slots[i] = true
		case engine{slotNone, slotNone}:
		default:
			return syscall.ENOENT
		}
	}
	p.slots = slots
	return nil
}

func (s *session) contextGet(_ *drm.Client, q *contextParam, _ devfs.Caller) error {
	p, err := s.program(q.ID)
	if err != nil {
		return err
	}
	p.mu.Lock()
	r, yes := p.room.Load(), false
	q.Size = 0
	switch q.Param {
	case paramSpaceBytes:
		q.Value = p.g.size()
	case paramNoCapture:
		yes = p.noCapture
	case paramBannable:
		yes = true
	case paramRecoverable:
		yes = p.recoverable
	case paramPersistence:
		yes = p.persistent
	case paramPriority, paramProtected:
		q.Value = 0
	case paramSpace:
		if p.g.gen.shared() {
			err = syscall.ENODEV
		} else if p.closed {
			err = syscall.ENOENT
		} else {
			r.ref()
		}
	default:
		err = syscall.EINVAL
	}
	p.mu.Unlock()
	switch q.Param {
	case paramNoCapture, paramBannable, paramRecoverable, paramPersistence:
		q.Value = 0
		if yes {
			q.Value = 1
		}
	case paramSpace:
		if err != nil {
			return err
		}
		id, err := s.addRoom(r)
		if err != nil {
			r.unref()
			return err
		}
		q.Value = uint64(id)
	}
	return err
}
