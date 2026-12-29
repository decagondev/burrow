package proc_test

// rtnlnotify_test.go: rtnetlink's notifications (W42-S02): a socket bound
// with nl_groups hears a card join (link, address, two routes with the
// card's metric), its link go down (the link without IFF_RUNNING, its
// routes gone) and the card leave; a socket that joined the route group
// alone with NETLINK_ADD_MEMBERSHIP hears only routes.

import (
	"encoding/binary"
	"net/netip"
	"sync/atomic"
	"syscall"
	"testing"

	"burrow/kernel/netdev"
	"burrow/kernel/netstack"
)

// phone is a card on USB whose link a test sets; it sends nowhere.
type phone struct{ down atomic.Bool }

func (f *phone) MAC() netdev.MAC          { return netdev.MAC{2, 0, 0, 0, 0, 9} }
func (f *phone) MTU() int                 { return 1500 }
func (f *phone) LinkUp() bool             { return !f.down.Load() }
func (f *phone) Send([]byte) error        { return nil }
func (f *phone) SetReceiver(func([]byte)) {}
func (f *phone) Stats() netdev.Stats      { return netdev.Stats{} }
func (f *phone) Bus() string              { return "usb" }

func TestRtnetlinkHearsCards(t *testing.T) {
	r := newRig(t)
	st, err := netstack.New(nil, netstack.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	r.sys.SetNetwork(st.Stack)
	r.sys.SetCards(st)
	p := r.spawn()
	all := r.call(p, 41, afNetlink, 3, 0)
	routes := r.call(p, 41, afNetlink, 3, 0)
	if all < 0 || routes < 0 {
		t.Fatalf("socket = %d, %d", all, routes)
	}
	sa := make([]byte, 12)
	binary.LittleEndian.PutUint16(sa, afNetlink)
	binary.LittleEndian.PutUint32(sa[8:], 0x1|0x10|0x40) // RTMGRP_LINK|RTMGRP_IPV4_IFADDR|RTMGRP_IPV4_ROUTE
	r.put(p, scratch, sa)
	if n := r.call(p, 49, uint64(all), scratch, 12); n != 0 {
		t.Fatalf("bind = %d", n)
	}
	r.put(p, scratch, binary.LittleEndian.AppendUint32(nil, 7)) // RTNLGRP_IPV4_ROUTE
	if n := r.call(p, 54, uint64(routes), 270, 1, scratch, 4); n != 0 {
		t.Fatalf("NETLINK_ADD_MEMBERSHIP = %d", n)
	}
	heard := func(fd int64) (types []uint16, bodies [][]byte) {
		for {
			n := r.call(p, 45, uint64(fd), scratch+100, 8192, 0x40, 0, 0) // MSG_DONTWAIT
			if n == -int64(syscall.EAGAIN) {
				return
			}
			if n <= 0 {
				t.Fatalf("recv = %d", n)
			}
			ty, b := nlMessages(read(p, scratch+100, int(n)))
			types, bodies = append(types, ty...), append(bodies, b...)
		}
	}
	want := func(what string, got []uint16, w ...uint16) {
		t.Helper()
		if len(got) != len(w) {
			t.Fatalf("%s: heard %v, want %v", what, got, w)
		}
		for i := range w {
			if got[i] != w[i] {
				t.Fatalf("%s: heard %v, want %v", what, got, w)
			}
		}
	}

	card := &phone{}
	cfg := netstack.Config{Addr: netip.MustParsePrefix("10.0.3.15/24"), Gateway: netip.MustParseAddr("10.0.3.2")}
	if err := st.AddCard("eth1", card, cfg); err != nil {
		t.Fatal(err)
	}
	types, bodies := heard(all)
	want("joining", types, 16, 20, 24, 24) // RTM_NEWLINK, RTM_NEWADDR, RTM_NEWROUTE x2
	if flags := binary.LittleEndian.Uint32(bodies[0][8:]); flags&0x40 == 0 {
		t.Errorf("a card with a link is not IFF_RUNNING: %#x", flags)
	}
	def := rtAttrs(bodies[3], 12)
	if string(def[5]) != "\x0a\x00\x03\x02" || binary.LittleEndian.Uint32(def[6]) != netstack.MetricUSB {
		t.Errorf("default route: gateway % x, metric % x", def[5], def[6])
	}
	types, _ = heard(routes)
	want("the route group", types, 24, 24)

	card.down.Store(true)
	st.CheckLinks()
	types, bodies = heard(all)
	want("the link down", types, 16, 25, 25) // RTM_NEWLINK, RTM_DELROUTE x2
	if flags := binary.LittleEndian.Uint32(bodies[0][8:]); flags&0x40 != 0 || flags&1 == 0 {
		t.Errorf("a card without a link should be IFF_UP without IFF_RUNNING: %#x", flags)
	}
	heard(routes)

	if !st.RemoveCard("eth1", card) {
		t.Fatal("eth1 did not leave")
	}
	types, _ = heard(all)
	want("leaving", types, 21, 17) // RTM_DELADDR, RTM_DELLINK
	if types, _ = heard(routes); len(types) != 0 {
		t.Errorf("the route group heard %v of a card with no routes", types)
	}
}

// W56-S05: a link a program brings up is told to the namespace's listeners,
// once per change: wireguard-go starts its tunnel on it.
func TestRtnetlinkHearsALinkBroughtUp(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := r.call(p, 41, afNetlink, 3, 0)
	sa := make([]byte, 12)
	binary.LittleEndian.PutUint16(sa, afNetlink)
	binary.LittleEndian.PutUint32(sa[8:], 0x1) // RTMGRP_LINK
	r.put(p, scratch, sa)
	if n := r.call(p, 49, uint64(s), scratch, 12); n != 0 {
		t.Fatalf("bind = %d", n)
	}
	sock := uint64(r.call(p, 41, afInet, 2, 0))
	flags := func(up uint16) {
		b := make([]byte, 40)
		copy(b, "lo")
		binary.LittleEndian.PutUint16(b[16:], up)
		r.put(p, scratch, b)
		if e := r.call(p, 16, sock, 0x8914, scratch); e != 0 { // SIOCSIFFLAGS
			t.Fatalf("SIOCSIFFLAGS = %d", e)
		}
	}
	for _, up := range []uint16{0, 1} {
		flags(up)
		flags(up) // no change: nothing to tell
		n := r.call(p, 45, uint64(s), scratch+100, 8192, 0x40, 0, 0)
		if n < 32 {
			t.Fatalf("up %d: recv = %d, want the link", up, n)
		}
		m := read(p, scratch+100, int(n))
		if typ, f := binary.LittleEndian.Uint16(m[4:]), binary.LittleEndian.Uint32(m[24:]); typ != 16 || f&1 != uint32(up) || f>>6&1 != uint32(up) {
			t.Errorf("up %d: message %d, flags %#x", up, typ, f)
		}
		if n := r.call(p, 45, uint64(s), scratch+100, 8192, 0x40, 0, 0); n != -int64(syscall.EAGAIN) {
			t.Errorf("up %d: a second message (%d)", up, n)
		}
	}
}
