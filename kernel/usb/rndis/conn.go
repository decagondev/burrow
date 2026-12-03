package rndis

// conn.go is RNDIS's control channel (W42-S03): a request goes out as
// SEND_ENCAPSULATED_COMMAND and its completion is fetched with
// GET_ENCAPSULATED_RESPONSE, when the interrupt endpoint says
// RESPONSE_AVAILABLE (Notified) or, since a device may say nothing, every
// few milliseconds while a request waits. Whatever is fetched is
// dispatched: a completion to the request with its id, an INDICATE_STATUS
// of the media to OnLink, a device's KEEPALIVE_MSG answered at once.
// Never holds its lock across the transport. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S03).

import (
	"fmt"
	"sync"
	"time"
)

// Transport carries control messages: Command sends one, Response
// fetches the next waiting (0 bytes, or 1 as QEMU's: none waiting).
type Transport interface {
	Command(msg []byte) error
	Response(buf []byte) (int, error)
}

const (
	pollEvery   = 5 * time.Millisecond
	answerLimit = 5 * time.Second // Linux's RNDIS_CONTROL_TIMEOUT_MS
)

// Conn is one device's control channel.
type Conn struct {
	t     Transport
	fetch sync.Mutex // one GET_ENCAPSULATED_RESPONSE at a time

	mu      sync.Mutex
	next    uint32
	waiting map[uint32]chan Message
	link    bool
	onLink  func(bool)

	Warn func(string, ...any)
}

// New is a channel over t; the link is up until the device says not.
func New(t Transport) *Conn {
	return &Conn{t: t, next: 1, waiting: map[uint32]chan Message{}, link: true, Warn: func(string, ...any) {}}
}

// LinkUp is the media state the device last indicated.
func (c *Conn) LinkUp() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.link
}

// OnLink calls f with every media change from now on.
func (c *Conn) OnLink(f func(bool)) {
	c.mu.Lock()
	c.onLink = f
	c.mu.Unlock()
}

// Notified fetches and dispatches what the device has waiting (the
// interrupt endpoint said RESPONSE_AVAILABLE).
func (c *Conn) Notified() error {
	for {
		got, err := c.fetchOne()
		if err != nil || !got {
			return err
		}
	}
}

// fetchOne fetches one message and dispatches it; got says there was one.
func (c *Conn) fetchOne() (got bool, err error) {
	c.fetch.Lock()
	buf := make([]byte, defaultControlBytes)
	n, err := c.t.Response(buf)
	c.fetch.Unlock()
	if err != nil || n < headerBytes+4 {
		return false, err
	}
	m, err := Parse(buf[:n])
	if err != nil {
		c.Warn("rndis: %v", err)
		return true, nil // passed over; the next may be good
	}
	c.dispatch(m)
	return true, nil
}

func (c *Conn) dispatch(m Message) {
	switch m.Type {
	case MsgIndicate:
		if len(m.B) < 12 {
			return
		}
		switch le(m.B, 8) {
		case StatusMediaConnect:
			c.setLink(true)
		case StatusMediaDisconn:
			c.setLink(false)
		}
	case MsgKeepalive:
		if err := c.t.Command(KeepaliveDone(m.ID)); err != nil {
			c.Warn("rndis: keepalive: %v", err)
		}
	default:
		c.mu.Lock()
		ch := c.waiting[m.ID]
		delete(c.waiting, m.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

func (c *Conn) setLink(up bool) {
	c.mu.Lock()
	changed, f := c.link != up, c.onLink
	c.link = up
	c.mu.Unlock()
	if changed && f != nil {
		f(up)
	}
}

// id is the next request id (never 0: an indication has none).
func (c *Conn) id() (uint32, chan Message) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.next
	c.next++
	if c.next == 0 {
		c.next = 1
	}
	ch := make(chan Message, 1)
	c.waiting[id] = ch
	return id, ch
}

// request sends build(id) and waits for its completion of type want.
func (c *Conn) request(want uint32, build func(id uint32) []byte) (Message, error) {
	id, ch := c.id()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()
	if err := c.t.Command(build(id)); err != nil {
		return Message{}, err
	}
	limit := time.After(answerLimit)
	for {
		select {
		case m := <-ch:
			if m.Type != want {
				return m, fmt.Errorf("rndis: answer %#x to a %#x", m.Type, want&^completion)
			}
			if s := m.Status(); s != StatusSuccess {
				return m, fmt.Errorf("rndis: status %#x", s)
			}
			return m, nil
		case <-limit:
			return Message{}, ErrTimeout
		case <-time.After(pollEvery):
			if _, err := c.fetchOne(); err != nil {
				return Message{}, err
			}
		}
	}
}

// Init initialises the device, offering maxTransfer bytes a transfer to
// the host, and checks it is an Ethernet device.
func (c *Conn) Init(maxTransfer uint32) (InitDone, error) {
	m, err := c.request(MsgInitDone, func(id uint32) []byte { return Init(id, maxTransfer) })
	if err != nil {
		return InitDone{}, err
	}
	d, err := ParseInitDone(m)
	if err == nil && d.Medium != MediumEthernet {
		err = fmt.Errorf("rndis: medium %d is not Ethernet", d.Medium)
	}
	return d, err
}

// Query asks oid's value.
func (c *Conn) Query(oid uint32) ([]byte, error) {
	m, err := c.request(MsgQueryDone, func(id uint32) []byte { return Query(id, oid) })
	if err != nil {
		return nil, err
	}
	return m.buffer(16)
}

// SetOID gives oid the value v.
func (c *Conn) SetOID(oid uint32, v []byte) error {
	_, err := c.request(MsgSetDone, func(id uint32) []byte { return Set(id, oid, v) })
	return err
}

// QueryLink asks the media state (a device may not know the OID: the
// link stays as it was).
func (c *Conn) QueryLink() {
	b, err := c.Query(OIDMediaConnect)
	if err == nil && len(b) >= 4 {
		c.setLink(le(b, 0) == mediaConnected)
	}
}
