package proc

// procnettab.go - /proc/net's socket tables and device counters (W48-S05:
// .NET's IPGlobalProperties and interface statistics read them, as
// netstat and ss -a do): tcp, tcp6, udp and udp6 list the namespace's
// registered endpoints (bound, listening or connected) in Linux's
// tcp4_seq_show / udp4_seq_printf layout, addresses as Linux prints them
// (each 32-bit word of the address in memory order, as hex); dev is one
// line per interface with gVisor's packet and byte counters. Columns
// Burrow does not keep (queues, timers, owner, inode) are 0. Never lists
// another namespace's sockets. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

const udpEstablished = 0x01

// netEndpoint is what a table line needs of one endpoint.
type netEndpoint struct {
	id    stack.TransportEndpointID
	state int
}

// netEndpoints is st's registered endpoints of one network and transport
// protocol, each once, ordered by local port then remote.
func netEndpoints(st *stack.Stack, netProto tcpip.NetworkProtocolNumber, trans tcpip.TransportProtocolNumber) []netEndpoint {
	type infoer interface {
		Info() tcpip.EndpointInfo
		State() uint32
	}
	seen := map[stack.TransportEndpoint]bool{}
	var out []netEndpoint
	for _, e := range st.RegisteredEndpoints() {
		ie, isInfo := e.(infoer)
		if seen[e] || !isInfo {
			continue
		}
		seen[e] = true
		info, isTEI := ie.Info().(*stack.TransportEndpointInfo)
		if !isTEI || info.NetProto != netProto || info.TransProto != trans {
			continue
		}
		out = append(out, netEndpoint{id: info.ID, state: linuxState(trans, ie.State())})
	}
	slices.SortFunc(out, func(a, b netEndpoint) int {
		if a.id.LocalPort != b.id.LocalPort {
			return int(a.id.LocalPort) - int(b.id.LocalPort)
		}
		return int(a.id.RemotePort) - int(b.id.RemotePort)
	})
	return out
}

// linuxState is an endpoint's state as Linux's TCP_* numbers (UDP: 1
// connected, else 7, as Linux's udp sockets show them).
func linuxState(trans tcpip.TransportProtocolNumber, s uint32) int {
	if trans != header.TCPProtocolNumber {
		if transport.DatagramEndpointState(s) == transport.DatagramEndpointStateConnected {
			return udpEstablished
		}
		return linuxTCPClose
	}
	return int(linuxTCPState(tcp.EndpointState(s))) // tcpinfo.go
}

// procAddr is an address as Linux's tables print it, size bytes long.
func procAddr(a tcpip.Address, size int) string {
	b := make([]byte, size)
	copy(b, a.AsSlice())
	var s strings.Builder
	for i := 0; i < size; i += 4 {
		fmt.Fprintf(&s, "%08X", binary.LittleEndian.Uint32(b[i:]))
	}
	return s.String()
}

// socketTable is tcp's, tcp6's, udp's or udp6's text.
func socketTable(st *stack.Stack, name string) string {
	netProto, size := header.IPv4ProtocolNumber, 4
	if strings.HasSuffix(name, "6") {
		netProto, size = header.IPv6ProtocolNumber, 16
	}
	trans, isUDP := header.TCPProtocolNumber, strings.HasPrefix(name, "udp")
	if isUDP {
		trans = header.UDPProtocolNumber
	}
	var b strings.Builder
	b.WriteString(tableHeader(isUDP, size))
	for i, e := range netEndpoints(st, netProto, trans) {
		sl := fmt.Sprintf("%4d", i)
		if isUDP { // udp4_seq_show and __ip6_dgram_sock_seq_show: %5d
			sl = fmt.Sprintf("%5d", i)
		}
		fmt.Fprintf(&b, "%s: %s:%04X %s:%04X %02X 00000000:00000000 00:00000000 00000000 %5d %8d %d",
			sl, procAddr(e.id.LocalAddress, size), e.id.LocalPort, procAddr(e.id.RemoteAddress, size), e.id.RemotePort, e.state, 0, 0, 0)
		if isUDP {
			b.WriteString(" 2 0000000000000000 0\n")
		} else {
			b.WriteString(" 1 0000000000000000 100 0 0 10 0\n")
		}
	}
	return b.String()
}

func tableHeader(isUDP bool, size int) string {
	cols := "st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode"
	if isUDP {
		cols += " ref pointer drops"
	}
	switch {
	case size == 16:
		return "  sl  local_address                         remote_address                        " + cols + "\n"
	case isUDP:
		return fmt.Sprintf("%-127s\n", "   sl  local_address rem_address   "+cols)
	}
	return fmt.Sprintf("%-149s\n", "  sl  local_address rem_address   "+cols)
}

// netDev is /proc/net/dev's text, one line per interface by index.
func netDev(st *stack.Stack) string {
	var b strings.Builder
	b.WriteString("Inter-|   Receive                                                |  Transmit\n")
	b.WriteString(" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n")
	infos := st.NICInfo()
	ids := make([]tcpip.NICID, 0, len(infos))
	for id := range infos {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		n := infos[id]
		rx, tx := n.Stats.Rx, n.Stats.Tx
		fmt.Fprintf(&b, "%6s:%8d %7d %4d %4d %4d %5d %10d %9d %8d %7d %4d %4d %4d %5d %7d %10d\n",
			n.Name, rx.Bytes.Value(), rx.Packets.Value(), 0, 0, 0, 0, 0, 0,
			tx.Bytes.Value(), tx.Packets.Value(), 0, 0, 0, 0, 0, 0)
	}
	return b.String()
}

// procNetTable is one of the files above by name.
func procNetTable(st *stack.Stack, name string) string {
	if name == "dev" {
		return netDev(st)
	}
	return socketTable(st, name)
}
