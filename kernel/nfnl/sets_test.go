package nfnl

// sets_test.go - kernel/vendor-patches' sets (W41-S07): nft names every
// anonymous set "__set%d" and its elements by the batch's NFTA_SET_ID, as
// netavark's rulesets do for each container; gVisor's nftables refused
// sets that are no maps, kept the template as the name (so the second
// batch's set already existed) and looked a batch's ids up as handles.

import (
	"testing"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/marshal/primitive"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// anonSet is NEWSET of an anonymous constant set of 4-byte keys, batch id id.
func anonSet(id uint32) []byte {
	return msg(nft(linux.NFT_MSG_NEWSET), linux.NLM_F_CREATE|linux.NLM_F_ACK, func(m *nlmsg.Message) {
		m.PutAttrString(linux.NFTA_SET_TABLE, "t")
		m.PutAttrString(linux.NFTA_SET_NAME, "__set%d")
		m.PutAttr(linux.NFTA_SET_FLAGS, nlmsg.PutU32(uint32(linux.NFT_SET_ANONYMOUS|linux.NFT_SET_CONSTANT)))
		m.PutAttr(linux.NFTA_SET_KEY_TYPE, nlmsg.PutU32(7))
		m.PutAttr(linux.NFTA_SET_KEY_LEN, nlmsg.PutU32(4))
		m.PutAttr(linux.NFTA_SET_ID, nlmsg.PutU32(id))
	})
}

// anonElem is NEWSETELEM adding key to the set "__set%d" of batch id id.
func anonElem(id uint32, key uint32) []byte {
	return msg(nft(linux.NFT_MSG_NEWSETELEM), linux.NLM_F_CREATE|linux.NLM_F_ACK, func(m *nlmsg.Message) {
		m.PutAttrString(linux.NFTA_SET_ELEM_LIST_TABLE, "t")
		m.PutAttrString(linux.NFTA_SET_ELEM_LIST_SET, "__set%d")
		m.PutAttr(linux.NFTA_SET_ELEM_LIST_SET_ID, nlmsg.PutU32(id))
		var data, elem, list nlmsg.NestedAttr
		data.PutAttr(linux.NFTA_DATA_VALUE, nlmsg.PutU32(key))
		elem.PutAttr(linux.NFTA_SET_ELEM_KEY, primitive.AsByteSlice(data))
		list.PutAttr(linux.NFTA_LIST_ELEM, primitive.AsByteSlice(elem))
		m.PutNestedAttr(linux.NFTA_SET_ELEM_LIST_ELEMENTS, list)
	})
}

func setBatch(t *testing.T, st *stack.Stack, msgs ...[]byte) []int32 {
	t.Helper()
	dgs, e := Handle(Request{Stack: st, Port: 5, Admin: true}, batch(msgs...))
	if e != 0 {
		t.Fatal(e)
	}
	_, errs, _ := answers(t, dgs)
	return errs
}

func TestAnonymousSetsAreNumberedAndFoundByBatchID(t *testing.T) {
	st := newStack(t)
	newTable := msg(nft(linux.NFT_MSG_NEWTABLE), linux.NLM_F_CREATE|linux.NLM_F_ACK, table("t"))
	for round := 0; round < 2; round++ { // the second batch's "__set%d" is __set1, a plain set
		msgs := [][]byte{anonSet(1), anonElem(1, 80)}
		if round == 0 {
			msgs = append([][]byte{newTable}, msgs...)
		}
		for i, e := range setBatch(t, st, msgs...) {
			if e != 0 {
				t.Fatalf("round %d: message %d refused: errno %d", round, i, -e)
			}
		}
	}
}
