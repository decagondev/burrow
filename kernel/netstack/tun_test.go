package netstack

// tun_test.go - W41-S09: two stacks, each with a tap (or a tun), joined by
// a goroutine that reads every frame one device's stack sends and writes it
// to the other, as pasta does; TCP crosses. Close takes a device away.

import (
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
)

// twire gives the device d the address p and its subnet's route, and
// brings it up.
func twire(t *testing.T, s *Stack, d *Tap, p string) {
	t.Helper()
	pp := netip.MustParsePrefix(p)
	if err := s.addAddress(d.nic, pp); err != nil {
		t.Fatal(err)
	}
	m := pp.Masked()
	s.AddRoute(tcpip.Route{Destination: tcpip.AddressWithPrefix{Address: Addr(m.Addr()), PrefixLen: m.Bits()}.Subnet(), NIC: d.nic})
	if err := s.EnableNIC(d.nic); err != nil {
		t.Fatal(err)
	}
}

// relay copies from's frames to to until from ends.
func relay(from, to *Tap) {
	for {
		if f := from.Next(); f != nil {
			to.Deliver(f, 0)
			continue
		}
		ready, gone, ch := from.Ready()
		if gone {
			return
		}
		if !ready {
			<-ch
		}
	}
}

func testTap(t *testing.T, tap bool) {
	a, _ := NewLoopback()
	b, _ := NewLoopback()
	defer a.Close()
	defer b.Close()
	x, err := NewTap(a.Stack, "tap0", tap)
	if err != nil {
		t.Fatal(err)
	}
	y, err := NewTap(b.Stack, "tap0", tap)
	if err != nil {
		t.Fatal(err)
	}
	twire(t, a, x, "10.8.0.1/24")
	twire(t, b, y, "10.8.0.2/24")
	go relay(x, y)
	go relay(y, x)
	vecho(t, b, a, "10.8.0.2")
	x.Close()
	y.Close()
	if _, ok := a.NICInfo()[x.nic]; ok {
		t.Errorf("tap0 is still a's after Close")
	}
	if _, gone, _ := x.Ready(); !gone {
		t.Errorf("a closed device is not gone")
	}
}

func TestTap(t *testing.T) { testTap(t, true) }
func TestTun(t *testing.T) { testTap(t, false) }
