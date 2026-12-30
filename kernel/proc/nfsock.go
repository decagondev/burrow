package proc

// nfsock.go - NETLINK_NETFILTER sockets (W41-S06): nftables' messages from
// `nft` and netavark, answered by kernel/nfnl for the sender's network
// namespace (its stack's own nftables, kernel/netstack). Each sendmsg is
// answered while it is sent, as NETLINK_ROUTE's are (netlink.go). Changes
// need CAP_NET_ADMIN; without it every request is EPERM, as Linux's
// nfnetlink_rcv. Never subscribes a socket to NFNLGRP_NFTABLES: no
// notifications are sent. Docs: docs/04-plan/waves/WAVE-41-oci-podman.md.

import (
	"syscall"

	"burrow/kernel/nfnl"
)

const netlinkNetfilter = 12

// nfAnswer hands b to nfnl: its answers, or the errno for sendmsg.
func (s *netlinkSock) nfAnswer(b []byte) ([][]byte, error) {
	c := s.p.Cred()
	s.p.mu.Lock()
	comm := comm(s.p.Path)
	if s.p.main != nil {
		comm = s.p.main.nameLocked()
	}
	s.p.mu.Unlock()
	answers, e := nfnl.Handle(nfnl.Request{Stack: s.ns.stack(), Port: s.pid.Load(), PID: uint32(s.p.out(s.p.PID)),
		Comm: comm, Admin: c.nsCapable(s.ns.owner, capNetAdmin)}, b) // W41-S08: in the namespace's owner
	if e != 0 {
		return [][]byte{nlError(b, syscall.Errno(e), s.pid.Load())}, nil // as Linux: in an answer (BUG-0324)
	}
	return answers, nil
}
