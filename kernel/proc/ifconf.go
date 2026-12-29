package proc

// ifconf.go - the interface ioctls net-tools and Java's NetworkInterface
// use (W45-S04): SIOCGIFCONF (an ifreq per IPv4 address, in index order;
// with no buffer, the bytes it needs), and for one interface by name
// SIOCGIFADDR, SIOCGIFNETMASK and SIOCGIFBRDADDR (its first IPv4 address),
// SIOCGIFMTU and SIOCGIFHWADDR, on any socket, in the caller's network
// namespace, as Linux answers them. OpenJDK's java/net tests listed the
// interfaces this way and failed on ENOTTY. The one change made here is
// SIOCSIFMTU (W56-S05: wireguard-go sets its device's), as rtnetlink's
// IFLA_MTU does it and with the same right.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S04); POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"slices"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

const (
	siocgifconf    = 0x8912
	siocgifaddr    = 0x8915
	siocgifbrdaddr = 0x8919
	siocgifnetmask = 0x891b
	siocgifmtu     = 0x8921
	siocsifmtu     = 0x8922
	siocgifhwaddr  = 0x8927

	ifconfBytes     = 16 // struct ifconf: int ifc_len, a pointer
	sockaddrInBytes = 16
)

// isIfAddrIoctl says whether req is one of this file's.
func isIfAddrIoctl(req uint64) bool {
	switch req {
	case siocgifconf, siocgifaddr, siocgifbrdaddr, siocgifnetmask, siocgifmtu, siocsifmtu, siocgifhwaddr:
		return true
	}
	return false
}

// ifAddr4 is one IPv4 address of an interface.
type ifAddr4 struct {
	name   string
	ip     [4]byte
	prefix int
}

// ipv4Addrs is every interface's IPv4 addresses, in index order.
func ipv4Addrs(st *stack.Stack) []ifAddr4 {
	infos := st.NICInfo()
	ids := make([]tcpip.NICID, 0, len(infos))
	for id := range infos {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var out []ifAddr4
	for _, id := range ids {
		for _, pa := range infos[id].ProtocolAddresses {
			if a := pa.AddressWithPrefix; a.Address.Len() == 4 {
				out = append(out, ifAddr4{name: infos[id].Name, ip: a.Address.As4(), prefix: a.PrefixLen})
			}
		}
	}
	return out
}

// sockaddrIn is a struct sockaddr_in for ip.
func sockaddrIn(ip [4]byte) []byte {
	b := make([]byte, sockaddrInBytes)
	binary.LittleEndian.PutUint16(b, afInet)
	copy(b[4:8], ip[:])
	return b
}

// maskOf is the netmask of a prefix length.
func maskOf(prefix int) [4]byte {
	var m [4]byte
	binary.BigEndian.PutUint32(m[:], ^uint32(0)<<(32-prefix))
	if prefix == 0 {
		m = [4]byte{}
	}
	return m
}

// ifConf answers SIOCGIFCONF: struct ifconf at arg.
func (p *Process) ifConf(st *stack.Stack, arg uint64) int64 {
	var ifc [ifconfBytes]byte
	if err := p.mem.CopyIn(arg, ifc[:]); err != nil {
		return -int64(syscall.EFAULT)
	}
	room := int(int32(binary.LittleEndian.Uint32(ifc[:4])))
	buf := binary.LittleEndian.Uint64(ifc[8:])
	addrs := ipv4Addrs(st)
	var out []byte
	if buf != 0 {
		for _, a := range addrs {
			if len(out)+ifreqBytes > room {
				break
			}
			r := make([]byte, ifreqBytes)
			copy(r[:ifNameBytes-1], a.name)
			copy(r[ifNameBytes:], sockaddrIn(a.ip))
			out = append(out, r...)
		}
		if err := p.mem.CopyOut(buf, out); err != nil {
			return -int64(syscall.EFAULT)
		}
	}
	n := len(out)
	if buf == 0 { // the size the whole list needs
		n = len(addrs) * ifreqBytes
	}
	return errno(p.mem.CopyOut(arg, binary.LittleEndian.AppendUint32(nil, uint32(n))))
}

// ifAddrIoctl answers this file's requests other than SIOCGIFCONF for
// interface name: the union of the struct ifreq at arg.
func (p *Process) ifAddrIoctl(st *stack.Stack, req uint64, name string, arg uint64) int64 {
	nic, ok := nicNamed(st, name, 0)
	if !ok {
		return -int64(syscall.ENODEV)
	}
	info := st.NICInfo()[nic]
	var u []byte
	switch req {
	case siocsifmtu:
		if c := p.Cred(); !c.nsCapable(p.netNS().owner, capNetAdmin) {
			return -int64(syscall.EPERM)
		}
		mtu := make([]byte, 4)
		if err := p.mem.CopyIn(arg+ifNameBytes, mtu); err != nil {
			return -int64(syscall.EFAULT)
		}
		return -int64(p.sys.changeLink(p.netNS(), nic, func() syscall.Errno {
			return setLinkAttrs(st, nic, map[uint16][]byte{iflaMtu: mtu})
		}))
	case siocgifmtu:
		u = binary.LittleEndian.AppendUint32(nil, info.MTU)
	case siocgifhwaddr:
		u = make([]byte, sockaddrInBytes)
		binary.LittleEndian.PutUint16(u, arphrdEther)
		if info.Flags.Loopback {
			binary.LittleEndian.PutUint16(u, arphrdLoopback)
		}
		copy(u[2:8], info.LinkAddress)
	default:
		i := slices.IndexFunc(ipv4Addrs(st), func(a ifAddr4) bool { return a.name == name })
		if i < 0 {
			return -int64(syscall.EADDRNOTAVAIL)
		}
		a := ipv4Addrs(st)[i]
		switch req {
		case siocgifaddr:
			u = sockaddrIn(a.ip)
		case siocgifnetmask:
			u = sockaddrIn(maskOf(a.prefix))
		case siocgifbrdaddr:
			m := maskOf(a.prefix)
			var b [4]byte
			for k := range b {
				b[k] = a.ip[k] | ^m[k]
			}
			if info.Flags.Loopback {
				b = [4]byte{}
			}
			u = sockaddrIn(b)
		}
	}
	return errno(p.mem.CopyOut(arg+ifNameBytes, u))
}
