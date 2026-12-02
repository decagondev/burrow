package proc

// tcpinfo.go - getsockopt(TCP_INFO) (W41-S09): Linux's struct tcp_info up
// to tcpi_total_retrans, the 104 bytes every kernel since 2.6 gives, from
// what gVisor's endpoint reports (state, RTO, RTT and its variation, the
// congestion window and threshold, the send MSS); the rest is zero. pasta
// asks it of every connection it carries, and reads the newer fields
// (bytes acked, send window, minimum RTT) only when the length says they
// are there. Never claims a field gVisor does not report.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S09).

import (
	"encoding/binary"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

const (
	tcpInfo      = 11  // TCP_INFO
	tcpInfoBytes = 104 // up to tcpi_total_retrans

	linuxTCPClose   = 7
	linuxTCPSynSent = 2
)

// tcpInfoOption is s's struct tcp_info.
func (s *inetSock) tcpInfoOption() []byte {
	var ti tcpip.TCPInfoOption
	b := make([]byte, tcpInfoBytes)
	if err := s.ep.GetSockOpt(&ti); err != nil {
		b[0] = linuxTCPClose
		return b
	}
	le := binary.LittleEndian
	b[0] = linuxTCPState(tcp.EndpointState(ti.State))
	b[1] = byte(ti.CcState) // tcpi_ca_state: gVisor's Open, Recovery and Loss are Linux's numbers
	us := func(d time.Duration) uint32 { return uint32(d / time.Microsecond) }
	le.PutUint32(b[8:], us(ti.RTO))     // tcpi_rto
	le.PutUint32(b[16:], ti.SndMss)     // tcpi_snd_mss
	le.PutUint32(b[20:], ti.SndMss)     // tcpi_rcv_mss: the same, as gVisor reports one
	le.PutUint32(b[68:], us(ti.RTT))    // tcpi_rtt
	le.PutUint32(b[72:], us(ti.RTTVar)) // tcpi_rttvar
	le.PutUint32(b[76:], ti.SndSsthresh)
	le.PutUint32(b[80:], ti.SndCwnd)
	le.PutUint32(b[84:], ti.SndMss) // tcpi_advmss
	return b
}

// linuxTCPState is Linux's number for an endpoint state: gVisor's TCP
// states are Linux's, its own (not connected yet, bound, failed) are
// TCP_CLOSE, and a connect whose SYN is not out yet is TCP_SYN_SENT.
func linuxTCPState(st tcp.EndpointState) byte {
	switch {
	case st == tcp.StateConnecting:
		return linuxTCPSynSent
	case st >= tcp.StateEstablished && st <= tcp.StateClosing:
		return byte(st)
	}
	return linuxTCPClose
}
