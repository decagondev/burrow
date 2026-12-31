// buffers.go - one open camera: its buffers, which the program maps, and
// the pictures that go through them. A buffer is the program's, or queued
// for the camera to fill, or done and waiting for the program. A picture
// that comes when none is queued is lost, as on Linux.
package v4l2

import (
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	pageBytes     = 4096
	maxBuffers    = 32
	minBuffers    = 2
	maxAllBuffers = 128 << 20 // of one program, together
)

type buffer struct {
	mem      Memory
	mapped   bool
	queued   bool
	done     bool
	used     int
	when     time.Duration
	sequence uint32
}

// handle is one open /dev/videoN.
type handle struct {
	d        *Device
	priority uint32 // d.mu (priority.go)

	stream sync.Mutex // starts and stops the camera; taken before mu
	on     bool       // under both

	mu      sync.Mutex
	bufs    []*buffer
	size    int   // of each
	queue   []int // for the camera, first to be filled first
	done    []int // for the program
	next    uint32
	fed     bool // a buffer was queued since it last stopped
	changed chan struct{}
	watched []*watch // events.go
	events  uint32   // sent so far
}

func (h *handle) Read([]byte) (int, error)  { return 0, syscall.EINVAL }
func (h *handle) Write([]byte) (int, error) { return 0, syscall.EINVAL }

func (h *handle) hasBuffers() bool { h.mu.Lock(); defer h.mu.Unlock(); return len(h.bufs) > 0 }
func (h *handle) streaming() bool  { h.mu.Lock(); defer h.mu.Unlock(); return h.on }

// wake tells whoever waits to look again. h.mu is held.
func (h *handle) wake() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// Close lets the camera go.
func (h *handle) Close() error {
	h.stream.Lock()
	h.halt()
	h.stream.Unlock()
	h.drop()
	h.d.letGo(h)
	return nil
}

// halt stops the camera, if it runs, and takes back every buffer. h.stream is held.
func (h *handle) halt() {
	h.mu.Lock()
	was := h.on
	h.on = false
	h.mu.Unlock()
	if was {
		h.d.cam.Stop()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queue, h.done, h.next, h.fed = nil, nil, 0, false
	for _, b := range h.bufs {
		b.queued, b.done = false, false
	}
	h.wake()
}

// drop lets the buffers go; a program that still maps one keeps its memory.
func (h *handle) drop() {
	h.mu.Lock()
	old := h.bufs
	h.bufs = nil
	h.mu.Unlock()
	for _, b := range old {
		b.mem.Release()
	}
}

func (h *handle) reqBufs(b []byte) error {
	n := int(min(le.Uint32(b), maxBuffers))
	if le.Uint32(b[4:]) != typeCapture || le.Uint32(b[8:]) != memoryMmap {
		return syscall.EINVAL
	}
	if err := h.d.claim(h); err != nil {
		return err
	}
	h.stream.Lock()
	defer h.stream.Unlock()
	if h.streaming() {
		return syscall.EBUSY
	}
	h.halt()
	h.drop()
	clear(b[12:])
	le.PutUint32(b[12:], bufCapMmap|bufCapOrphaned)
	if n == 0 {
		le.PutUint32(b, 0)
		h.d.letGo(h)
		return nil
	}
	m := h.d.current()
	size := h.d.cam.Formats()[m.Format].Sizes[m.Size].Bytes
	n = max(minBuffers, min(n, maxAllBuffers/pageUp(size)))
	var bufs []*buffer
	for range n {
		mem, err := NewMemory(int64(pageUp(size)))
		if err != nil {
			for _, b := range bufs {
				b.mem.Release()
			}
			return syscall.ENOMEM
		}
		bufs = append(bufs, &buffer{mem: mem})
	}
	h.mu.Lock()
	h.bufs, h.size = bufs, size
	h.mu.Unlock()
	le.PutUint32(b, uint32(n))
	return nil
}

func pageUp(n int) int { return (n + pageBytes - 1) &^ (pageBytes - 1) }

// MapBuffer is the memory at off, for mmap (proc's bufferMapper).
func (h *handle) MapBuffer(off, n uint64) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	step := uint64(pageUp(h.size))
	if len(h.bufs) == 0 || off%step != 0 || off/step >= uint64(len(h.bufs)) || n > step {
		return nil, syscall.EINVAL
	}
	b := h.bufs[off/step]
	b.mapped = true
	return b.mem, nil
}

