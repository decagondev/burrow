package virtiogpu

// render.go - drawing with the host's GL (W61-S04; virtio's "virgl"). Mesa
// turns a program's OpenGL into a stream of commands, which the host runs
// in a context of that program's alone: it reaches the resources we put in
// the context, and those are the ones the program has a handle for. What is
// in the stream is the host's to check.

import (
	"errors"
	"fmt"
	"sync"
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const (
	cmdCapsetInfo     = 0x108
	cmdGetCapset      = 0x109
	cmdContextCreate  = 0x200
	cmdContextDestroy = 0x201
	cmdContextAttach  = 0x202
	cmdContextDetach  = 0x203
	cmdCreate3D       = 0x204
	cmdTransferTo3D   = 0x205
	cmdTransferFrom3D = 0x206
	cmdSubmit3D       = 0x207
	flagFence         = 1
	contextAt         = 16 // the header's context number
	contextName       = 64
	commandMax        = requestMax - headerBytes - 8
	maxHandles        = 4096
	maxSyncobjs       = 64
	resourceBytesMax  = 1 << 30
)

// capset is one set of what the host's GL can do.
type capset struct {
	id, version uint32
	data        []byte
}

// start3D asks the host what it can draw. The interrupt must be served.
func (g *GPU) start3D() error {
	if !g.virgl {
		return nil
	}
	for i := range g.dev.Config.R32(cfgCapsets) {
		b, err := g.do(command(cmdCapsetInfo, i, uint32(0)), 16)
		if err != nil {
			return err
		}
		id, version, size := le.Uint32(b), le.Uint32(b[4:]), int(le.Uint32(b[8:]))
		if size == 0 || size > pageBytes-headerBytes || id >= 64 {
			continue
		}
		data, err := g.do(command(cmdGetCapset, id, version), size)
		if err != nil {
			return err
		}
		g.capsets = append(g.capsets, capset{id, version, data})
	}
	if len(g.capsets) == 0 {
		return errors.New("the host names nothing it can draw")
	}
	return nil
}

func (g *GPU) draws() string {
	if len(g.capsets) == 0 {
		return "2D"
	}
	return fmt.Sprintf("3D (%d capability sets)", len(g.capsets))
}

// session is one program's context on the host, made when first needed.
type session struct {
	g        *GPU
	timeline uint64

	mu  sync.Mutex
	id  uint32
	seq uint64
}

// NewSession makes g a drm.Sessions.
func (g *GPU) NewSession(*drm.Client) drm.Session {
	if len(g.capsets) == 0 {
		return nil
	}
	return &session{g: g, timeline: drm.NewContext()}
}

// in3D makes f, a session's answer, one of the client's.
func in3D[T any](f func(*session, *drm.Client, *T, devfs.Caller) error) func(*drm.Client, *T, devfs.Caller) error {
	return func(c *drm.Client, q *T, u devfs.Caller) error {
		s, ok := c.Session.(*session)
		if !ok {
			s = nil // a card in 2D: only GETPARAM has an answer
		}
		return f(s, c, q, u)
	}
}

// context is s's number on the host.
func (s *session) context() (uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != 0 {
		return s.id, nil
	}
	id := s.g.resource() // resources and contexts have numbers of their own; one row does for both
	const name = "burrow"
	req := append(command(cmdContextCreate, uint32(len(name)), uint32(0)), make([]byte, contextName)...)
	copy(req[headerBytes+8:], name)
	if _, err := s.g.do(inContext(id, req), 0); err != nil {
		return 0, syscall.EIO
	}
	s.id = id
	return id, nil
}

func inContext(id uint32, req []byte) []byte {
	le.PutUint32(req[contextAt:], id)
	return req
}

// Opened lets s's context reach o.
func (s *session) Opened(o *drm.Object) error {
	p, err := s.g.known(o)
	if p == nil || err != nil {
		return err
	}
	return s.attach(cmdContextAttach, p)
}

// known is o at the host; nil for a buffer it has no use for. A dumb buffer
// is one of pixels as wide as its rows.
func (g *GPU) known(o *drm.Object) (*picture, error) {
	if pitch := o.DumbPitch(); pitch != 0 && pitch%4 == 0 {
		q := &drm.ModeFbCmd2{Pixel_format: drm.FormatXrgb8888}
		q.Pitches[0] = uint32(pitch)
		if err := o.Prepare(q); err != nil {
			return nil, err
		}
	}
	p, _ := o.Priv.(*picture)
	return p, nil
}

func (s *session) attach(what uint32, p *picture) error {
	id, err := s.context()
	if err != nil {
		return err
	}
	if _, err := s.g.do(inContext(id, command(what, p.id, uint32(0))), 0); err != nil {
		return syscall.EIO
	}
	return nil
}

// Closed takes o out of the context again.
func (s *session) Closed(o *drm.Object) {
	if p, ok := o.Priv.(*picture); ok {
		s.attach(cmdContextDetach, p)
	}
}

func (s *session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != 0 {
		s.g.do(inContext(s.id, command(cmdContextDestroy)), 0)
		s.id = 0
	}
}

// start sends req as work of the context's and returns its fence, which the
// host ends when the work is done.
func (s *session) start(req []byte) (*drm.Fence, error) {
	id, err := s.context()
	if err != nil {
		return nil, err
	}
	s.mu.Lock() // numbered as they go
	defer s.mu.Unlock()
	s.seq++
	f := drm.NewFence("virtio_gpu", fmt.Sprint("context ", id), s.timeline, s.seq)
	le.PutUint32(req[4:], flagFence)
	le.PutUint64(req[8:], s.g.fence.Add(1))
	err = s.g.control.send(inContext(id, req), headerBytes, func(b []byte) {
		if t := le.Uint32(b); t < respOK || t >= respErr {
			f.Signal(syscall.EIO)
			return
		}
		f.Signal(nil)
	})
	if err != nil {
		f.Signal(syscall.ENOMEM)
		return nil, syscall.ENOMEM
	}
	return f, nil
}
