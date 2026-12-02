package netstack

// tun.go - tun and tap devices (W41-S09): a NIC of a stack whose other
// side is a file, as Linux's /dev/net/tun. A tap's frames are ethernet, a
// tun's are IP packets; what the stack sends is read from the file, what
// the file writes arrives at the stack. pasta gives a rootless container
// its network through a tap. Starts down, as Linux's; ends with its file
// (no persistent devices). Never touches a card.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S09).

import (
	"crypto/rand"
	"fmt"
	"sync"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

const (
	tunMTU       = 1500
	tunQueueLen  = 512
	ethHdrLength = 14
)

// Tap is one tun or tap device.
type Tap struct {
	Name    string
	TAP     bool // ethernet frames; else IP packets
	link    *channel.Endpoint
	st      *stack.Stack
	nic     tcpip.NICID
	note    *channel.NotificationHandle
	mu      sync.Mutex
	changed chan struct{} // closed when a frame is queued or the device ends
	gone    bool
}

// NewTap makes name a NIC of st, down: a tap when tap is set, else a tun.
func NewTap(st *stack.Stack, name string, tap bool) (*Tap, error) {
	t := &Tap{Name: name, TAP: tap, st: st, changed: make(chan struct{})}
	var ep stack.LinkEndpoint
	if tap {
		var mac [6]byte
		rand.Read(mac[:])
		mac[0] = mac[0]&^1 | 2 // unicast, locally administered
		t.link = channel.New(tunQueueLen, tunMTU+ethHdrLength, tcpip.LinkAddress(mac[:]))
		ep = ethernet.New(t.link)
	} else {
		t.link = channel.New(tunQueueLen, tunMTU, "")
		ep = t.link
	}
	t.nic = FreeNIC(st)
	if err := st.CreateNICWithOptions(t.nic, ep, stack.NICOptions{Name: name, Disabled: true}); err != nil {
		return nil, fmt.Errorf("tun %s: %v", name, err)
	}
	t.note = t.link.AddNotify(t)
	return t, nil
}

// WriteNotify is the channel's word that the stack queued a frame.
func (t *Tap) WriteNotify() { t.wake() }

func (t *Tap) wake() {
	t.mu.Lock()
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
}

// Ready says whether a frame waits to be read, and gives a channel closed
// when that may have changed.
func (t *Tap) Ready() (bool, bool, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.link.NumQueued() > 0, t.gone, t.changed
}

// Next is the next frame the stack sent, nil when none waits.
func (t *Tap) Next() []byte {
	pkt := t.link.Read()
	if pkt == nil {
		return nil
	}
	view := pkt.ToView()
	pkt.DecRef()
	frame := append([]byte(nil), view.AsSlice()...)
	view.Release()
	return frame
}

// Deliver hands the stack one frame from the file: ethernet for a tap, an
// IP packet for a tun (its version says which protocol; proto, when not
// 0, is the packet information header's).
func (t *Tap) Deliver(frame []byte, proto tcpip.NetworkProtocolNumber) bool {
	if !t.TAP && proto == 0 {
		if len(frame) == 0 {
			return false
		}
		switch header.IPVersion(frame) {
		case header.IPv4Version:
			proto = header.IPv4ProtocolNumber
		case header.IPv6Version:
			proto = header.IPv6ProtocolNumber
		default:
			return false
		}
	}
	if t.TAP {
		proto = 0 // the ethernet endpoint reads its header
	}
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), frame...))})
	t.link.InjectInbound(proto, pkt)
	pkt.DecRef()
	return true
}

// Close takes the device out of its stack.
func (t *Tap) Close() {
	t.mu.Lock()
	if t.gone {
		t.mu.Unlock()
		return
	}
	t.gone = true
	t.mu.Unlock()
	t.link.RemoveNotify(t.note)
	t.st.RemoveNIC(t.nic)
	t.wake()
}
