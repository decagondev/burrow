package drm

// client.go - one open /dev/dri node: whose handles, framebuffers, sync
// objects and events these are. Closing it, however the program ended,
// gives everything back: the screens first, then what they showed.

import (
	"encoding/binary"
	"sync"
	"syscall"
)

const (
	maxEventBytes = 4096 // queued for one client, as Linux's event_space

	pollIn = 0x1
)

// Client is one open node.
type Client struct {
	d      *Device
	render bool

	// d.mu
	handles   map[uint32]*Object
	byObject  map[*Object]uint32
	next      uint32
	wasMaster bool
	auth      bool
	magic     uint32
	universal bool
	atomic    bool
	hotspot   bool
	closed    bool

	syncMu   sync.Mutex
	syncobjs map[uint32]*Syncobj
	nextSync uint32

	evMu    sync.Mutex
	events  [][]byte
	queued  int // bytes in events and promised to it
	changed chan struct{}

	Session Session // the driver's, or nil
}

func (d *Device) open(render bool) *Client {
	c := &Client{d: d, render: render, handles: map[uint32]*Object{}, byObject: map[*Object]uint32{},
		syncobjs: map[uint32]*Syncobj{}, changed: make(chan struct{})}
	if s, ok := d.drv.(Sessions); ok {
		c.Session = s.NewSession(c)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clients[c] = true
	if !render && d.master == nil { // as Linux: the first one in
		d.master, c.wasMaster, c.auth = c, true, true
	}
	return c
}

// OpenRender is a client of d's render node.
func (d *Device) OpenRender() *Client { return d.open(true) }

// Device is the device c is a client of.
func (c *Client) Device() *Device { return c.d }

// Close gives back all c has.
func (c *Client) Close() error {
	d := c.d
	d.mu.Lock()
	if c.closed {
		d.mu.Unlock()
		return nil
	}
	c.closed = true
	delete(d.clients, c)
	delete(d.magics, c.magic)
	d.mu.Unlock()
	d.dropMaster(c)
	d.kms.forgetClient(c)
	d.mu.Lock()
	var gone []*Object
	for _, o := range c.handles {
		if o.unrefLocked() {
			gone = append(gone, o)
		}
	}
	c.handles, c.byObject = nil, nil
	d.mu.Unlock()
	for _, o := range gone {
		o.free()
	}
	c.evMu.Lock()
	close(c.changed) // a reader in another thread looks again
	c.changed = make(chan struct{})
	c.evMu.Unlock()
	if c.Session != nil {
		c.Session.Close()
	}
	return nil
}

func (c *Client) Write([]byte) (int, error) { return 0, syscall.EINVAL }

// reserve makes room for an event of n bytes, which post then uses.
func (c *Client) reserve(n int) error {
	c.evMu.Lock()
	defer c.evMu.Unlock()
	if c.queued+n > maxEventBytes {
		return syscall.ENOMEM
	}
	c.queued += n
	return nil
}

func (c *Client) unreserve(n int) { c.evMu.Lock(); c.queued -= n; c.evMu.Unlock() }

// post queues an event there is room for.
func (c *Client) post(ev []byte) {
	c.evMu.Lock()
	defer c.evMu.Unlock()
	c.events = append(c.events, ev)
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *Client) Read(b []byte) (int, error) { return c.ReadCancel(b, nil) }

// ReadCancel returns the whole events that fit, waiting for one; none fits:
// 0, as Linux.
func (c *Client) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	for {
		c.evMu.Lock()
		n := 0
		for len(c.events) > 0 && n+len(c.events[0]) <= len(b) {
			n += copy(b[n:], c.events[0])
			c.queued -= len(c.events[0])
			c.events = c.events[1:]
		}
		some, changed := len(c.events) > 0, c.changed
		c.evMu.Unlock()
		if n > 0 || some {
			return n, nil
		}
		select {
		case <-changed:
		case <-cancel:
			return 0, syscall.EINTR
		}
	}
}

func (c *Client) WriteCancel(b []byte, _ <-chan struct{}) (int, error) { return c.Write(b) }

// Poll: readable with an event queued.
func (c *Client) Poll() (int16, <-chan struct{}) {
	c.evMu.Lock()
	defer c.evMu.Unlock()
	if len(c.events) > 0 {
		return pollIn, c.changed
	}
	return 0, c.changed
}

// vblankEvent is a struct drm_event_vblank.
func vblankEvent(typ uint32, user uint64, when int64, seq uint64, crtc uint32) []byte {
	b := make([]byte, 32)
	le := binary.LittleEndian
	le.PutUint32(b, typ)
	le.PutUint32(b[4:], uint32(len(b)))
	le.PutUint64(b[8:], user)
	le.PutUint32(b[16:], uint32(when/1e9))
	le.PutUint32(b[20:], uint32(when%1e9/1e3))
	le.PutUint32(b[24:], uint32(seq))
	le.PutUint32(b[28:], crtc)
	return b
}

// sequenceEvent is a struct drm_event_crtc_sequence.
func sequenceEvent(user uint64, when int64, seq uint64) []byte {
	b := make([]byte, 32)
	le := binary.LittleEndian
	le.PutUint32(b, TypeCrtcSequence)
	le.PutUint32(b[4:], uint32(len(b)))
	le.PutUint64(b[8:], user)
	le.PutUint64(b[16:], uint64(when))
	le.PutUint64(b[24:], seq)
	return b
}
