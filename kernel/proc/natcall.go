package proc

// natcall.go - Burrow's call 0x4012 (W39-S07, <burrow/jail.h>): NAT for
// the caller's network namespace, CAP_NET_ADMIN's, until iptables' socket
// options are served: op 1 masquerades a subnet leaving by an interface,
// op 2 forwards a TCP port of the namespace's addresses to an address and
// port behind a bridge, op 3 removes a forward by its port, op 4 clears
// everything. The table is built whole each time (netstack.ApplyNAT).
// struct burrow_nat: u32 op, u32 prefix, u8 addr[4], char ifname[16],
// u16 port, u16 to_port, u8 to[4] (36 bytes).
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S07).

import (
	"encoding/binary"
	"net/netip"
	"syscall"

	"burrow/kernel/netstack"
)

const (
	sysBurrowNAT = 0x4012
	natBytes     = 36
	natMasq      = 1
	natForward   = 2
	natUnforward = 3
	natClear     = 4
)

func sysBurrowNATFn(p *Process, a [6]uint64) (int64, bool) {
	if c := p.Cred(); !c.capable(capNetAdmin) {
		return ok(-int64(syscall.EPERM))
	}
	var b [natBytes]byte
	if err := p.mem.CopyIn(a[0], b[:]); err != nil {
		return ok(-int64(syscall.EFAULT))
	}
	le := binary.LittleEndian
	op, bits := le.Uint32(b[0:]), int(le.Uint32(b[4:]))
	addr := netip.AddrFrom4([4]byte(b[8:12]))
	ifname := cstr(b[12:28])
	port, toPort := le.Uint16(b[28:]), le.Uint16(b[30:])
	to := netip.AddrFrom4([4]byte(b[32:36]))
	ns := p.netNS()
	st := ns.stack()
	if st == nil {
		return ok(-int64(syscall.ENODEV))
	}
	ns.mu.Lock()
	n := ns.nat
	switch op {
	case natMasq:
		pre, err := addr.Prefix(bits)
		if err != nil || ifname == "" {
			ns.mu.Unlock()
			return ok(-int64(syscall.EINVAL))
		}
		n.Masq = append(append([]netstack.Masquerade(nil), n.Masq...), netstack.Masquerade{Subnet: pre, Out: ifname})
	case natForward:
		if port == 0 || toPort == 0 {
			ns.mu.Unlock()
			return ok(-int64(syscall.EINVAL))
		}
		for _, f := range n.Forwards {
			if f.Port == port {
				ns.mu.Unlock()
				return ok(-int64(syscall.EADDRINUSE))
			}
		}
		n.Forwards = append(append([]netstack.Forward(nil), n.Forwards...), netstack.Forward{Port: port, To: to, ToPort: toPort})
	case natUnforward:
		var keep []netstack.Forward
		for _, f := range n.Forwards {
			if f.Port != port {
				keep = append(keep, f)
			}
		}
		n.Forwards = keep
	case natClear:
		n = netstack.NAT{}
	default:
		ns.mu.Unlock()
		return ok(-int64(syscall.EINVAL))
	}
	ns.nat = n
	ns.mu.Unlock()
	netstack.ApplyNAT(st, n)
	return ok(0)
}

func init() { table[sysBurrowNAT] = sysBurrowNATFn }
