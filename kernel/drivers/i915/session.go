package i915

// session.go - what the driver keeps for a program that has the card open:
// its contexts and sets of addresses by the numbers it knows them by.
// Context 0 is there from the start. Work outlives the program that asked
// for it: what it was drawing may be on its way to another.

import (
	"sync"
	"sync/atomic"
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const (
	maxContexts = 4096 // of one program
	maxSlots    = 64   // engines a context names
	classRender = 0    // as programs count engines
)

type session struct {
	g *GPU

	mu       sync.Mutex
	contexts map[uint32]*program
	rooms    map[uint32]*room
	last     uint32 // number given
	closed   bool
}

// program is a context as its program sees it: one or more engines, each
// with a state of its own, over one set of addresses.
type program struct {
	g *GPU

	mu          sync.Mutex // one piece of work, or change, at a time
	room        atomic.Pointer[room]
	slots       []bool     // which of its engines are there
	hw          []*Context // made with the first work
	recoverable bool
	noCapture   bool
	persistent  bool
	guilty      uint32       // contexts of it that broke
	sent        []*drm.Fence // the latest pieces of work
	closed      bool
}

// NewSession makes g a drm.Sessions.
func (g *GPU) NewSession(*drm.Client) drm.Session {
	return &session{g: g, contexts: map[uint32]*program{}, rooms: map[uint32]*room{}}
}

// in makes f, a session's answer, one of the client's.
func in[T any](f func(*session, *drm.Client, *T, devfs.Caller) error) func(*drm.Client, *T, devfs.Caller) error {
	return func(c *drm.Client, q *T, u devfs.Caller) error { return f(c.Session.(*session), c, q, u) }
}

func (s *session) Opened(*drm.Object) error { return nil }

// Closed takes o out of the program's addresses.
func (s *session) Closed(o *drm.Object) {
	if s.g.gen.shared() {
		return // it is everybody's place; Forget takes it
	}
	rooms := map[*room]bool{}
	s.mu.Lock()
	for _, p := range s.contexts {
		if r := p.room.Load(); !rooms[r] && r.held() {
			rooms[r] = true
		}
	}
	for _, r := range s.rooms {
		if !rooms[r] && r.held() {
			rooms[r] = true
		}
	}
	s.mu.Unlock()
	for r := range rooms {
		r.leave(o)
		r.unref()
	}
}

func (s *session) Close() {
	s.mu.Lock()
	contexts, rooms := s.contexts, s.rooms
	s.contexts, s.rooms, s.closed = nil, nil, true
	s.mu.Unlock()
	go func() {
		for _, p := range contexts {
			p.close()
		}
		for _, r := range rooms {
			r.unref()
		}
	}()
}

func (g *GPU) newProgram() (*program, error) {
	r, err := g.newRoom()
	if err != nil {
		return nil, err
	}
	p := &program{g: g, slots: []bool{true}, recoverable: true, persistent: true}
	p.room.Store(r)
	return p, nil
}

// close gives back all p has when its work is over.
func (p *program) close() {
	p.mu.Lock()
	p.closed = true
	hw := p.hw
	p.hw = nil
	p.mu.Unlock()
	for _, c := range hw {
		if c != nil {
			c.Close()
		}
	}
	p.room.Load().unref()
}

// program is context id; 0 is made when first asked for.
func (s *session) program(id uint32) (*program, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.contexts[id]
	if p != nil {
		return p, nil
	}
	if id != 0 || s.closed {
		return nil, syscall.ENOENT
	}
	p, err := s.g.newProgram()
	if err != nil {
		return nil, err
	}
	s.contexts[0] = p
	return p, nil
}

// number is one not in use, for a context or a set of addresses.
func (s *session) number() (uint32, error) {
	if s.closed || len(s.contexts)+len(s.rooms) >= maxContexts {
		return 0, syscall.ENOMEM
	}
	for s.last++; s.last == 0 || s.contexts[s.last] != nil || s.rooms[s.last] != nil; s.last++ {
	}
	return s.last, nil
}

func (s *session) addProgram(p *program) (uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.number()
	if err == nil {
		s.contexts[id] = p
	}
	return id, err
}

func (s *session) addRoom(r *room) (uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.number()
	if err == nil {
		s.rooms[id] = r
	}
	return id, err
}

func (s *session) contextDestroy(_ *drm.Client, q *contextDestroy, _ devfs.Caller) error {
	if q.Pad != 0 {
		return syscall.EINVAL
	}
	s.mu.Lock()
	p := s.contexts[q.ID]
	if p == nil || q.ID == 0 {
		s.mu.Unlock()
		return syscall.ENOENT
	}
	delete(s.contexts, q.ID)
	s.mu.Unlock()
	go p.close()
	return nil
}

func (s *session) spaceCreate(_ *drm.Client, q *spaceControl, _ devfs.Caller) error {
	if q.Flags != 0 || q.Extensions != 0 {
		return syscall.EINVAL
	}
	if s.g.gen.shared() {
		return syscall.ENODEV
	}
	r, err := s.g.newRoom()
	if err != nil {
		return err
	}
	if q.ID, err = s.addRoom(r); err != nil {
		r.unref()
	}
	return err
}

func (s *session) spaceDestroy(_ *drm.Client, q *spaceControl, _ devfs.Caller) error {
	if q.Flags != 0 || q.Extensions != 0 {
		return syscall.EINVAL
	}
	s.mu.Lock()
	r := s.rooms[q.ID]
	delete(s.rooms, q.ID)
	s.mu.Unlock()
	if r == nil {
		return syscall.ENOENT
	}
	r.unref()
	return nil
}

// resetStats says whether the context broke; no other is ever hurt by it.
func (s *session) resetStats(_ *drm.Client, q *resetStats, u devfs.Caller) error {
	if q.Flags != 0 || q.Pad != 0 {
		return syscall.EINVAL
	}
	p, err := s.program(q.ID)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.judge()
	q.Resets, q.Guilty, q.Pending = 0, p.guilty, 0
	if u.Capable(capSysAdmin) {
		q.Resets = uint32(s.g.resets.Load())
	}
	return nil
}