// at is the buffer a struct v4l2_buffer names. h.mu is held.
func (h *handle) at(b []byte) (int, error) {
	i := le.Uint32(b)
	if le.Uint32(b[4:]) != typeCapture || int(i) >= len(h.bufs) {
		return 0, syscall.EINVAL
	}
	return int(i), nil
}

// put writes buffer i as a struct v4l2_buffer. h.mu is held.
func (h *handle) put(b []byte, i int) {
	bf := h.bufs[i]
	clear(b)
	flags := uint32(bufMonotonic | bufStart)
	for _, f := range []struct {
		on  bool
		bit uint32
	}{{bf.mapped, bufMapped}, {bf.queued, bufQueued}, {bf.done, bufDone}} {
		if f.on {
			flags |= f.bit
		}
	}
	le.PutUint32(b, uint32(i))
	le.PutUint32(b[4:], typeCapture)
	le.PutUint32(b[8:], uint32(bf.used))
	le.PutUint32(b[12:], flags)
	le.PutUint32(b[16:], fieldNone)
	le.PutUint64(b[24:], uint64(bf.when/time.Second))
	le.PutUint64(b[32:], uint64(bf.when%time.Second/time.Microsecond))
	le.PutUint32(b[56:], bf.sequence)
	le.PutUint32(b[60:], memoryMmap)
	le.PutUint32(b[64:], uint32(i*pageUp(h.size)))
	le.PutUint32(b[72:], uint32(h.size))
}

func (h *handle) queryBuf(b []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i, err := h.at(b)
	if err == nil {
		h.put(b, i)
	}
	return err
}

func (h *handle) qBuf(b []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i, err := h.at(b)
	if err != nil || le.Uint32(b[60:]) != memoryMmap || h.bufs[i].queued || h.bufs[i].done {
		return syscall.EINVAL
	}
	if le.Uint32(b[12:])&bufRequest != 0 {
		return syscall.EBADR // requests are for decoders that take settings with a picture
	}
	h.bufs[i].queued, h.bufs[i].used = true, 0
	h.queue, h.fed = append(h.queue, i), true
	h.put(b, i)
	h.wake() // a poll that said POLLERR for want of a buffer
	return nil
}

// dqBuf hands out the oldest picture, or EAGAIN; proc waits if it may.
func (h *handle) dqBuf(b []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if le.Uint32(b[4:]) != typeCapture || le.Uint32(b[60:]) != memoryMmap || !h.on {
		return syscall.EINVAL
	}
	if len(h.done) == 0 {
		return syscall.EAGAIN
	}
	i := h.done[0]
	h.done = h.done[1:]
	h.bufs[i].done = false
	h.put(b, i)
	return nil
}

func (h *handle) streamOn(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	h.stream.Lock()
	defer h.stream.Unlock()
	if !h.hasBuffers() {
		return syscall.EINVAL
	}
	if h.streaming() {
		return nil
	}
	h.mu.Lock()
	h.on = true
	h.mu.Unlock()
	if err := h.d.cam.Start(h.d.current(), h.picture); err != nil {
		h.mu.Lock()
		h.on = false
		h.mu.Unlock()
		return syscall.EIO
	}
	return nil
}

func (h *handle) streamOff(b []byte) error {
	if le.Uint32(b) != typeCapture {
		return syscall.EINVAL
	}
	h.stream.Lock()
	defer h.stream.Unlock()
	h.halt()
	return nil
}

// picture puts what the camera sent into the next queued buffer.
func (h *handle) picture(p []byte, when time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.on {
		return
	}
	h.next++
	if len(h.queue) == 0 || len(p) > h.size {
		return // nobody wants it: the program is late, and its number shows it
	}
	i := h.queue[0]
	bf := h.bufs[i]
	if _, err := bf.mem.WriteAt(p, 0); err != nil {
		return // no memory: the buffer waits for the next
	}
	h.queue = slices.Delete(h.queue, 0, 1)
	bf.queued, bf.done, bf.used, bf.when, bf.sequence = false, true, len(p), when, h.next-1
	h.done = append(h.done, i)
	h.wake()
}
