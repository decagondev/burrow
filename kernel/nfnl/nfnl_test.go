package nfnl

import (
	"syscall"
	"testing"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

func newStack(t *testing.T) *stack.Stack {
	st := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol}})
	t.Cleanup(st.Close)
	Attach(st)
	return st
}

// msg is one nfnetlink message: type, flags, family and its attributes.
func msg(typ uint16, flags uint16, attrs func(m *nlmsg.Message)) []byte {
	m := nlmsg.NewMessage(linux.NetlinkMessageHeader{Type: typ, Flags: flags | linux.NLM_F_REQUEST, Seq: 7})
	m.Put(&linux.NetFilterGenMsg{Family: linux.NFPROTO_IPV4, Version: linux.NFNETLINK_V0})
	if attrs != nil {
		attrs(m)
	}
	return m.Finalize()
}

func nft(t linux.NfTableMsgType) uint16 { return uint16(linux.NFNL_SUBSYS_NFTABLES)<<8 | uint16(t) }

// batch wraps msgs in BATCH_BEGIN and BATCH_END for the nftables subsystem.
func batch(msgs ...[]byte) []byte {
	begin := nlmsg.NewMessage(linux.NetlinkMessageHeader{Type: linux.NFNL_MSG_BATCH_BEGIN, Flags: linux.NLM_F_REQUEST, Seq: 1})
	begin.Put(&linux.NetFilterGenMsg{Family: 0, ResourceID: nlmsg.HostToNetU16(linux.NFNL_SUBSYS_NFTABLES)})
	end := nlmsg.NewMessage(linux.NetlinkMessageHeader{Type: linux.NFNL_MSG_BATCH_END, Flags: linux.NLM_F_REQUEST, Seq: 9})
	end.Put(&linux.NetFilterGenMsg{Family: 0, ResourceID: nlmsg.HostToNetU16(linux.NFNL_SUBSYS_NFTABLES)})
	out := begin.Finalize()
	for _, m := range msgs {
		out = append(out, m...)
	}
	return append(out, end.Finalize()...)
}

func table(name string) func(m *nlmsg.Message) {
	return func(m *nlmsg.Message) { m.PutAttrString(linux.NFTA_TABLE_NAME, name) }
}

// answers are every message in the datagrams: their types and errors.
func answers(t *testing.T, dgs [][]byte) (types []uint16, errs []int32, names []string) {
	for _, d := range dgs {
		for len(d) > 0 {
			m, rest, ok := nlmsg.ParseMessage(d)
			if !ok {
				t.Fatalf("a bad answer: % x", d)
			}
			d = rest
			h := m.Header()
			types = append(types, h.Type)
			if h.Type == linux.NLMSG_ERROR {
				var e linux.NetlinkErrorMessage
				m.GetData(&e)
				errs = append(errs, e.Error)
			}
			if h.Type == nft(linux.NFT_MSG_NEWTABLE) {
				var g linux.NetFilterGenMsg
				atr, _ := m.GetData(&g)
				attrs, _ := atr.Parse()
				v := attrs[linux.NFTA_TABLE_NAME]
				names = append(names, v.String())
			}
		}
	}
	return
}

func dump(t *testing.T, st *stack.Stack) []string {
	dgs, e := Handle(Request{Stack: st, Port: 5, Admin: true}, msg(nft(linux.NFT_MSG_GETTABLE), linux.NLM_F_DUMP, nil))
	if e != 0 {
		t.Fatalf("GETTABLE: %v", e)
	}
	types, _, names := answers(t, dgs)
	if len(types) == 0 || types[len(types)-1] != linux.NLMSG_DONE {
		t.Fatalf("a dump must end with NLMSG_DONE: %v", types)
	}
	return names
}

