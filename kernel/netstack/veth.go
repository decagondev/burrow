package netstack

// veth.go - virtual ethernet pairs (W39-S06): two ends, each an ethernet
// NIC of whichever stack it is attached to; a frame one end's stack sends
// arrives at the other end's. An end is moved between network namespaces
// by detaching it from one stack and attaching it to another; a pair ends
// when either end is deleted or its stack closes. Starts down, as Linux's.
// Never touches a card. Docs: docs/04-plan/waves/WAVE-39-jails.md (S06).

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

const vethMTU = 1500

// VethEnd is one end of a pair.
type VethEnd struct {
	mu   sync.Mutex
	Name string
	MAC  tcpip.LinkAddress
	link *channel.Endpoint // while attached
	peer *VethEnd
	st   *stack.Stack
	nic  tcpip.NICID
	stop context.CancelFunc
	dead bool
}

// NewVeth is a pair named a and b, attached to nothing yet.
func NewVeth(a, b string) (*VethEnd, *VethEnd) {
	x, y := newEnd(a), newEnd(b)
	x.peer, y.peer = y, x
	return x, y
}

func newEnd(name string) *VethEnd {
	var mac [6]byte
	rand.Read(mac[:])
	mac[0] = mac[0]&^1 | 2 // unicast, locally administered
	return &VethEnd{Name: name, MAC: tcpip.LinkAddress(mac[:])}
}

// Peer is the other end.
func (e *VethEnd) Peer() *VethEnd { return e.peer }

// Stack and NIC are where e is attached (nil, 0: nowhere).
func (e *VethEnd) Stack() (*stack.Stack, tcpip.NICID) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.st, e.nic
}

// FreeNIC is a NIC id st does not use yet.
func FreeNIC(st *stack.Stack) tcpip.NICID {
	id := tcpip.NICID(1)
	for n := range st.NICInfo() {
		if n >= id {
			id = n + 1
		}
	}
	return id
}

// Attach makes e a NIC of st, down; its frames go to its peer.
func (e *VethEnd) Attach(st *stack.Stack) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.dead || e.st != nil {
		return fmt.Errorf("veth %s: attached or gone", e.Name)
	}
	nic := FreeNIC(st)
	link := channel.New(256, vethMTU+14, e.MAC) // a new one each time: removing a NIC closes its link
	if err := st.CreateNICWithOptions(nic, ethernet.New(link), stack.NICOptions{Name: e.Name, Disabled: true}); err != nil {
		return fmt.Errorf("veth %s: %v", e.Name, err)
	}
	ctx, stop := context.WithCancel(context.Background())
	e.st, e.nic, e.stop, e.link = st, nic, stop, link
	go e.pump(ctx, link)
	return nil
}

// Detach takes e out of its stack (its addresses and routes with it).
func (e *VethEnd) Detach() {
	e.mu.Lock()
	st, nic, stop := e.st, e.nic, e.stop
	e.st, e.nic, e.stop = nil, 0, nil
	e.mu.Unlock()
	if stop != nil {
		stop()
	}
	if st != nil {
		st.RemoveNIC(nic)
	}
}

// Delete ends the pair: both ends leave their stacks.
func (e *VethEnd) Delete() {
	for _, x := range []*VethEnd{e, e.peer} {
		x.mu.Lock()
		x.dead = true
		x.mu.Unlock()
		x.Detach()
	}
}

// pump hands every frame e's stack sends to the peer's stack.
func (e *VethEnd) pump(ctx context.Context, link *channel.Endpoint) {
	for {
		pkt := link.ReadContext(ctx)
		if pkt == nil {
			return
		}
		view := pkt.ToView()
		pkt.DecRef()
		p := e.peer
		p.mu.Lock()
		to := p.link
		if p.st == nil {
			to = nil
		}
		p.mu.Unlock()
		if to != nil {
			in := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithView(view)})
			to.InjectInbound(0, in)
			in.DecRef()
		} else {
			view.Release()
		}
	}
}

// NewLoopback is a network namespace's first stack: lo alone (127.0.0.1/8, ::1).
func NewLoopback() (*Stack, error) { return New(nil, Config{}) }
