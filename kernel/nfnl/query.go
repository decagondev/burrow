// Copyright 2024 The gVisor Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package nfnl

// query.go - one rule's message, GETGEN, and the requests outside a batch (the GET messages).
// Adapted from gVisor's pkg/sentry/socket/netlink/netfilter/protocol.go at
// the vendored version (nfnl.go says why and what changed); its functions
// keep gVisor's shapes, so they are longer than CODING_STANDARDS.md asks.
// Never touches a stack's tables but through the copy a batch holds or
// under the stack's nftables update lock. Docs: WAVE-41-oci-podman.md (S06).

import (
	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/log"
	"gvisor.dev/gvisor/pkg/marshal/primitive"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/syserr"
	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// fillRuleInfo adds the rule information to the message set.
func (p *handler) fillRuleInfo(rule *nftables.Rule, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	chain := rule.GetChain()
	m := ms.AddMessage(linux.NetlinkMessageHeader{
		Type: uint16(linux.NFNL_SUBSYS_NFTABLES)<<8 | uint16(linux.NFT_MSG_NEWRULE),
	})

	m.Put(&linux.NetFilterGenMsg{
		Family:  uint8(nftables.AfProtocol(rule.GetAddressFamily())),
		Version: uint8(linux.NFNETLINK_V0),
		// Unused, set to 0.
		ResourceID: uint16(0),
	})
	m.PutAttrString(linux.NFTA_RULE_TABLE, chain.GetTable().GetName())
	m.PutAttrString(linux.NFTA_RULE_CHAIN, chain.GetName())
	m.PutAttr(linux.NFTA_RULE_HANDLE, nlmsg.PutU64(rule.GetHandle()))

	if (chain.GetFlags() & linux.NFT_CHAIN_HW_OFFLOAD) != 0 {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Hardware offload chains are not supported")
	}

	// The NLA_F_NESTED flag is explicitly not set here, for backwards
	// compatibility with older kernels.
	// From linux/net/netfilter/nf_tables_api.c: nf_tables_fill_rule_info
	var nestedList nlmsg.NestedAttr
	for i, op := range rule.GetOperations() {
		var exprs nlmsg.NestedAttr
		exprs.PutAttrString(linux.NFTA_EXPR_NAME, op.GetExprName())
		exprDump, err := op.Dump()
		if err != nil {
			return err
		}
		if len(exprDump) == 0 { // Burrow: what gVisor cannot dump, as it was sent (exprkeep.go)
			exprDump = keptData(p.st, rule, i, op.GetExprName())
		}
		if len(exprDump) > 0 {
			exprs.PutAttr(linux.NFTA_EXPR_DATA, primitive.AsByteSlice(exprDump))
		}
		nestedList.PutAttr(linux.NFTA_LIST_ELEM, primitive.AsByteSlice(exprs))
	}
	m.PutNestedAttr(linux.NFTA_RULE_EXPRESSIONS, nestedList)

	if rule.HasUserData() {
		m.PutAttr(linux.NFTA_RULE_USERDATA, primitive.AsByteSlice(rule.GetUserData()))
	}
	return nil
}

// getGen returns the generation info for the current nftables instance.
func (p *handler) getGen(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, msgFlags uint16, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	m := ms.AddMessage(linux.NetlinkMessageHeader{
		Type: uint16(linux.NFNL_SUBSYS_NFTABLES)<<8 | uint16(linux.NFT_MSG_NEWGEN),
	})
	m.Put(&linux.NetFilterGenMsg{
		Family:  uint8(nftables.AfProtocol(stack.Unspec)),
		Version: uint8(linux.NFNETLINK_V0),
		// Unused, set to 0.
		ResourceID: uint16(0),
	})

	// big-endian, as Linux's nla_put_be32 (gVisor puts them in host order)
	m.PutAttr(linux.NFTA_GEN_ID, nlmsg.PutU32(nlmsg.HostToNetU32(nft.GetGenID())))
	m.PutAttr(linux.NFTA_GEN_PROC_PID, nlmsg.PutU32(nlmsg.HostToNetU32(p.pid)))
	m.PutAttrString(linux.NFTA_GEN_PROC_NAME, p.comm)
	return nil
}

// isNetDevHook returns whether the given family and hook number represent a
// netdev hook, or if the family is inet and is attempting to attach to
// Ingress or Egress hooks.
func isNetDevHook(family stack.AddressFamily, hookNum uint32) bool {
	return family == stack.Netdev ||
		(family == stack.Inet && hookNum == linux.NF_INET_INGRESS)
}

// netlinkMsgPayloadSize returns the size of the netlink message payload.
func netlinkMsgPayloadSize(h *linux.NetlinkMessageHeader) int {
	return int(h.Length) - linux.NetlinkMessageHeaderSize
}

// processMessage answers one message outside a batch (a GET).
//
// NFTables Update Architecture:
// The active NFTables object is stored in stack.Stack as an immutable snapshot
// managed via atomic.Pointer. Note that the rule
// telemetry counters may lose minor accuracy across updates;
// this is an acceptable trade-off to keep the
// data-plane packet processing path lock-free.
//
// Current flow path:
//
//  1. Lock-Free Packet Processing: Packet hook evaluations
//     (CheckInput, CheckOutput, ...)
//     atomically load the active NFTables pointer and evaluate
//     rules against that `immutable` NFTables without holding any locks.
//
//  2. Serialized Updates: Netlink requests and batch updates are serialized
//     per-stack using LockNFTablesUpdate(). Mutating batches operate on a private
//     deep copy (nft.DeepCopy()); upon successful commit, SetNFTables() atomically
//     publishes the updated pointer.
//
//  3. Inflight Packets: Inflight packets finish evaluating against their
//     loaded NFTables. Once all references to the old NFTables object
//     are dropped, Go's garbage collector should reclaim it.
func (p *handler) processMessage(msg *nlmsg.Message, ms *nlmsg.MessageSet) *syserr.Error {
	hdr := msg.Header()

	// Netlink message payloads must be of at least the size of the genmsg.
	// Return early if it is not, from linux/net/netfilter/nfnetlink.c.
	if netlinkMsgPayloadSize(&hdr) < linux.SizeOfNetfilterGenMsg {
		log.Debugf("Netlink message payload is too small: %d < %d", netlinkMsgPayloadSize(&hdr), linux.SizeOfNetfilterGenMsg)
		return nil
	}

	msgType := hdr.NetFilterMsgType()
	st := p.st
	// Lock the nftables update mutex to prevent concurrent updates.
	st.LockNFTablesUpdate()
	defer st.UnlockNFTablesUpdate()

	nft := (st.NFTables()).(*nftables.NFTables)
	var nfGenMsg linux.NetFilterGenMsg

	// The payload of a netfilter generic message is its attributes.
	atr, ok := msg.GetData(&nfGenMsg)
	if !ok {
		log.Debugf("Failed to get message data")
		return syserr.ErrInvalidArgument
	}

	attrs, ok := nftables.NfParse(atr)
	if !ok {
		log.Debugf("Failed to parse message attributes")
		return syserr.ErrInvalidArgument
	}

	// Nftables functions error check the address family value.
	family, _ := nftables.AFtoNetlinkAF(nfGenMsg.Family)
	subsysID := hdr.NetFilterSubsysID()
	if subsysID == linux.NFNL_SUBSYS_NFT_COMPAT {
		if err := nft.ProcessCompatMessage(hdr, ms, attrs, family); err != nil {
			log.Debugf("Nftables-XT compat message error: %s", err)
			return err.GetError()
		}
		return nil
	}

	switch msgType {
	case linux.NFT_MSG_GETTABLE:
		if err := p.getTable(nft, attrs, family, hdr.Flags, ms); err != nil {
			log.Debugf("Nftables get table error: %s", err)
			return err.GetError()
		}
		return nil
	case linux.NFT_MSG_GETCHAIN:
		if err := p.getChain(nft, attrs, family, hdr.Flags, ms); err != nil {
			log.Debugf("Nftables get chain error: %s", err)
			return err.GetError()
		}
		return nil
	case linux.NFT_MSG_GETRULE:
		if err := p.getRule(nft, attrs, family, hdr.Flags, ms); err != nil {
			log.Debugf("Nftables get rule error: %s", err)
			return err.GetError()
		}

		return nil
	case linux.NFT_MSG_GETGEN:
		if err := p.getGen(nft, attrs, family, hdr.Flags, ms); err != nil {
			log.Debugf("Nftables get gen error: %s", err)
			return err.GetError()
		}
		return nil
	case linux.NFT_MSG_GETSET:
		if err := nft.GetSet(attrs, family, hdr.Flags, ms); err != nil {
			return err.GetError()
		}
		return nil
	case linux.NFT_MSG_GETSETELEM:
		if err := nft.GetSetElements(attrs, family, hdr.Flags, ms); err != nil {
			return err.GetError()
		}
		return nil
	case linux.NFT_MSG_GETRULE_RESET, linux.NFT_MSG_GETSETELEM_RESET,
		linux.NFT_MSG_GETOBJ, linux.NFT_MSG_GETOBJ_RESET,
		linux.NFT_MSG_GETFLOWTABLE:

		log.Debugf("Nftables: Unsupported message type: %d", msgType)
		return syserr.ErrNotSupported
	default:
		log.Debugf("Nftables: Received an invalid single message type: %d", msgType)
		return syserr.ErrInvalidArgument
	}
}
