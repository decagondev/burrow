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

// batch.go - batches: every change between NFNL_MSG_BATCH_BEGIN and _END made on a copy of the
// tables, committed at the end only if no message failed.
// Adapted from gVisor's pkg/sentry/socket/netlink/netfilter/protocol.go at
// the vendored version (nfnl.go says why and what changed); its functions
// keep gVisor's shapes, so they are longer than CODING_STANDARDS.md asks.
// Never touches a stack's tables but through the copy a batch holds or
// under the stack's nftables update lock. Docs: WAVE-41-oci-podman.md (S06).

import (
	"fmt"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/bits"
	"gvisor.dev/gvisor/pkg/log"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/syserr"
	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// receiveBatchMessage processes a NETFILTER batch message.
func (p *handler) receiveBatchMessage(ms *nlmsg.MessageSet, buf []byte) *syserr.AnnotatedError {
	// Linux ignores messages that are too small.
	// From net/netfilter/nfnetlink.c:nfnetlink_rcv_skb_batch
	if len(buf) < linux.NetlinkMessageHeaderSize+linux.SizeOfNetfilterGenMsg {
		return nil
	}

	// The first message in the batch is the batch begin message.
	msg, rest, ok := nlmsg.ParseMessage(buf)
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Failed to parse first batch message")
	}
	buf = rest

	hdr := msg.Header()
	var nfGenMsg linux.NetFilterGenMsg
	atr, ok := msg.GetData(&nfGenMsg)
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Failed to get message data")
	}

	attrs, ok := nftables.NfParse(atr)
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Failed to parse message attributes for batch message")
	}

	// We don't use the genID, but Linux does. If it appears, we simply check
	// that it is well formed.
	if genIDBytes, ok := attrs[linux.NFNL_BATCH_GENID]; ok {
		_, ok := genIDBytes.Uint32()
		// This should not happen.
		if !ok {
			return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Failed to parse batch message genid attribute")
		}
	}

	// The resource ID is a 16-bit value that is stored in network byte order.
	// We ensure that it is in host byte order before passing it for processing.
	resID := nlmsg.NetToHostU16(nfGenMsg.ResourceID)
	if err := p.processBatchMessage(buf, ms, hdr, resID); err != nil {
		log.Debugf("Failed to process batch message: %v", err)
		dumpError(hdr, ms, err.GetError())
	}

	return nil
}

