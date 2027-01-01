package virtiogpu

// ring.go - one queue and the commands on their way. A command takes one
// descriptor of the ring, which names a page with a table of more: its
// request in pages of our own, and a page for the answer.

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"burrow/kernel/virtio"
)

const (
	descNext, descWrite, descIndirect = 1, 2, 4
	descBytes                         = 16
	tableMax                          = pageBytes / descBytes
	requestMax                        = (tableMax - 1) * pageBytes
)

type page struct {
	pa  uint64
	mem []byte
}

type ring struct {
	dev  *virtio.Device
	dma  DMAPage
	free chan *slot

	mu   sync.Mutex // the queue
	q    *virtio.Queue
	busy map[uint16]*slot

	spareMu sync.Mutex
	spare   []page // request pages between commands
}

type slot struct {
	head   uint16
	table  page
	answer page
	req    []page
	done   func()
}

func newRing(dev *virtio.Device, index uint16, dma DMAPage) (*ring, error) {
	size := uint16(1)
	for size*2 <= min(dev.QueueMax(index), queueMax) {
		size *= 2
	}
	pa, mem, err := dma()
	if err != nil {
		return nil, err
	}
	r := &ring{dev: dev, dma: dma, busy: map[uint16]*slot{}, free: make(chan *slot, size)}
	if r.q, err = virtio.NewQueue(index, size, pa, mem); err != nil {
		return nil, err
	}
	for i := range min(size, 16) {
		s := &slot{head: i}
		for _, p := range []*page{&s.table, &s.answer} {
			if p.pa, p.mem, err = dma(); err != nil {
				return nil, err
			}
		}
		r.free <- s
	}
	return r, dev.SetupQueue(r.q)
}

func (r *ring) page() (page, error) {
	r.spareMu.Lock()
	defer r.spareMu.Unlock()
	if n := len(r.spare); n > 0 {
		p := r.spare[n-1]
		r.spare = r.spare[:n-1]
		return p, nil
	}
	pa, mem, err := r.dma()
	return page{pa, mem}, err
}

func (r *ring) putDesc(s *slot, i int, pa uint64, n int, flags uint16) {
	b := s.table.mem[i*descBytes:]
	le.PutUint64(b, pa)
	le.PutUint32(b[8:], uint32(n))
	le.PutUint16(b[12:], flags)
	le.PutUint16(b[14:], uint16(i+1))
}

// send gives the device req with room for an answer of n bytes, and has
// done told when it has answered (on the interrupt's goroutine).
func (r *ring) send(req []byte, n int, done func(answer []byte)) error {
	if len(req) > requestMax || n > pageBytes {
		return errors.New("virtiogpu: a command too long")
	}
	s := <-r.free
	s.req = s.req[:0]
	i := 0
	for ; i*pageBytes < len(req); i++ {
		p, err := r.page()
		if err != nil {
			r.recycle(s)
			return err
		}
		s.req = append(s.req, p)
		r.putDesc(s, i, p.pa, copy(p.mem, req[i*pageBytes:]), descNext)
	}
	clear(s.answer.mem[:n])
	r.putDesc(s, i, s.answer.pa, n, descWrite)
	s.done = func() {
		b := append([]byte(nil), s.answer.mem[:n]...)
		r.recycle(s)
		if done != nil {
			done(b)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.q.SetDesc(s.head, s.table.pa, uint32((i+1)*descBytes), descIndirect)
	r.busy[s.head] = s
	r.q.Offer(s.head)
	r.dev.Kick(r.q)
	return nil
}

func (r *ring) recycle(s *slot) {
	r.spareMu.Lock()
	r.spare = append(r.spare, s.req...)
	r.spareMu.Unlock()
	s.req = s.req[:0]
	r.free <- s
}

// reap takes what the device has answered.
func (r *ring) reap() {
	var done []*slot
	r.mu.Lock()
	for {
		id, _, ok := r.q.Used()
		if !ok {
			break
		}
		if s := r.busy[id]; s != nil {
			delete(r.busy, id)
			done = append(done, s)
		}
	}
	r.mu.Unlock()
	for _, s := range done {
		s.done()
	}
}

// do sends req and waits for the answer.
func (r *ring) do(req []byte, n int) ([]byte, error) {
	answer := make(chan []byte, 1)
	if err := r.send(req, n, func(b []byte) { answer <- b }); err != nil {
		return nil, err
	}
	t := time.NewTimer(waitMax)
	defer t.Stop()
	select {
	case b := <-answer:
		return b, nil
	case <-t.C:
		return nil, fmt.Errorf("virtiogpu: no answer to command %#x", le.Uint32(req))
	}
}
