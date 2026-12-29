package proc

// netlinkset.go - rtnetlink's changes (W39-S06), CAP_NET_ADMIN's, in the
// caller's network namespace: RTM_NEWLINK makes a veth pair (IFLA_INFO_KIND
// "veth", the peer's name from VETH_INFO_PEER, else the next free vethN),
// moves an end to another namespace (IFLA_NET_NS_PID, IFLA_NET_NS_FD) and
// brings a link up or down (ifi_change's IFF_UP), as RTM_SETLINK does;
// RTM_DELLINK deletes a pair; RTM_NEWADDR and RTM_DELADDR add and remove an
// address (with its subnet's route, as Linux's prefix route); RTM_NEWROUTE
// and RTM_DELROUTE a route (RTA_DST, RTA_GATEWAY, RTA_OIF), more specific
// ones first. Also SIOCGIFFLAGS and SIOCSIFFLAGS (busybox's ip link set up).
// Only veth links can be made, moved or deleted. Docs: WAVE-39-jails.md (S06).

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"syscall"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

const (
	rtmDellink, rtmSetlink, rtmDeladdr = 17, 19, 21
	rtmNewroute, rtmDelroute           = 24, 25
	iflaLinkinfo, iflaNetNsPid         = 18, 19
	iflaNetNsFd                        = 28
	iflaInfoKind, iflaInfoData         = 1, 2
	iflaMaster                         = 10
	vethInfoPeer                       = 1
	rtaDst, rtaOif, rtaGateway         = 1, 4, 5
	ifinfoBytes, ifaddrBytes, rtmBytes = 16, 8, 12
	capNetAdmin                        = 12
	siocgifflags, siocsifflags         = 0x8913, 0x8914
	siocgiftxqlen                      = 0x8942
)

// attrs splits rtattrs into type -> data (the last of a type wins).
func attrs(b []byte) map[uint16][]byte {
	out := map[uint16][]byte{}
	le := binary.LittleEndian
	for len(b) >= 4 {
		l, typ := int(le.Uint16(b)), le.Uint16(b[2:])&0x3fff
		if l < 4 || l > len(b) {
			break
		}
		out[typ] = b[4:l]
		b = b[min((l+3)&^3, len(b)):]
	}
	return out
}