// processBatchMessage processes a batch message.
func (p *handler) processBatchMessage(buf []byte, ms *nlmsg.MessageSet, batchHdr linux.NetlinkMessageHeader, subsysID uint16) *syserr.AnnotatedError {
	if subsysID >= linux.NFNL_SUBSYS_COUNT {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, fmt.Sprintf("Nftables: Unknown subsystem id %d", subsysID))
	}

	// Only the NFTABLES subsystem is currently supported.
	if subsysID != linux.NFNL_SUBSYS_NFTABLES {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, fmt.Sprintf("Nftables: Unsupported subsystem id %d", subsysID))
	}

	if batchHdr.Flags&linux.NLM_F_ACK != 0 {
		dumpAck(batchHdr, ms)
	}

	st := p.st
	// Lock the nftables update mutex to prevent concurrent updates.
	st.LockNFTablesUpdate()
	defer st.UnlockNFTablesUpdate()

	nft := (st.NFTables()).(*nftables.NFTables)
	// **********************************************************************
	// TODO: b/436922484 - Measure if copying the Nftables struct has a major impact on startup latency.
	// If it does, we can consider:
	// - Adding a transaction system to avoid deep copying the
	//     entire NFTables structure.
	// - Maybe a copy-on-write approach, where we only copy the parts of the
	//     NFTables structure that are modified.
	// - Try to keep the packet processing path lock-free (current behavior).
	// **********************************************************************
	// No need to hold our own lock
	nftCopy := nft.DeepCopy()

	// Maintain a list of new chains created in the batch to
	// verify chain bindings before commit.
	var newChains []*nftables.Chain
	for len(buf) >= bits.AlignUp(linux.NetlinkMessageHeaderSize, linux.NLMSG_ALIGNTO) {
		msg, rest, ok := nlmsg.ParseMessage(buf)
		if !ok {
			return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Failed to parse the next message in the batch")
		}

		hdr := msg.Header()

		// Messages that are too small clear the error message set and return.
		// From net/netfilter/nfnetlink.c:nfnetlink_rcv_batch
		if hdr.Length < linux.NetlinkMessageHeaderSize || uint32(len(buf)) < hdr.Length || netlinkMsgPayloadSize(&hdr) < linux.SizeOfNetfilterGenMsg {
			ms.Clear()
			return nil
		}

		// Must update after the check above.
		buf = rest

		// On error, we simply add to the list of errors in the message set to
		// be returned at the end.
		if hdr.Flags&linux.NLM_F_REQUEST == 0 {
			dumpError(hdr, ms, syserr.ErrInvalidArgument)
			continue
		}

		if hdr.Type == linux.NFNL_MSG_BATCH_BEGIN {
			ms.Clear()
			return nil
		}

		// A batch should be terminated with a batch end message.
		if hdr.Type == linux.NFNL_MSG_BATCH_END {
			// Replace the table if no errors were added into the message set.
			if !ms.ContainsError {
				if err := nftCopy.CanCommitChains(newChains); err != nil {
					dumpError(hdr, ms, err.GetError())
					return nil
				}
				// Batch end messages are only ACK'd if the batch was successful.
				if hdr.Flags&linux.NLM_F_ACK != 0 {
					dumpAck(hdr, ms)
				}
				// Garbage collect any deleted objects before replacing.
				nftCopy.PruneUnused()
				// Commit the new nftables instance.
				commitNftables(st, nftCopy)
			}

			return nil
		}

		if hdr.Type < linux.NLMSG_MIN_TYPE {
			dumpError(hdr, ms, syserr.ErrInvalidArgument)
			continue
		}

		if hdr.NetFilterSubsysID() != subsysID {
			dumpError(hdr, ms, syserr.ErrInvalidArgument)
			continue
		}

		var nfGenMsg linux.NetFilterGenMsg

		// The payload of a netfilter generic message is its attributes.
		atr, ok := msg.GetData(&nfGenMsg)
		if !ok {
			dumpError(hdr, ms, syserr.ErrInvalidArgument)
			continue
		}

		attrs, ok := nftables.NfParse(atr)
		if !ok {
			dumpError(hdr, ms, syserr.ErrInvalidArgument)
			continue
		}

		// Nftables functions error check the address family value.
		family, err := nftables.AFtoNetlinkAF(nfGenMsg.Family)

		// TODO: b/421437663 - Support other subsystems besides NFTABLES.
		// Since NFTABLES is the only supported subsystem, interpret
		// the message type as a NFTABLES message.
		// Batch message methods from net/netfilter/nf_tables_api.c:nf_tables_cb.
		var subErr *syserr.AnnotatedError
		switch hdr.NetFilterMsgType() {
		case linux.NFT_MSG_NEWTABLE:
			// We only check the error value in the case of NFT_MSG_NEWTABLE as linux
			// returns an EOPNOTSUPP error only in that case. Otherwise the other
			// operations will return errors specific to their function.
			if err != nil {
				log.Debugf("Nftables: Unsupported address family: %d", int(nfGenMsg.Family))
				dumpError(hdr, ms, err)
				continue
			}

			subErr = p.newTable(nftCopy, attrs, family, hdr.Flags, ms)
		case linux.NFT_MSG_DELTABLE, linux.NFT_MSG_DESTROYTABLE:
			subErr = p.deleteTable(nftCopy, attrs, family, hdr, hdr.NetFilterMsgType(), ms)
		case linux.NFT_MSG_NEWCHAIN:
			var chain *nftables.Chain
			chain, subErr = p.newChain(nftCopy, attrs, family, hdr.Flags, ms)
			if subErr == nil && chain != nil {
				newChains = append(newChains, chain)
			}
		case linux.NFT_MSG_DELCHAIN, linux.NFT_MSG_DESTROYCHAIN:
			subErr = p.deleteChain(nftCopy, attrs, family, hdr.Flags, hdr.NetFilterMsgType(), ms)
		case linux.NFT_MSG_NEWRULE:
			subErr = p.newRule(nftCopy, st, attrs, family, hdr.Flags, ms)
		case linux.NFT_MSG_DELRULE, linux.NFT_MSG_DESTROYRULE:
			subErr = nftCopy.DeleteRule(attrs, family, hdr.NetFilterMsgType(), ms)
		case linux.NFT_MSG_NEWSET:
			subErr = nftCopy.NewSet(attrs, family, hdr.Flags, ms)
		case linux.NFT_MSG_NEWSETELEM:
			// Pass `atr` instead of `attrs` so that it's easier to apply
			// Netlink validation policies.
			subErr = nftCopy.NewSetElements(atr, family, hdr.Flags, ms)
		case linux.NFT_MSG_DELSETELEM, linux.NFT_MSG_DESTROYSETELEM:
			// Pass `atr` instead of `attrs` so that it's easier to apply
			// Netlink validation policies.
			subErr = nftCopy.DeleteSetElements(atr, family, hdr.Flags, hdr.NetFilterMsgType(), ms)
		case linux.NFT_MSG_DELSET, linux.NFT_MSG_DESTROYSET,
			linux.NFT_MSG_NEWOBJ, linux.NFT_MSG_DELOBJ, linux.NFT_MSG_DESTROYOBJ,
			linux.NFT_MSG_NEWFLOWTABLE, linux.NFT_MSG_DELFLOWTABLE,
			linux.NFT_MSG_DESTROYFLOWTABLE:

			subErr = syserr.NewAnnotatedError(syserr.ErrNotSupported, fmt.Sprintf("Received a currently unsupported batch message of type %d", hdr.NetFilterMsgType()))
		default:
			subErr = syserr.NewAnnotatedError(syserr.ErrInvalidArgument, fmt.Sprintf("Received a non-batch message type %d", hdr.NetFilterMsgType()))
		}

		if subErr != nil {
			log.Debugf("%s error: %s", hdr.NetFilterMsgType(), subErr)
			dumpError(hdr, ms, subErr.GetError())
		} else if hdr.Flags&linux.NLM_F_ACK > 0 {
			dumpAck(hdr, ms)
		}
	}

	return nil
}

// commitNftables commits the nftables instance to the stack.
func commitNftables(st *stack.Stack, nftCopy *nftables.NFTables) {
	nftCopy.SetGenID(nftCopy.GetGenID() + 1)
	st.SetNFTables(nftCopy)
}
