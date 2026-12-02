package proc

// rtnlveth.go - RTM_NEWLINK making a link (W39-S06's veth pairs and
// W39-S07's bridges; W41-S07 as netavark asks): a veth's peer may be named
// and placed in another namespace by its own IFLA_NET_NS_FD or
// IFLA_NET_NS_PID inside VETH_INFO_PEER, and the new end may be made a
// bridge's port at once by IFLA_MASTER; a missing name is the next free
// vethN. IFLA_MTU and IFLA_ADDRESS are accepted and not applied (every
// link here has a 1500-byte MTU and its own address). Docs:
// docs/04-plan/waves/WAVE-41-oci-podman.md (S07).

import (
	"encoding/binary"
	"fmt"
	"syscall"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// newLink makes the link a describes, named name, in ns.
func (s *netlinkSock) newLink(ns *netNS, st *stack.Stack, name string, a map[uint16][]byte) syscall.Errno {
	info := attrs(a[iflaLinkinfo])
	switch cstr(info[iflaInfoKind]) {
	case "bridge":
		return s.makeBridge(ns, st, name)
	case "veth":
	default:
		return syscall.EOPNOTSUPP
	}
	peer, to := "", ns
	if d := attrs(info[iflaInfoData])[vethInfoPeer]; len(d) >= ifinfoBytes {
		pa := attrs(d[ifinfoBytes:])
		peer = cstr(pa[iflaIfname])
		if fd, ok := pa[iflaNetNsFd]; ok && len(fd) >= 4 {
			to = s.nsOfFd(uint64(binary.LittleEndian.Uint32(fd)))
		} else if pid, ok := pa[iflaNetNsPid]; ok && len(pid) >= 4 {
			to = s.nsOfPid(int(binary.LittleEndian.Uint32(pid)))
		}
		if to == nil {
			return syscall.ESRCH
		}
	}
	x, e := s.makeVeth(ns, st, name, peer, to)
	if e != 0 {
		return e
	}
	if m, ok := a[iflaMaster]; ok && len(m) >= 4 {
		if e := s.enslave(ns, st, x, int32(binary.LittleEndian.Uint32(m))); e != 0 {
			x.Delete()
			return e
		}
	}
	return 0
}

// freeVeth is the first vethN that st does not use, other than skip.
func freeVeth(st *stack.Stack, skip string) string {
	for i := 0; ; i++ {
		n := fmt.Sprintf("veth%d", i)
		if _, used := nicNamed(st, n, 0); !used && n != skip {
			return n
		}
	}
}

// makeVeth makes a pair: name in ns (st), peer in to.
func (s *netlinkSock) makeVeth(ns *netNS, st *stack.Stack, name, peer string, to *netNS) (*netstack.VethEnd, syscall.Errno) {
	dst := to.stack()
	if dst == nil {
		return nil, syscall.ENODEV
	}
	if name == "" {
		name = freeVeth(st, "")
	}
	if peer == "" {
		skip := ""
		if to == ns {
			skip = name
		}
		peer = freeVeth(dst, skip)
	}
	_, nameUsed := nicNamed(st, name, 0)
	_, peerUsed := nicNamed(dst, peer, 0)
	if nameUsed || peerUsed || (to == ns && peer == name) {
		return nil, syscall.EEXIST
	}
	x, y := netstack.NewVeth(name, peer)
	if x.Attach(st) != nil || y.Attach(dst) != nil {
		x.Delete()
		return nil, syscall.EINVAL
	}
	s.sys.keepVeth(ns, x)
	s.sys.keepVeth(to, y)
	return x, 0
}
