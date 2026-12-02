// Package nfnl answers NETLINK_NETFILTER's nftables messages for one
// network namespace's stack (W41-S06): what `nft` and netavark send.
// gVisor's own nftables (pkg/tcpip/nftables) evaluates the rules on the
// stack's hooks; the messages are gVisor's sentry handler
// (pkg/sentry/socket/netlink/netfilter/protocol.go) adapted for Burrow in
// the other files here: no sentry context or task, so the stack, the
// caller's port, pid and command come in a Request, and each answer comes
// back as datagrams for kernel/proc's socket to queue. Pure: no system
// call, so it is tested on the host against real stacks. Never changes a
// stack's tables outside a batch: a batch works on a copy and replaces the
// tables at its end only if every message in it succeeded.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S06).
package nfnl

import (
	"strings"
	"syscall"
	"time"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/log"
	"gvisor.dev/gvisor/pkg/marshal/primitive"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/syserr"
	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// datagramBytes is the most a datagram of answers holds, so a reader with
// libmnl's smallest buffer (8 KiB) loses none; a bigger message goes alone.
const datagramBytes = 8192

// Request is one sendmsg on a NETLINK_NETFILTER socket.
type Request struct {
	Stack *stack.Stack // the sender's network namespace
	Port  uint32       // the socket's port id, the answers' destination
	PID   uint32       // the sender, for NFT_MSG_GETGEN
	Comm  string
	Admin bool // CAP_NET_ADMIN over the namespace
}

type handler struct {
	st   *stack.Stack
	pid  uint32
	comm string
}

// Attach gives st an empty nftables, as every new stack on Linux has.
func Attach(st *stack.Stack) {
	nftables.EnableNFTables()
	st.SetNFTables(nftables.NewNFTables(st, st.Clock(), st.SecureRNG()))
}

// Handle answers buf: nil and an errno for sendmsg to return, or the
// datagrams to queue (none for a request Linux ignores).
func Handle(r Request, buf []byte) ([][]byte, syscall.Errno) {
	hdr, ok := nlmsg.PeekHeader(buf)
	if !ok || hdr.Length < linux.NetlinkMessageHeaderSize || uint32(len(buf)) < hdr.Length {
		return nil, 0 // nfnetlink_rcv ignores it
	}
	if !r.Admin {
		return nil, syscall.EPERM
	}
	if r.Stack == nil || r.Stack.NFTables() == nil {
		return nil, syscall.ENETDOWN
	}
	p := &handler{st: r.Stack, pid: r.PID, comm: r.Comm}
	if hdr.Type == linux.NFNL_MSG_BATCH_BEGIN {
		ms := nlmsg.NewMessageSet(int32(r.Port), hdr.Seq)
		if err := p.receiveBatchMessage(ms, buf); err != nil {
			dumpError(hdr, ms, err.GetError())
		}
		return pack(ms), 0
	}
	var out [][]byte
	for len(buf) > 0 {
		msg, rest, ok := nlmsg.ParseMessage(buf)
		if !ok {
			break // netlink_rcv_skb ignores a short tail
		}
		buf = rest
		h := msg.Header()
		if h.Type < linux.NLMSG_MIN_TYPE {
			continue
		}
		ms := nlmsg.NewMessageSet(int32(r.Port), h.Seq)
		if err := p.processMessage(msg, ms); err != nil {
			dumpError(h, ms, err)
		} else if h.Flags&linux.NLM_F_ACK != 0 && !ms.Multi {
			dumpAck(h, ms) // a dump that started is not acked
		}
		out = append(out, pack(ms)...)
	}
	return out, 0
}

// pack turns ms into datagrams; a dump ends with NLMSG_DONE alone.
func pack(ms *nlmsg.MessageSet) [][]byte {
	var out [][]byte
	var cur []byte
	for _, m := range ms.Messages {
		b := m.Finalize()
		if len(cur) > 0 && len(cur)+len(b) > datagramBytes {
			out = append(out, cur)
			cur = nil
		}
		cur = append(cur, b...)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	if ms.Multi {
		m := nlmsg.NewMessage(linux.NetlinkMessageHeader{Type: linux.NLMSG_DONE, Flags: linux.NLM_F_MULTI,
			Seq: ms.Seq, PortID: uint32(ms.PortID)})
		m.Put(primitive.AllocateInt32(0))
		out = append(out, m.Finalize())
	}
	return out
}

// dumpError adds an NLMSG_ERROR for hdr.
func dumpError(hdr linux.NetlinkMessageHeader, ms *nlmsg.MessageSet, err *syserr.Error) {
	m := ms.AddMessage(linux.NetlinkMessageHeader{Type: linux.NLMSG_ERROR})
	m.Put(&linux.NetlinkErrorMessage{Error: int32(-err.ToLinux()), Header: hdr})
	ms.ContainsError = true
}

// dumpAck adds an NLMSG_ERROR of 0 for hdr.
func dumpAck(hdr linux.NetlinkMessageHeader, ms *nlmsg.MessageSet) {
	m := ms.AddMessage(linux.NetlinkMessageHeader{Type: linux.NLMSG_ERROR})
	m.Put(&linux.NetlinkErrorMessage{Error: 0, Header: hdr})
}

// logTo sends gVisor's log (its nftables warns of what it only assumes)
// to f, a line at a time, instead of the Go kernel's stderr, which goes
// to the serial line around the console's queue and splits its lines.
type logTo func(format string, args ...any)

func (f logTo) Emit(_ int, _ log.Level, _ time.Time, format string, args ...any) {
	if strings.Contains(format, "Dump() is not implemented") { // exprkeep.go dumps those (W41-S07)
		return
	}
	f(format, args...)
}

// SetLog routes gVisor's warnings to f (the kernel's log, as "nft").
func SetLog(f func(format string, args ...any)) {
	log.SetTarget(logTo(f))
	log.SetLevel(log.Warning)
}
