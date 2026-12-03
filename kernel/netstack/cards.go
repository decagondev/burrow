package netstack

// cards.go - network cards joined to the stack while it runs (W42-S02):
// each card a driver registers (eth0, a phone's eth1, ...) is a NIC of
// its own with the address it was given (fixed in net.conf, or a DHCP
// lease), joined through a channel endpoint and two pumps as eth0 was
// since W17-S02: the card's receiver injects every frame, and a goroutine
// hands every outgoing one to the card. A card leaves when its driver
// says it is gone; its routes, address and NIC go, in Linux's order, each
// told to the listeners (rtnetlink's groups). Which routes the cards get
// is routes.go's. Never touches a card's registers. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S02).

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"time"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/link/ethernet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"burrow/kernel/netdev"
)

const (
	ethHeader  = 14
	queueDepth = 256 // outgoing packets waiting for the card
	busyWait   = 200 * time.Microsecond
)

// ChangeKind says what a Change is: Linux's RTM_NEWLINK, RTM_DELLINK,
// RTM_NEWADDR, RTM_DELADDR, RTM_NEWROUTE, RTM_DELROUTE.
type ChangeKind int

const (
	LinkNew ChangeKind = iota // a card joined, or its link went up or down
	LinkGone
	AddrNew
	AddrGone
	RouteNew
	RouteGone
)

// Change is one thing the cards changed in the stack.
type Change struct {
	Kind   ChangeKind
	Name   string
	NIC    tcpip.NICID
	Addr   netip.Prefix // AddrNew, AddrGone
	Route  tcpip.Route  // RouteNew, RouteGone
	Metric int          // RouteNew, RouteGone
}

// card is one joined card.
type card struct {
	name   string
	dev    netdev.Device
	nic    tcpip.NICID
	link   *channel.Endpoint
	ctx    context.Context // ended when the card leaves
	stop   context.CancelFunc
	cfg    Config // the address in use (none: Addr not valid)
	metric int
	up     bool // the link as last seen
	lease  leaseState
}

// CardInfo is what Cards reports of one card.
type CardInfo struct {
	Name   string
	NIC    tcpip.NICID
	Dev    netdev.Device
	Config Config
	Metric int
	LinkUp bool
	Lease  *Lease // nil: no DHCP lease
}

// AddCard joins dev to the stack as name with cfg's address (none when
// cfg.Addr is not valid), its routes chosen at once.
func (s *Stack) AddCard(name string, dev netdev.Device, cfg Config) error {
	s.mu.Lock()
	if _, dup := s.cards[name]; dup {
		s.mu.Unlock()
		return fmt.Errorf("%s: already joined", name)
	}
	mac := dev.MAC()
	c := &card{name: name, dev: dev, nic: FreeNIC(s.Stack), cfg: cfg, metric: metricOf(dev, cfg), up: dev.LinkUp()}
	c.link = channel.New(queueDepth, uint32(dev.MTU()+ethHeader), tcpip.LinkAddress(mac[:]))
	if err := s.CreateNICWithOptions(c.nic, ethernet.New(c.link), stack.NICOptions{Name: name}); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("%s: %v", name, err)
	}
	if cfg.Addr.IsValid() {
		if err := s.addAddress(c.nic, cfg.Addr); err != nil {
			s.RemoveNIC(c.nic)
			s.mu.Unlock()
			return fmt.Errorf("%s: %v", name, err)
		}
	}
	c.ctx, c.stop = context.WithCancel(s.done)
	s.cards[name] = c
	s.mu.Unlock()
	dev.SetReceiver(c.inbound)
	go c.outbound()
	s.tell(Change{Kind: LinkNew, Name: name, NIC: c.nic})
	if cfg.Addr.IsValid() {
		s.tell(Change{Kind: AddrNew, Name: name, NIC: c.nic, Addr: cfg.Addr})
	}
	s.reroute()
	return nil
}

// RemoveCard takes the card dev joined as name out of the stack (false:
// no such card, or name is another card's now).
func (s *Stack) RemoveCard(name string, dev netdev.Device) bool {
	s.mu.Lock()
	c := s.cards[name]
	if c == nil || c.dev != dev {
		s.mu.Unlock()
		return false
	}
	delete(s.cards, name)
	s.mu.Unlock()
	c.leave()
	s.reroute() // its routes first, as Linux's
	if c.cfg.Addr.IsValid() {
		s.tell(Change{Kind: AddrGone, Name: name, NIC: c.nic, Addr: c.cfg.Addr})
	}
	s.RemoveNIC(c.nic)
	s.tell(Change{Kind: LinkGone, Name: name, NIC: c.nic})
	return true
}

// leave stops the card's pumps and lease.
func (c *card) leave() {
	c.dev.SetReceiver(nil)
	c.stop()
}

// Cards reports every joined card, by name.
func (s *Stack) Cards() []CardInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CardInfo, 0, len(s.cards))
	for _, c := range s.cards {
		ci := CardInfo{Name: c.name, NIC: c.nic, Dev: c.dev, Config: c.cfg, Metric: c.metric, LinkUp: c.up}
		if l, _, ok := c.lease.get(); ok {
			ci.Lease = &l
		}
		out = append(out, ci)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// CardLink says whether the card name has a link (ok false: no such card).
func (s *Stack) CardLink(name string) (up, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.cards[name]; c != nil {
		return c.up, true
	}
	return false, false
}

// Listen adds f to what hears every Change, on the goroutine that made it.
func (s *Stack) Listen(f func(Change)) {
	s.mu.Lock()
	s.listeners = append(s.listeners, f)
	s.mu.Unlock()
}

func (s *Stack) tell(c Change) {
	s.mu.Lock()
	ls := s.listeners
	s.mu.Unlock()
	for _, f := range ls {
		f(c)
	}
}

// CheckLinks notes each card's link now; a change is told and moves the
// routes (WatchLinks calls it; host tests call it themselves).
func (s *Stack) CheckLinks() {
	var changed []Change
	s.mu.Lock()
	for _, c := range s.cards {
		if up := c.dev.LinkUp(); up != c.up {
			c.up = up
			changed = append(changed, Change{Kind: LinkNew, Name: c.name, NIC: c.nic})
		}
	}
	s.mu.Unlock()
	for _, c := range changed {
		s.tell(c)
	}
	if len(changed) > 0 {
		s.reroute()
	}
}

// WatchLinks checks the cards' links every period until Close.
func (s *Stack) WatchLinks(period time.Duration) {
	go func() {
		t := time.NewTicker(period)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.CheckLinks()
			case <-s.done.Done():
				return
			}
		}
	}()
}

// inbound runs on the driver's interrupt goroutine: the frame becomes a
// packet for the ethernet endpoint, which reads its header.
func (c *card) inbound(frame []byte) {
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(frame)})
	c.link.InjectInbound(0, pkt)
	pkt.DecRef()
}

// outbound hands every packet the stack sends to the card, waiting while
// the card's ring is full, until the card leaves.
func (c *card) outbound() {
	for {
		pkt := c.link.ReadContext(c.ctx)
		if pkt == nil {
			return
		}
		view := pkt.ToView()
		frame := view.AsSlice()
		for c.dev.Send(frame) == netdev.ErrBusy && c.ctx.Err() == nil {
			time.Sleep(busyWait)
		}
		view.Release()
		pkt.DecRef()
	}
}
