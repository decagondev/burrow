package netstack

// tunoffload_test.go - W56-S05: a packet of many TCP segments written with
// a vnet header arrives whole at an address of the stack and is cut for
// any other, each segment with right sums, numbers and flags; headers that
// lie are refused.

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

// bigTCP is a vnet header and a TCP packet of data, as wireguard-go writes
// one: the checksum field holds the pseudo header's sum.
func bigTCP(src, dst string, data []byte, size int) []byte {
	s, d := netip.MustParseAddr(src), netip.MustParseAddr(dst)
	l4 := header.IPv4MinimumSize
	if s.Is6() {
		l4 = header.IPv6MinimumSize
	}
	b := make([]byte, VnetHdrBytes+l4+minTCPHeader+len(data))
	b[0], b[1] = vnetNeedsCsum, vnetGSOTCPv4
	pkt := b[VnetHdrBytes:]
	if s.Is4() {
		ip := header.IPv4(pkt)
		ip.Encode(&header.IPv4Fields{TotalLength: uint16(len(pkt)), ID: 0xFFFF, TTL: 64, Protocol: 6, SrcAddr: Addr(s), DstAddr: Addr(d)})
		ip.SetChecksum(^ip.CalculateChecksum())
	} else {
		b[1] = vnetGSOTCPv6
		header.IPv6(pkt).Encode(&header.IPv6Fields{PayloadLength: uint16(len(pkt) - l4), TransportProtocol: 6, HopLimit: 64, SrcAddr: Addr(s), DstAddr: Addr(d)})
	}
	binary.LittleEndian.PutUint16(b[4:], uint16(size))
	binary.LittleEndian.PutUint16(b[6:], uint16(l4))
	binary.LittleEndian.PutUint16(b[8:], header.TCPChecksumOffset)
	tcp := header.TCP(pkt[l4:])
	tcp.Encode(&header.TCPFields{SrcPort: 1, DstPort: 2, SeqNum: 0xFFFFFF00, AckNum: 9, DataOffset: minTCPHeader,
		Flags: header.TCPFlagAck | header.TCPFlagPsh, WindowSize: 100})
	tcp.SetChecksum(header.PseudoHeaderChecksum(6, Addr(s), Addr(d), uint16(len(tcp))))
	copy(tcp[minTCPHeader:], data)
	return b
}

// checkTCP fails unless pkt's sums are right.
func checkTCP(t *testing.T, pkt []byte, v6 bool) header.TCP {
	t.Helper()
	var tcp header.TCP
	var src, dst tcpip.Address
	if v6 {
		ip := header.IPv6(pkt)
		if int(ip.PayloadLength()) != len(pkt)-header.IPv6MinimumSize {
			t.Fatalf("IPv6 length %d of %d", ip.PayloadLength(), len(pkt))
		}
		tcp, src, dst = header.TCP(ip.Payload()), ip.SourceAddress(), ip.DestinationAddress()
	} else {
		ip := header.IPv4(pkt)
		if int(ip.TotalLength()) != len(pkt) || !ip.IsChecksumValid() {
			t.Fatalf("IPv4 length %d of %d, sum valid %v", ip.TotalLength(), len(pkt), ip.IsChecksumValid())
		}
		tcp, src, dst = header.TCP(ip.Payload()), ip.SourceAddress(), ip.DestinationAddress()
	}
	data := tcp.Payload()
	if !tcp.IsChecksumValid(src, dst, checksum.Checksum(data, 0), uint16(len(data))) {
		t.Fatal("a wrong TCP checksum")
	}
	return tcp
}

func TestSplitTCP(t *testing.T) {
	data := make([]byte, 5000)
	for i := range data {
		data[i] = byte(i * 7)
	}
	for _, v6 := range []bool{false, true} {
		src, dst, l4 := "10.8.0.1", "10.9.0.1", header.IPv4MinimumSize
		if v6 {
			src, dst, l4 = "fd00::1", "fd01::1", header.IPv6MinimumSize
		}
		b := bigTCP(src, dst, data, 1360)
		parts, ok := splitTCP(b[VnetHdrBytes:], 0, l4, 1360)
		if !ok || len(parts) != 4 {
			t.Fatalf("v6 %v: %d segments, %v", v6, len(parts), ok)
		}
		var got []byte
		for i, p := range parts {
			tcp := checkTCP(t, p, v6)
			if want := uint32(0xFFFFFF00) + uint32(len(got)); tcp.SequenceNumber() != want {
				t.Errorf("segment %d: sequence %#x, want %#x", i, tcp.SequenceNumber(), want)
			}
			if psh := tcp.Flags()&header.TCPFlagPsh != 0; psh != (i == 3) || tcp.Flags()&header.TCPFlagAck == 0 {
				t.Errorf("segment %d: flags %v", i, tcp.Flags())
			}
			got = append(got, tcp.Payload()...)
		}
		if !bytes.Equal(got, data) {
			t.Error("the segments do not make the data")
		}
		finishChecksum(b[VnetHdrBytes+l4:], header.TCPChecksumOffset) // whole, as for a local address
		checkTCP(t, b[VnetHdrBytes:], v6)
	}
}

func TestDeliverOffloaded(t *testing.T) {
	s, _ := NewLoopback()
	defer s.Close()
	d, err := NewTap(s.Stack, "tun0", false)
	if err != nil {
		t.Fatal(err)
	}
	if d.Up() {
		t.Error("a new device is up")
	}
	twire(t, s, d, "10.8.0.2/24")
	if !d.Up() {
		t.Error("an enabled device is down")
	}
	// nobody listens there: each segment with a right sum is answered with a reset
	resets := func() uint64 { return s.Stats().TCP.ResetsSent.Value() }
	if !d.DeliverOffloaded(bigTCP("10.8.0.1", "10.8.0.2", make([]byte, 5000), 1360), 0) {
		t.Error("a packet for this stack was refused")
	}
	if resets() != 1 {
		t.Errorf("%d resets for a packet that came whole", resets())
	}
	for what, change := range map[string]func(b []byte){
		"a sum past the end":     func(b []byte) { b[7] = 0xFF },
		"segments of no bytes":   func(b []byte) { b[4], b[5] = 0, 0 },
		"UDP segments":           func(b []byte) { b[1] = 5 },
		"no checksum to finish":  func(b []byte) { b[0] = 0 },
		"a TCP header too early": func(b []byte) { b[6] = 4 },
	} {
		b := bigTCP("10.8.0.1", "10.8.0.2", make([]byte, 5000), 1360)
		change(b)
		if d.DeliverOffloaded(b, 0) {
			t.Errorf("%s was taken", what)
		}
	}
	for n := 0; n < 60; n++ { // cut short anywhere: refused or dropped, never a panic
		d.DeliverOffloaded(bigTCP("10.8.0.1", "10.9.0.2", nil, 1360)[:n%50], 0)
		b := bigTCP("fd00::1", "fd01::1", nil, 1360)
		d.DeliverOffloaded(b[:min(n+10, len(b))], 0)
	}
}