func cstr(b []byte) string {
	if i := slices.Index(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// nicNamed is the NIC of st named name, or by index.
func nicNamed(st *stack.Stack, name string, index int32) (tcpip.NICID, bool) {
	for id, info := range st.NICInfo() {
		if (index > 0 && int32(id) == index) || (index <= 0 && name != "" && info.Name == name) {
			return id, true
		}
	}
	return 0, false
}

// change applies one rtnetlink request of type typ; its errno (0: done).
func (s *netlinkSock) change(typ, flags uint16, body []byte) syscall.Errno {
	if c := s.p.Cred(); !c.nsCapable(s.ns.owner, capNetAdmin) { // W41-S08: in the namespace's owner
		return syscall.EPERM
	}
	ns := s.ns // W41-S07: the socket's namespace, not its maker's now
	st := ns.stack()
	if st == nil {
		return syscall.ENODEV
	}
	switch typ {
	case rtmNewlink, rtmSetlink, rtmDellink:
		if len(body) < ifinfoBytes {
			return syscall.EINVAL
		}
		return s.link(ns, st, typ, flags, body)
	case rtmNewaddr, rtmDeladdr:
		return s.addr(st, typ, body)
	case rtmNewroute, rtmDelroute:
		return s.route(st, typ, body)
	}
	return syscall.EOPNOTSUPP
}

func (s *netlinkSock) link(ns *netNS, st *stack.Stack, typ, reqFlags uint16, body []byte) syscall.Errno {
	le := binary.LittleEndian
	index, flags, chg := int32(le.Uint32(body[4:])), le.Uint32(body[8:]), le.Uint32(body[12:])
	a := attrs(body[ifinfoBytes:])
	name := cstr(a[iflaIfname])
	nic, found := nicNamed(st, name, index)
	switch {
	case typ == rtmNewlink && found && reqFlags&nlmFExcl != 0: // W41-S07
		return syscall.EEXIST
	case typ == rtmNewlink && !found:
		return s.newLink(ns, st, name, a)
	}
	if !found {
		return syscall.ENODEV
	}
	ns.mu.Lock()
	end := ns.veths[st.NICInfo()[nic].Name]
	br := ns.bridges[st.NICInfo()[nic].Name]
	ns.mu.Unlock()
	if typ == rtmDellink && br != nil { // W39-S07
		ns.mu.Lock()
		delete(ns.bridges, br.Name)
		ns.mu.Unlock()
		br.Delete()
		return 0
	}
	if m, ok := a[iflaMaster]; ok && len(m) >= 4 { // W39-S07: enslave end to a bridge
		return s.enslave(ns, st, end, int32(le.Uint32(m)))
	}
	if typ == rtmDellink {
		if end == nil {
			return syscall.EOPNOTSUPP
		}
		s.sys.dropVeth(end)
		s.sys.dropVeth(end.Peer())
		end.Delete()
		return 0
	}
	if pid, ok := a[iflaNetNsPid]; ok && len(pid) >= 4 {
		return s.moveVeth(ns, end, s.nsOfPid(int(le.Uint32(pid))))
	}
	if fd, ok := a[iflaNetNsFd]; ok && len(fd) >= 4 {
		return s.moveVeth(ns, end, s.nsOfFd(uint64(le.Uint32(fd))))
	}
	return s.sys.changeLink(ns, nic, func() syscall.Errno {
		if e := setLinkAttrs(st, nic, a); e != 0 { // W41-S09: pasta sets its tap's address and MTU
			return e
		}
		if chg&iffUp != 0 || (typ == rtmNewlink && chg == 0 && flags&iffUp != 0) {
			return setUp(st, nic, flags&iffUp != 0)
		}
		return 0
	})
}

// setLinkAttrs applies IFLA_ADDRESS and IFLA_MTU to nic (W41-S09). An
// ethernet NIC's link counts its header in its MTU, as gVisor's ethernet
// endpoint takes it off again.
func setLinkAttrs(st *stack.Stack, nic tcpip.NICID, a map[uint16][]byte) syscall.Errno {
	info, found := st.SingleNICInfo(nic)
	if !found {
		return syscall.ENODEV
	}
	ether := info.ARPHardwareType == header.ARPHardwareEther
	if mac, ok := a[iflaAddress]; ok {
		if !ether || len(mac) != 6 || mac[0]&1 != 0 {
			return syscall.EINVAL
		}
		if st.SetNICAddress(nic, tcpip.LinkAddress(mac)) != nil {
			return syscall.EINVAL
		}
	}
	if m, ok := a[iflaMtu]; ok {
		if len(m) < 4 {
			return syscall.EINVAL
		}
		mtu := binary.LittleEndian.Uint32(m)
		if ether {
			mtu += header.EthernetMinimumSize
		}
		if mtu < 68 || st.SetNICMTU(nic, mtu) != nil {
			return syscall.EINVAL
		}
	}
	return 0
}

func setUp(st *stack.Stack, nic tcpip.NICID, up bool) syscall.Errno {
	var err tcpip.Error
	if up {
		if err = st.EnableNIC(nic); err == nil && nic == netstack.LoopbackNIC {
			netstack.LoUp(st) // 127.0.0.1 and ::1, as Linux gives lo when it comes up (BUG-0228)
		}
	} else {
		err = st.DisableNIC(nic)
	}
	if err != nil {
		return syscall.EINVAL
	}
	return 0
}

// moveVeth moves end from ns to to (its addresses and routes stay behind, as Linux's).
func (s *netlinkSock) moveVeth(ns *netNS, end *netstack.VethEnd, to *netNS) syscall.Errno {
	switch {
	case to == nil:
		return syscall.ESRCH
	case end == nil:
		return syscall.EINVAL // only a veth end can move
	case to == ns:
		return 0
	}
	dst := to.stack()
	if _, used := nicNamed(dst, end.Name, 0); used {
		return syscall.EEXIST
	}
	s.sys.dropVeth(end)
	end.Detach()
	if end.Attach(dst) != nil {
		return syscall.EINVAL
	}
	s.sys.keepVeth(to, end)
	return 0
}

// nsOfPid is the network namespace of the process the caller calls pid.
func (s *netlinkSock) nsOfPid(pid int) *netNS {
	s.sys.mu.Lock()
	q := s.p.lookPID(pid)
	s.sys.mu.Unlock()
	if q == nil {
		return nil
	}
	return q.netNS()
}

// nsOfFd is the network namespace a /proc/<pid>/ns/net descriptor names.
func (s *netlinkSock) nsOfFd(fd uint64) *netNS {
	d := s.p.fds.get(fd)
	if d == nil {
		return nil
	}
	nf, ok := d.f.(*nsFile)
	if !ok || nf.kind != "net" || nf.net == nil {
		return nil
	}
	return nf.net
}

// prefixOf reads an address and prefix length for family fam.
func prefixOf(ip []byte, bits int) (netip.Prefix, bool) {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Prefix{}, false
	}
	p, err := a.Unmap().Prefix(bits)
	if err != nil {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(a.Unmap(), bits), p.IsValid()
}

func subnetOf(p netip.Prefix) tcpip.Subnet {
	m := p.Masked()
	return tcpip.AddressWithPrefix{Address: netstack.Addr(m.Addr()), PrefixLen: m.Bits()}.Subnet()
}

func (s *netlinkSock) addr(st *stack.Stack, typ uint16, body []byte) syscall.Errno {
	if len(body) < ifaddrBytes {
		return syscall.EINVAL
	}
	bits, nic := int(body[1]), tcpip.NICID(binary.LittleEndian.Uint32(body[4:]))
	a := attrs(body[ifaddrBytes:])
	ip := a[ifaLocal]
	if ip == nil {
		ip = a[ifaAddress]
	}
	p, ok := prefixOf(ip, bits)
	if _, exists := st.NICInfo()[nic]; !ok || !exists {
		return syscall.EINVAL
	}
	if typ == rtmDeladdr {
		if st.RemoveAddress(nic, netstack.Addr(p.Addr())) != nil {
			return syscall.EADDRNOTAVAIL
		}
		return 0
	}
	proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
	if p.Addr().Is6() {
		proto = ipv6.ProtocolNumber
	}
	pa := tcpip.ProtocolAddress{Protocol: proto, AddressWithPrefix: tcpip.AddressWithPrefix{Address: netstack.Addr(p.Addr()), PrefixLen: bits}}
	if st.AddProtocolAddress(nic, pa, stack.AddressProperties{}) != nil {
		return syscall.EEXIST
	}
	addRoute(st, tcpip.Route{Destination: subnetOf(p), NIC: nic}) // the prefix route
	return 0
}

func (s *netlinkSock) route(st *stack.Stack, typ uint16, body []byte) syscall.Errno {
	if len(body) < rtmBytes {
		return syscall.EINVAL
	}
	bits := int(body[1])
	a := attrs(body[rtmBytes:])
	dst := netip.IPv4Unspecified()
	if body[0] == afInet6 {
		dst = netip.IPv6Unspecified()
	}
	if d, ok := a[rtaDst]; ok {
		x, ok := netip.AddrFromSlice(d)
		if !ok {
			return syscall.EINVAL
		}
		dst = x.Unmap()
	}
	r := tcpip.Route{Destination: subnetOf(netip.PrefixFrom(dst, bits))}
	if gw, ok := a[rtaGateway]; ok {
		g, ok := netip.AddrFromSlice(gw)
		if !ok {
			return syscall.EINVAL
		}
		r.Gateway = netstack.Addr(g.Unmap())
	}
	if oif, ok := a[rtaOif]; ok && len(oif) >= 4 {
		r.NIC = tcpip.NICID(binary.LittleEndian.Uint32(oif))
	}
	if r.NIC == 0 { // by the gateway's subnet
		for _, x := range st.GetRouteTable() {
			if r.Gateway.Len() > 0 && x.Destination.Contains(r.Gateway) && x.Gateway.Len() == 0 {
				r.NIC = x.NIC
				break
			}
		}
	}
	if typ == rtmDelroute {
		if st.RemoveRoutes(func(x tcpip.Route) bool { return x.Destination == r.Destination && (r.NIC == 0 || x.NIC == r.NIC) }) == 0 {
			return syscall.ESRCH
		}
		return 0
	}
	if r.NIC == 0 {
		return syscall.ENETUNREACH
	}
	addRoute(st, r)
	return 0
}

// addRoute puts r in st's table, more specific routes first (gVisor takes the first that matches).
func addRoute(st *stack.Stack, r tcpip.Route) {
	t := st.GetRouteTable()
	for _, x := range t {
		if x.Destination == r.Destination && x.NIC == r.NIC && x.Gateway == r.Gateway {
			return
		}
	}
	t = append(t, r)
	slices.SortStableFunc(t, func(a, b tcpip.Route) int { return b.Destination.Prefix() - a.Destination.Prefix() })
	st.SetRouteTable(t)
}

// flagsIoctlNIC answers SIOCGIFFLAGS and SIOCSIFFLAGS on name in st.
func (p *Process) flagsIoctlNIC(st *stack.Stack, req uint64, name string, arg uint64) int64 {
	nic, ok := nicNamed(st, name, 0)
	if !ok {
		return -int64(syscall.ENODEV)
	}
	info := st.NICInfo()[nic]
	if req == siocgifflags {
		f := uint16(iffBroadcast | iffMulticast)
		if info.Flags.Loopback {
			f = iffLoopback
		}
		if info.Flags.Running { // BUG-0139: gVisor's Up is always true; Running is enabled
			f |= iffUp | iffRunning
		}
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], f)
		return errno(p.mem.CopyOut(arg+ifNameBytes, b[:]))
	}
	if c := p.Cred(); !c.nsCapable(p.netNS().owner, capNetAdmin) { // W41-S08
		return -int64(syscall.EPERM)
	}
	var b [2]byte
	if err := p.mem.CopyIn(arg+ifNameBytes, b[:]); err != nil {
		return -int64(syscall.EFAULT)
	}
	return -int64(p.sys.changeLink(p.netNS(), nic, func() syscall.Errno {
		return setUp(st, nic, binary.LittleEndian.Uint16(b[:])&iffUp != 0)
	}))
}

// makeBridge makes bridge name in ns (W39-S07), down.
func (s *netlinkSock) makeBridge(ns *netNS, st *stack.Stack, name string) syscall.Errno {
	if name == "" {
		name = "bridge0"
	}
	if _, used := nicNamed(st, name, 0); used {
		return syscall.EEXIST
	}
	b, err := netstack.NewBridge(st, name)
	if err != nil {
		return syscall.EINVAL
	}
	ns.mu.Lock()
	if ns.bridges == nil {
		ns.bridges = map[string]*netstack.Bridge{}
	}
	ns.bridges[name] = b
	ns.mu.Unlock()
	return 0
}

// enslave makes veth end a port of the bridge whose NIC is index.
func (s *netlinkSock) enslave(ns *netNS, st *stack.Stack, end *netstack.VethEnd, index int32) syscall.Errno {
	if end == nil {
		return syscall.EOPNOTSUPP // only a veth end can be a port
	}
	ns.mu.Lock()
	var br *netstack.Bridge
	for _, b := range ns.bridges {
		if _, nic := b.NIC(); int32(nic) == index {
			br = b
		}
	}
	ns.mu.Unlock()
	if br == nil {
		return syscall.ENODEV
	}
	br.Enslave(end)
	return 0
}
