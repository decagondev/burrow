package netstack

// bridge.go - a learning switch (W39-S07): the bridge is itself a NIC of
// a stack (bridge0, with the jails' gateway address), and veth ends
// enslaved to it are its ports: a frame from a port or from the bridge's
// own NIC goes to the port its destination MAC was last seen on, else to
// every other port and the NIC. An enslaved end stays a NIC of its stack,
// as a Linux port is a link (W41-S07: netavark brings it up by index), but
// its stack's frames go nowhere and its peer's go to the bridge. Docs:
// WAVE-39-jails.md (S07).

import (
	"context"
	"fmt"
	"sync"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// Bridge is one switch.
type Bridge struct {
	mu    sync.Mutex
	Name  string
	MAC   tcpip.LinkAddress
	link  *channel.Endpoint
	st    *stack.Stack
	nic   tcpip.NICID
	stop  context.CancelFunc
	ports map[*VethEnd]bool
	fdb   map[tcpip.LinkAddress]*VethEnd // nil value: the bridge's own NIC
}

// NewBridge is a bridge attached to st as a NIC named name, down.
func NewBridge(st *stack.Stack, name string) (*Bridge, error) {
	b := &Bridge{Name: name, MAC: newEnd(name).MAC, ports: map[*VethEnd]bool{}, fdb: map[tcpip.LinkAddress]*VethEnd{}}
	b.link = channel.New(256, vethMTU+14, b.MAC)
	nic := FreeNIC(st)
	if err := st.CreateNICWithOptions(nic, ethernet.New(b.link), stack.NICOptions{Name: name, Disabled: true}); err != nil {
		return nil, fmt.Errorf("bridge %s: %v", name, err)
	}
	ctx, stop := context.WithCancel(context.Background())
	b.st, b.nic, b.stop = st, nic, stop
	go b.pump(ctx)
	return b, nil
}

// NIC is where the bridge's own interface is.
func (b *Bridge) NIC() (*stack.Stack, tcpip.NICID) { return b.st, b.nic }

// Enslave makes e a port: its peer's frames go to the bridge.
func (b *Bridge) Enslave(e *VethEnd) {
	b.mu.Lock()
	b.ports[e] = true
	b.mu.Unlock()
	e.mu.Lock()
	e.master = func(frame []byte) { b.forward(frame, e) }
	e.bridge = b
	e.mu.Unlock()
}

// Ports are the ends enslaved to b.
func (b *Bridge) Ports() []*VethEnd {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*VethEnd, 0, len(b.ports))
	for e := range b.ports {
		out = append(out, e)
	}
	return out
}

// Release takes e off the bridge (it is then attached nowhere).
func (b *Bridge) Release(e *VethEnd) {
	b.mu.Lock()
	delete(b.ports, e)
	for mac, p := range b.fdb {
		if p == e {
			delete(b.fdb, mac)
		}
	}
	b.mu.Unlock()
	e.mu.Lock()
	e.master, e.bridge = nil, nil
	e.mu.Unlock()
}

// Delete removes the bridge and releases its ports.
func (b *Bridge) Delete() {
	b.mu.Lock()
	ports := b.ports
	b.ports = map[*VethEnd]bool{}
	b.mu.Unlock()
	for e := range ports {
		b.Release(e)
	}
	b.stop()
	b.st.RemoveNIC(b.nic)
}

// pump takes what the bridge's own NIC sends into the switch.
func (b *Bridge) pump(ctx context.Context) {
	for {
		pkt := b.link.ReadContext(ctx)
		if pkt == nil {
			return
		}
		v := pkt.ToView()
		pkt.DecRef()
		frame := append([]byte(nil), v.AsSlice()...)
		v.Release()
		b.forward(frame, nil)
	}
}

// forward switches frame, which came from port from (nil: the bridge's NIC).
func (b *Bridge) forward(frame []byte, from *VethEnd) {
	if len(frame) < 14 {
		return
	}
	dst, src := tcpip.LinkAddress(frame[0:6]), tcpip.LinkAddress(frame[6:12])
	b.mu.Lock()
	b.fdb[src] = from
	to, known := b.fdb[dst]
	var flood []*VethEnd
	if !known || dst[0]&1 != 0 {
		for p := range b.ports {
			if p != from {
				flood = append(flood, p)
			}
		}
	}
	b.mu.Unlock()
	switch {
	case known && dst[0]&1 == 0 && to == from:
	case known && dst[0]&1 == 0 && to == nil:
		b.up(frame)
	case known && dst[0]&1 == 0:
		to.Send(frame)
	default:
		for _, p := range flood {
			p.Send(frame)
		}
		if from != nil {
			b.up(frame)
		}
	}
}

// up gives frame to the bridge's own NIC.
func (b *Bridge) up(frame []byte) {
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), frame...))})
	b.link.InjectInbound(0, pkt)
	pkt.DecRef()
}

// Send transmits frame out of end e: it arrives at e's peer.
func (e *VethEnd) Send(frame []byte) {
	p := e.peer
	p.mu.Lock()
	to, master := p.link, p.master
	if p.st == nil {
		to = nil
	}
	p.mu.Unlock()
	switch {
	case master != nil:
		master(append([]byte(nil), frame...))
	case to != nil:
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), frame...))})
		to.InjectInbound(0, pkt)
		pkt.DecRef()
	}
}
