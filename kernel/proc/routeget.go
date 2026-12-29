package proc

// routeget.go - RTM_GETROUTE for one address (W56-S05): what `ip route get`
// asks, and with it our wg-quick, which must keep the way to a tunnel's
// other end outside the tunnel. The answer is the first route of the table
// that leads there through a link that is up, as gVisor picks it, with the
// address packets leave from. Never changes a route.
// Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S05).

import (
	"bytes"
	"net/netip"
	"syscall"
)

const (
	rtaPrefsrc = 7
	rtnLocal   = 2 // rtm_type: an address of this machine
	rtmTypeOff = nlmsgHdrBytes + 7
)

// routeGet answers the request body for v's routes and links.
func routeGet(v nlView, body []byte, seq, pid uint32) ([]byte, syscall.Errno) {
	if len(body) < rtmBytes {
		return nil, syscall.EINVAL
	}
	dst, ok := netip.AddrFromSlice(attrs(body[rtmBytes:])[rtaDst])
	if !ok || dst.Is6() != (body[0] == afInet6) {
		return nil, syscall.EINVAL
	}
	family, ip := int(body[0]), dst.AsSlice()
	links := map[int32]nicView{}
	for _, n := range v.nics {
		links[n.index] = n
		for _, a := range n.addrs {
			if bytes.Equal(a.ip, ip) {
				m := routeMsg(rtmNewroute, routeView{family: family, bits: dst.BitLen(), dst: ip, oif: 1}, 0, seq, pid)
				m[rtmTypeOff] = rtnLocal
				return m, 0
			}
		}
	}
	for _, r := range v.routes {
		n := links[r.oif]
		if r.family != family || !n.up || !holds(r, dst) {
			continue
		}
		m := routeMsg(rtmNewroute, routeView{family: family, bits: dst.BitLen(), dst: ip, gw: r.gw, oif: r.oif, metric: r.metric}, 0, seq, pid)
		for _, a := range n.addrs {
			if a.family == family {
				return nlMsg(rtmNewroute, 0, seq, pid, rtAttr(m[nlmsgHdrBytes:], rtaPrefsrc, a.ip)), 0
			}
		}
		return m, 0
	}
	return nil, syscall.ENETUNREACH
}

// holds says whether dst is in r's destination.
func holds(r routeView, dst netip.Addr) bool {
	if r.bits == 0 {
		return true
	}
	to, ok := netip.AddrFromSlice(r.dst)
	return ok && netip.PrefixFrom(to, r.bits).Contains(dst)
}
