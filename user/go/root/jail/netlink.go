package main

// netlink.go - the rtnetlink requests jail makes (W39-S07): a bridge, a veth
// pair, an end moved into the jail's namespace or onto the bridge, a link
// up, an address and a default route; each sent with NLM_F_ACK and its
// answer's error returned. Also Burrow's NAT call (0x4012, <burrow/jail.h>).
// Never configures another namespace than the caller's, the move aside.
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S07).

import (
	"encoding/binary"
	"net"
	"net/netip"
	"syscall"
	"unsafe"
)

const (
	rtmNewlink, rtmNewaddr, rtmNewroute = 16, 20, 24
	iflaIfname, iflaMaster              = 3, 10
	iflaLinkinfo, iflaNetNsPid          = 18, 19
	iflaInfoKind, iflaInfoData          = 1, 2
	vethInfoPeer                        = 1
	ifaLocal, ifaAddress                = 2, 1
	rtaGateway                          = 5
	iffUp                               = 1
	nlmRequest, nlmAck                  = 1, 4
	nlmCreate, nlmExcl                  = 0x400, 0x200
	sysBurrowNAT                        = 0x4012
)

type msg struct{ b []byte }

func newMsg(typ uint16, flags uint16, body []byte) *msg {
	m := &msg{b: make([]byte, 16, 256)}
	le := binary.LittleEndian
	le.PutUint16(m.b[4:], typ)
	le.PutUint16(m.b[6:], flags|nlmRequest|nlmAck)
	le.PutUint32(m.b[8:], 1)
	m.b = append(m.b, body...)
	return m
}

func (m *msg) pad() {
	for len(m.b)%4 != 0 {
		m.b = append(m.b, 0)
	}
}

// attr adds an attribute; nest returns where to close one with end.
func (m *msg) attr(typ uint16, data []byte) {
	m.pad()
	h := make([]byte, 4)
	binary.LittleEndian.PutUint16(h, uint16(4+len(data)))
	binary.LittleEndian.PutUint16(h[2:], typ)
	m.b = append(append(m.b, h...), data...)
}

func (m *msg) nest(typ uint16) int {
	m.pad()
	at := len(m.b)
	m.attr(typ, nil)
	return at
}

func (m *msg) end(at int) { binary.LittleEndian.PutUint16(m.b[at:], uint16(len(m.b)-at)) }

func cname(s string) []byte { return append([]byte(s), 0) }

// send sends m and returns the kernel's answer (nil: done).
func (m *msg) send() error {
	m.pad()
	binary.LittleEndian.PutUint32(m.b, uint32(len(m.b)))
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	if err := syscall.Sendto(fd, m.b, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	n, _, err := syscall.Recvfrom(fd, buf, 0)
	if err != nil {
		return err
	}
	if n >= 20 && binary.LittleEndian.Uint16(buf[4:]) == 2 {
		if e := int32(binary.LittleEndian.Uint32(buf[16:])); e != 0 {
			return syscall.Errno(-e)
		}
	}
	return nil
}

func ifinfo(index int32, flags, change uint32) []byte {
	b := make([]byte, 16)
	le := binary.LittleEndian
	le.PutUint32(b[4:], uint32(index))
	le.PutUint32(b[8:], flags)
	le.PutUint32(b[12:], change)
	return b
}

func index(name string) int32 {
	i, err := net.InterfaceByName(name)
	if err != nil {
		return 0
	}
	return int32(i.Index)
}

func makeBridge(name string) error {
	m := newMsg(rtmNewlink, nlmCreate|nlmExcl, ifinfo(0, 0, 0))
	m.attr(iflaIfname, cname(name))
	li := m.nest(iflaLinkinfo)
	m.attr(iflaInfoKind, []byte("bridge"))
	m.end(li)
	return m.send()
}

func makeVeth(a, b string) error {
	m := newMsg(rtmNewlink, nlmCreate|nlmExcl, ifinfo(0, 0, 0))
	m.attr(iflaIfname, cname(a))
	li := m.nest(iflaLinkinfo)
	m.attr(iflaInfoKind, []byte("veth"))
	data := m.nest(iflaInfoData)
	peer := m.nest(vethInfoPeer)
	m.b = append(m.b, ifinfo(0, 0, 0)...)
	m.attr(iflaIfname, cname(b))
	m.end(peer)
	m.end(data)
	m.end(li)
	return m.send()
}

func moveTo(name string, pid int) error {
	m := newMsg(rtmNewlink, 0, ifinfo(index(name), 0, 0))
	m.attr(iflaNetNsPid, binary.LittleEndian.AppendUint32(nil, uint32(pid)))
	return m.send()
}

func enslave(name, bridge string) error {
	m := newMsg(rtmNewlink, 0, ifinfo(index(name), 0, 0))
	m.attr(iflaMaster, binary.LittleEndian.AppendUint32(nil, uint32(index(bridge))))
	return m.send()
}

func linkUp(name string) error {
	return newMsg(rtmNewlink, 0, ifinfo(index(name), iffUp, iffUp)).send()
}

func addAddr(name string, p netip.Prefix) error {
	body := []byte{syscall.AF_INET, byte(p.Bits()), 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint32(body[4:], uint32(index(name)))
	m := newMsg(rtmNewaddr, nlmCreate|nlmExcl, body)
	ip := p.Addr().As4()
	m.attr(ifaLocal, ip[:])
	m.attr(ifaAddress, ip[:])
	return m.send()
}

func defaultRoute(gw netip.Addr) error {
	body := []byte{syscall.AF_INET, 0, 0, 0, 254, 3, 0, 1, 0, 0, 0, 0} // main table, boot protocol, universe, unicast
	m := newMsg(rtmNewroute, nlmCreate, body)
	ip := gw.As4()
	m.attr(rtaGateway, ip[:])
	return m.send()
}

// nat is Burrow's NAT call: op 1 masquerade, 2 forward, 3 unforward.
func nat(op uint32, sub netip.Prefix, out string, port, toPort uint16, to netip.Addr) error {
	var b [36]byte
	le := binary.LittleEndian
	le.PutUint32(b[0:], op)
	le.PutUint32(b[4:], uint32(sub.Bits()))
	if sub.IsValid() {
		a := sub.Addr().As4()
		copy(b[8:], a[:])
	}
	copy(b[12:27], out)
	le.PutUint16(b[28:], port)
	le.PutUint16(b[30:], toPort)
	if to.IsValid() {
		a := to.As4()
		copy(b[32:], a[:])
	}
	if _, _, e := syscall.RawSyscall(sysBurrowNAT, uintptr(unsafe.Pointer(&b[0])), 0, 0); e != 0 {
		return e
	}
	return nil
}
