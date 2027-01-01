// capture.go is the input stream as sound.Input (W60-S04, spec §3.3.35): the
// first input descriptor, whose ring of 32 pages the controller fills round
// and round while somebody listens. Each completed page's interrupt hands
// on what is full, by LPIB. A driver a whole ring late (320 ms) loses that
// ring. Hands out frames only under its own lock. Docs: ADR-0022.
package hda

import (
	"errors"
	"fmt"
	"slices"
	"sync"
)

const inputIndex = 0 // stream descriptor 0: the input streams come first

// Capture is one input stream on a path; nil never raises an interrupt.
type Capture struct {
	c      *Controller
	codec  *Codec
	bdlPA  uint64
	bufs   [Buffers][]byte
	format uint16
	rate   int

	mu    sync.Mutex
	got   func([]byte) // nil: stopped
	next  int          // the oldest page not handed on
	lpib0 uint32
	path  Path
}

// NewCapture sets the input stream up for codec's path.
func NewCapture(c *Controller, codec *Codec, path Path, page DMAPage) (*Capture, error) {
	if c.iss == 0 {
		return nil, errors.New("the controller has no input streams")
	}
	s := &Capture{c: c, codec: codec, path: path}
	pcm, _ := c.Verb(codec.CAd, path.Nodes[0], verbGetParam|paramPCM)
	if pcm&0x7FF == 0 {
		pcm, _ = c.Verb(codec.CAd, codec.AFG, verbGetParam|paramPCM)
	}
	s.format, s.rate = Format(pcm, defaultHz)
	bdlPA, bdl, err := page()
	if err != nil {
		return nil, err
	}
	s.bdlPA = bdlPA
	for i := range s.bufs {
		pa, mem, err := page()
		if err != nil {
			return nil, err
		}
		s.bufs[i] = mem[:BufferBytes]
		e := bdl[i*bdlEntry:]
		le.PutUint64(e, pa)
		le.PutUint32(e[8:], BufferBytes)
		le.PutUint32(e[12:], bdlIOC)
	}
	if err := codec.SetUpInput(c, path, captureTag, s.format); err != nil {
		return nil, err
	}
	c.resetStream(streamBase, s.bdlPA, s.format, captureTag)
	c.r.W32(regINTCTL, c.r.R32(regINTCTL)|intGIE|1<<inputIndex)
	return s, nil
}

// Use records from another pin from now on; who listens goes on listening.
func (s *Capture) Use(p Path) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(p.Nodes, s.path.Nodes) {
		return nil
	}
	if err := s.codec.TurnOffInput(s.c, s.path); err != nil {
		return err
	}
	s.path = p
	return s.codec.SetUpInput(s.c, p, captureTag, s.format)
}

// Start has the stream run from page 0.
func (s *Capture) Start(got func([]byte)) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.got != nil {
		return 0, fmt.Errorf("hda: recording already")
	}
	s.got, s.next = got, 0
	r := s.c.r
	r.W32(streamBase+sdCTL, r.R32(streamBase+sdCTL)|ctlRUN)
	s.lpib0 = r.R32(streamBase + sdLPIB)
	return s.rate, nil
}

// Stop returns when no more frames will be handed on.
func (s *Capture) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = nil
	s.c.resetStream(streamBase, s.bdlPA, s.format, captureTag)
}

// Interrupt hands on the full pages and says whether the stream raised the
// interrupt.
func (s *Capture) Interrupt() (mine bool) {
	if s == nil || s.c.r.R32(regINTSTS)&(1<<inputIndex) == 0 {
		return false
	}
	r := s.c.r
	r.W8(streamBase+sdSTS, r.R8(streamBase+sdSTS)&(stsBCIS|stsErrors))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.got == nil {
		return true
	}
	at := (r.R32(streamBase+sdLPIB) - s.lpib0) % (Buffers * BufferBytes)
	for filling := int(at) / BufferBytes; s.next != filling; s.next = (s.next + 1) % Buffers {
		s.got(s.bufs[s.next])
	}
	return true
}
