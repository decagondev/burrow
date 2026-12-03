package netstack

// cards_test.go: several cards on one stack (W42-S02): a wired card and
// one on USB, each cabled to a router stack that answers for 192.0.2.1;
// the default route on the wired card, moved to the USB one when the
// cable is out and back when it is in, under pings; a card added and
// removed while traffic runs, every change heard in Linux's order; and
// net.conf's lines per card.

import (
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

var far = netip.MustParseAddr("192.0.2.1") // beyond both subnets: only a default route reaches it

// usbWire is a wire that says it is on USB.
type usbWire struct{ *wire }

func (usbWire) Bus() string { return "usb" }

// router is a stack at gw on the other end of w that also answers for far.
func router(t *testing.T, w *wire, gw string) {
	t.Helper()
	r, err := New(w, Config{Addr: netip.MustParsePrefix(gw)})
	if err != nil {
		t.Fatal(err)
	}
	pa := tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: tcpip.AddressWithPrefix{Address: Addr(far), PrefixLen: 32}}
	if err := r.AddProtocolAddress(EthNIC, pa, stack.AddressProperties{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
}

// recorder keeps every Change.
type recorder struct {
	mu sync.Mutex
	cs []Change
}

func (r *recorder) hear(c Change) { r.mu.Lock(); r.cs = append(r.cs, c); r.mu.Unlock() }

func (r *recorder) take() []Change {
	r.mu.Lock()
	defer r.mu.Unlock()
	cs := r.cs
	r.cs = nil
	return cs
}

func kinds(cs []Change) string {
	names := []string{"link", "-link", "addr", "-addr", "route", "-route"}
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(names[c.Kind] + ":" + c.Name + " ")
	}
	return strings.TrimSpace(b.String())
}

// twoCards is a stack with eth0 (wired, 10.0.2.15) and eth1 (on USB,
// 10.0.3.15), each with a router as its gateway.
func twoCards(t *testing.T) (s *Stack, wired, usb *wire, rec *recorder) {
	t.Helper()
	wired, r0 := cable()
	usb, r1 := cable()
	usb.mac[5], r1.mac[5] = 3, 4
	router(t, r0, "10.0.2.2/24")
	router(t, r1, "10.0.3.2/24")
	s, err := New(nil, Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	rec = &recorder{}
	s.Listen(rec.hear)
	if err := s.AddCard("eth1", usbWire{usb}, Config{Addr: netip.MustParsePrefix("10.0.3.15/24"), Gateway: netip.MustParseAddr("10.0.3.2")}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddCard("eth0", wired, Config{Addr: netip.MustParsePrefix("10.0.2.15/24"), Gateway: netip.MustParseAddr("10.0.2.2")}); err != nil {
		t.Fatal(err)
	}
	return s, wired, usb, rec
}

func routing(t *testing.T, s *Stack, want string) {
	t.Helper()
	if name, _, _, ok := s.Routing(); !ok || name != want {
		t.Fatalf("routing through %q (%v), want %s", name, ok, want)
	}
	def := 0
	for _, r := range s.GetRouteTable() {
		if r.Destination.Prefix() == 0 {
			def++
			if def == 1 && s.NICInfo()[r.NIC].Name != want {
				t.Fatalf("the first default route is %s's: %v", s.NICInfo()[r.NIC].Name, s.GetRouteTable())
			}
		}
	}
}

// pingThrough pings far and says which wire carried it.
func pingThrough(t *testing.T, s *Stack, wired, usb *wire) string {
	t.Helper()
	w0, u0 := wired.Stats().TxFrames, usb.Stats().TxFrames
	if _, err := s.Ping(far, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	switch {
	case wired.Stats().TxFrames > w0 && usb.Stats().TxFrames == u0:
		return "eth0"
	case usb.Stats().TxFrames > u0 && wired.Stats().TxFrames == w0:
		return "eth1"
	}
	return "both"
}

func TestWiredCardTakesTheRoute(t *testing.T) {
	s, wired, usb, rec := twoCards(t)
	routing(t, s, "eth0")
	if got := pingThrough(t, s, wired, usb); got != "eth0" {
		t.Fatalf("ping went through %s", got)
	}
	if m := s.Cards(); m[0].Metric != MetricWired || m[1].Metric != MetricUSB {
		t.Fatalf("metrics %+v", m)
	}
	rec.take()

	wired.down.Store(true) // the cable out
	s.CheckLinks()
	routing(t, s, "eth1")
	if got := pingThrough(t, s, wired, usb); got != "eth1" {
		t.Fatalf("with eth0's cable out the ping went through %s", got)
	}
	if got := kinds(rec.take()); got != "link:eth0 -route:eth0 -route:eth0" {
		t.Fatalf("heard %q", got)
	}

	wired.down.Store(false)
	s.CheckLinks()
	routing(t, s, "eth0")
	if got := pingThrough(t, s, wired, usb); got != "eth0" {
		t.Fatalf("with the cable back the ping went through %s", got)
	}
	if got := kinds(rec.take()); got != "link:eth0 route:eth0 route:eth0" {
		t.Fatalf("heard %q", got)
	}
}

func TestCardsComeAndGoUnderTraffic(t *testing.T) {
	s, wired, usb, rec := twoCards(t)
	if got := kinds(rec.take()); got != "link:eth1 addr:eth1 route:eth1 route:eth1 link:eth0 addr:eth0 route:eth0 route:eth0" {
		t.Fatalf("joining heard %q", got)
	}
	if !s.RemoveCard("eth1", usbWire{usb}) {
		t.Fatal("eth1 did not leave")
	}
	if got := kinds(rec.take()); got != "-route:eth1 -route:eth1 -addr:eth1 -link:eth1" {
		t.Fatalf("heard %q", got)
	}
	stop := make(chan struct{})
	failed := make(chan error, 1)
	go func() { // traffic on eth0 all along
		for {
			select {
			case <-stop:
				failed <- nil
				return
			default:
			}
			if _, err := s.Ping(far, 2*time.Second); err != nil {
				failed <- err
				return
			}
		}
	}()
	for i := 0; i < 5; i++ {
		other, r := cable()
		other.mac[5], r.mac[5] = byte(10+2*i), byte(11+2*i)
		router(t, r, "10.0.4.2/24")
		dev := usbWire{other}
		if err := s.AddCard("eth1", dev, Config{Addr: netip.MustParsePrefix("10.0.4.15/24"), Gateway: netip.MustParseAddr("10.0.4.2")}); err != nil {
			t.Fatal(err)
		}
		routing(t, s, "eth0")
		if _, err := s.Ping(netip.MustParseAddr("10.0.4.2"), 2*time.Second); err != nil {
			t.Fatalf("the new eth1's own subnet: %v", err)
		}
		if s.RemoveCard("eth1", usbWire{usb}) {
			t.Fatal("another card's leaving took the new eth1")
		}
		if !s.RemoveCard("eth1", dev) {
			t.Fatal("eth1 did not leave")
		}
	}
	close(stop)
	if err := <-failed; err != nil {
		t.Fatalf("traffic on eth0: %v", err)
	}
	if n := len(s.Cards()); n != 1 || wired.Stats().TxFrames == 0 {
		t.Fatalf("%d cards left", n)
	}
	routing(t, s, "eth0")
}

func TestShowEveryCard(t *testing.T) {
	s, _, _, _ := twoCards(t)
	var out strings.Builder
	s.Show(&out)
	for _, want := range []string{"route 0.0.0.0/0 via 10.0.2.2 dev eth0 metric 100", "route 0.0.0.0/0 via 10.0.3.2 dev eth1 metric 200",
		"(eth0, link up, metric 100)", "(eth1, link up, metric 200, usb)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("Show has no %q:\n%s", want, out.String())
		}
	}
}

func TestParseConfigsPerCard(t *testing.T) {
	cs, err := ParseConfigs(strings.NewReader("address 10.0.2.15/24\ngateway 10.0.2.2\neth1 dhcp\neth1 metric 50\neth2 address 10.0.5.15/24 # fixed\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c := cs["eth0"]; c.Addr.String() != "10.0.2.15/24" || c.DHCP {
		t.Errorf("eth0 %+v", c)
	}
	if c := cs["eth1"]; !c.DHCP || c.Metric != 50 || c.Addr.IsValid() {
		t.Errorf("eth1 %+v", c)
	}
	if c := cs["eth2"]; c.Addr.String() != "10.0.5.15/24" {
		t.Errorf("eth2 %+v", c)
	}
	for _, bad := range []string{"eth1 static\n", "eth1 address 10.0.3.15\n", "eth1 metric 0\n", "eth1 gateway 10.0.3.2\n", "eth1 address 1 2\n"} {
		if _, err := ParseConfigs(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
