package netstack

// tunoffload.go - the 10-byte header /dev/net/tun puts before each packet
// with IFF_VNET_HDR (W56-S05), as virtio-net's. wireguard-go asks for it
// and writes many TCP segments of one connection as one packet of up to
// 64 KiB, its checksum left to be finished. For an address of this stack
// it is finished and handed over whole, which costs one pass; for any
// other it is cut into the segments it stands for. The stack's own packets
// are sent one by one with an empty header: Linux may do so too, and no
// reader needs more. Never trusts a length in the header.
// Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S05).

import (
	"encoding/binary"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

// VnetHdrBytes is the size of struct virtio_net_hdr.
const VnetHdrBytes = 10

const (
	vnetNeedsCsum = 1    // flags: the sum from csumStart on is to be finished
	vnetGSONone   = 0    // gsoType
	vnetGSOTCPv4  = 1    // TCP over IPv4, in segments of gsoSize
	vnetGSOTCPv6  = 4    // the same over IPv6
	vnetGSOECN    = 0x80 // beside it: congestion marks
	minTCPHeader  = header.TCPMinimumSize
)

// vnetHdr is a struct virtio_net_hdr; its hdr_len is only a hint.
type vnetHdr struct {
	flags, gsoType        byte
	gsoSize, start, field int
}

func parseVnetHdr(b []byte) vnetHdr {
	u := func(at int) int { return int(binary.LittleEndian.Uint16(b[at:])) }
	return vnetHdr{flags: b[0], gsoType: b[1], gsoSize: u(4), start: u(6), field: u(8)}
}

// DeliverOffloaded is Deliver for a packet after its vnet header; false for
// one that is not what its header says. It may change b.
func (t *Tap) DeliverOffloaded(b []byte, proto tcpip.NetworkProtocolNumber) bool {
	if len(b) < VnetHdrBytes {
		return false
	}
	h, pkt := parseVnetHdr(b), b[VnetHdrBytes:]
	if h.flags&vnetNeedsCsum != 0 {
		if h.start+h.field+2 > len(pkt) {
			return false
		}
		if h.gsoType == vnetGSONone || t.isLocal(pkt) {
			finishChecksum(pkt[h.start:], h.field)
		}
	}
	switch h.gsoType &^ vnetGSOECN {
	case vnetGSONone:
		return t.Deliver(pkt, proto)
	case vnetGSOTCPv4, vnetGSOTCPv6:
	default: // no UDP: TUNSETOFFLOAD refuses it
		return false
	}
	l3 := t.l3()
	if h.flags&vnetNeedsCsum == 0 || h.gsoSize == 0 || h.start < l3+header.IPv4MinimumSize || h.start+minTCPHeader > len(pkt) {
		return false
	}
	if t.isLocal(pkt) {
		return t.Deliver(pkt, proto)
	}
	segments, ok := splitTCP(pkt, l3, h.start, h.gsoSize)
	for _, s := range segments {
		ok = t.Deliver(s, proto) && ok
	}
	return ok
}

// l3 is where a packet's IP header starts.
func (t *Tap) l3() int {
	if t.TAP {
		return ethHdrLength
	}
	return 0
}

// isLocal says whether pkt is for an address of the device's stack.
func (t *Tap) isLocal(pkt []byte) bool {
	ip := pkt[min(t.l3(), len(pkt)):]
	switch header.IPVersion(ip) {
	case header.IPv4Version:
		return len(ip) >= header.IPv4MinimumSize &&
			t.st.CheckLocalAddress(0, header.IPv4ProtocolNumber, header.IPv4(ip).DestinationAddress()) != 0
	case header.IPv6Version:
		return len(ip) >= header.IPv6MinimumSize &&
			t.st.CheckLocalAddress(0, header.IPv6ProtocolNumber, header.IPv6(ip).DestinationAddress()) != 0
	}
	return false
}

// finishChecksum makes the sum at field of b, which holds the pseudo
// header's, that of all of b.
func finishChecksum(b []byte, field int) {
	checksum.Put(b[field:], ^checksum.Checksum(b, 0))
}

// splitTCP cuts a TCP packet, whose IP header is at l3 and TCP header at
// l4, into segments of size bytes, each with its own numbers and sums.
func splitTCP(pkt []byte, l3, l4, size int) ([][]byte, bool) {
	hdr := l4 + int(header.TCP(pkt[l4:]).DataOffset())
	if hdr < l4+minTCPHeader || hdr > len(pkt) {
		return nil, false
	}
	v4 := header.IPVersion(pkt[l3:]) == header.IPv4Version
	if v4 && l3+int(header.IPv4(pkt[l3:]).HeaderLength()) != l4 || !v4 && l4 < l3+header.IPv6MinimumSize {
		return nil, false
	}
	data, seq, flags := pkt[hdr:], header.TCP(pkt[l4:]).SequenceNumber(), header.TCP(pkt[l4:]).Flags()
	var out [][]byte
	for at := 0; at < len(data) || at == 0; at += size {
		end := min(at+size, len(data))
		s := append(append(make([]byte, 0, hdr+end-at), pkt[:hdr]...), data[at:end]...)
		var src, dst tcpip.Address
		if v4 {
			ip := header.IPv4(s[l3:])
			ip.SetTotalLength(uint16(len(s) - l3))
			ip.SetID(ip.ID() + uint16(at/size))
			ip.SetChecksum(0)
			ip.SetChecksum(^ip.CalculateChecksum())
			src, dst = ip.SourceAddress(), ip.DestinationAddress()
		} else {
			ip := header.IPv6(s[l3:])
			ip.SetPayloadLength(uint16(len(s) - l3 - header.IPv6MinimumSize))
			src, dst = ip.SourceAddress(), ip.DestinationAddress()
		}
		tcp := header.TCP(s[l4:])
		f := flags
		if end < len(data) { // only the last one ends or pushes
			f &^= header.TCPFlagFin | header.TCPFlagPsh
		}
		tcp.SetFlags(uint8(f))
		tcp.SetSequenceNumber(seq + uint32(at))
		tcp.SetChecksum(0)
		sum := header.PseudoHeaderChecksum(header.TCPProtocolNumber, src, dst, uint16(len(tcp)))
		tcp.SetChecksum(^checksum.Checksum(tcp, sum))
		out = append(out, s)
	}
	return out, true
}

// Up says whether the device is up.
func (t *Tap) Up() bool { return t.st.CheckNIC(t.nic) }