func TestBatchAddsTablesAndDumpsThem(t *testing.T) {
	st := newStack(t)
	dgs, e := Handle(Request{Stack: st, Port: 5, Admin: true}, batch(
		msg(nft(linux.NFT_MSG_NEWTABLE), linux.NLM_F_CREATE|linux.NLM_F_ACK, table("filter")),
		msg(nft(linux.NFT_MSG_NEWTABLE), linux.NLM_F_CREATE|linux.NLM_F_ACK, table("nat"))))
	if e != 0 {
		t.Fatal(e)
	}
	if _, errs, _ := answers(t, dgs); len(errs) != 2 || errs[0] != 0 || errs[1] != 0 {
		t.Fatalf("acks %v, want two zeros", errs)
	}
	if got := dump(t, st); len(got) != 2 {
		t.Fatalf("tables %v, want filter and nat", got)
	}
}

func TestBadBatchChangesNothing(t *testing.T) {
	st := newStack(t)
	dgs, _ := Handle(Request{Stack: st, Port: 5, Admin: true}, batch(
		msg(nft(linux.NFT_MSG_NEWTABLE), linux.NLM_F_CREATE, table("kept-out")),
		msg(nft(linux.NFT_MSG_DELTABLE), 0, table("no-such-table"))))
	if _, errs, _ := answers(t, dgs); len(errs) != 1 || errs[0] != -int32(syscall.ENOENT) {
		t.Fatalf("errors %v, want one ENOENT", errs)
	}
	if got := dump(t, st); len(got) != 0 {
		t.Fatalf("a failed batch left tables %v", got)
	}
}

func TestNeedsNetAdmin(t *testing.T) {
	st := newStack(t)
	if _, e := Handle(Request{Stack: st, Port: 5}, batch(msg(nft(linux.NFT_MSG_NEWTABLE), 0, table("x")))); e != syscall.EPERM {
		t.Fatalf("errno %v, want EPERM", e)
	}
}

func TestGetGenNamesTheCaller(t *testing.T) {
	st := newStack(t)
	dgs, e := Handle(Request{Stack: st, Port: 5, PID: 42, Comm: "nft", Admin: true}, msg(nft(linux.NFT_MSG_GETGEN), 0, nil))
	if e != 0 || len(dgs) != 1 {
		t.Fatalf("GETGEN: %v, %d datagrams", e, len(dgs))
	}
	m, _, _ := nlmsg.ParseMessage(dgs[0])
	var g linux.NetFilterGenMsg
	atr, _ := m.GetData(&g)
	attrs, _ := atr.Parse()
	pid, comm := attrs[linux.NFTA_GEN_PROC_PID], attrs[linux.NFTA_GEN_PROC_NAME]
	if p, _ := pid.Uint32(); p != 42 || comm.String() != "nft" {
		t.Fatalf("GETGEN says pid %d, %q", p, comm.String())
	}
}

func TestPackSplitsBigDumps(t *testing.T) {
	ms := nlmsg.NewMessageSet(5, 1)
	ms.Multi = true
	for i := 0; i < 100; i++ {
		m := ms.AddMessage(linux.NetlinkMessageHeader{Type: nft(linux.NFT_MSG_NEWTABLE)})
		m.PutAttrString(linux.NFTA_TABLE_NAME, string(make([]byte, 200)))
	}
	dgs := pack(ms)
	for i, d := range dgs[:len(dgs)-1] {
		if len(d) > datagramBytes {
			t.Fatalf("datagram %d is %d bytes", i, len(d))
		}
	}
	if len(dgs) < 3 {
		t.Fatalf("%d datagrams for 20 KiB", len(dgs))
	}
}

func TestKeptExpressionsAreForgotten(t *testing.T) {
	st := newStack(t)
	keptMu.Lock()
	kept[st] = map[ruleKey][]keptExpr{{table: "t"}: {{name: "nat"}}}
	keptMu.Unlock()
	Forget(st)
	keptMu.Lock()
	defer keptMu.Unlock()
	if _, ok := kept[st]; ok {
		t.Fatal("a closed stack's expressions are still kept")
	}
}
