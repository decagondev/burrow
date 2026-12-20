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
	// master is the bridge this end is a port of (W39-S07, bridge.go): its
	// peer's frames go there instead of to a stack
	master func(frame []byte)
	bridge *Bridge // W41-S07: the bridge master is, released when the pair ends
}

// Master is the bridge e is a port of, nil for none (W41-S07).
func (e *VethEnd) Master() *Bridge {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.bridge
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

// Delete ends the pair: both ends leave their stacks and bridges.
func (e *VethEnd) Delete() {
	for _, x := range []*VethEnd{e, e.peer} {
		if b := x.Master(); b != nil {
			b.Release(x)
		}
		x.mu.Lock()
		x.dead = true
		x.mu.Unlock()
		x.Detach()
	}
}

// pump hands every frame e's stack sends to the peer.
func (e *VethEnd) pump(ctx context.Context, link *channel.Endpoint) {
	for {
		pkt := link.ReadContext(ctx)
		if pkt == nil {
			return
		}
		view := pkt.ToView()
		pkt.DecRef()
		frame := append([]byte(nil), view.AsSlice()...)
		view.Release()
		if e.Master() != nil { // a port's own stack sends nothing through it (W41-S07)
			continue
		}
		e.Send(frame) // to the peer's stack, or the bridge its peer is a port of
	}
}

// NewLoopback is a network namespace's first stack: lo alone, down and
// without addresses, as Linux makes a new namespace's (BUG-0228); LoUp
// gives it 127.0.0.1/8 and ::1 when it is brought up.
func NewLoopback() (*Stack, error) {
	s, err := New(nil, Config{})
	if err != nil {
		return nil, err
	}
	for _, a := range loopbackAddrs {
		s.RemoveAddress(LoopbackNIC, Addr(a.Addr()))
	}
	if err := s.DisableNIC(LoopbackNIC); err != nil {
		return nil, fmt.Errorf("lo down: %v", err)
	}
	return s, nil
}
