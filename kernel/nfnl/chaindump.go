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

// chaindump.go - chains: GETCHAIN, the chain dump, DELCHAIN/DESTROYCHAIN.
// Adapted from gVisor's pkg/sentry/socket/netlink/netfilter/protocol.go at
// the vendored version (nfnl.go says why and what changed); its functions
// keep gVisor's shapes, so they are longer than CODING_STANDARDS.md asks.
// Never touches a stack's tables but through the copy a batch holds or
// under the stack's nftables update lock. Docs: WAVE-41-oci-podman.md (S06).

import (
	"fmt"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/log"
	"gvisor.dev/gvisor/pkg/marshal/primitive"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/syserr"
	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// getChain fills the message set with information about a chain.
func (p *handler) getChain(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, msgFlags uint16, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	if (msgFlags & linux.NLM_F_DUMP) != 0 {
		return dumpChains(nft, family, ms)
	}

	tabNameBytes, ok := attrs[linux.NFTA_CHAIN_TABLE]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_CHAIN_TABLE attribute is malformed or not found")
	}

	tabName := tabNameBytes.String()

	// Tables can be retrieved by anybody, so we pass in 0 for the port id.
	// From net/netfilter/nf_tables_api.c:nf_tables_getchain
	tab, err := nft.GetTable(family, tabName, 0)
	if err != nil {
		return err
	}

	chainNameBytes, ok := attrs[linux.NFTA_CHAIN_NAME]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_CHAIN_NAME attribute is malformed or not found")
	}

	chainName := chainNameBytes.String()
	chain, err := tab.GetChain(chainName)
	if err != nil {
		return err
	}

	return fillChainInfo(chain, ms)
}

// getBaseChainHookInfo creates a NFTA_CHAIN_HOOK attribute with all the
// corresponding nested attributes.
func getBaseChainHookInfo(chain *nftables.Chain, m *nlmsg.Message) *syserr.AnnotatedError {
	baseChainInfo := chain.GetBaseChainInfo()
	var nestedAttrs nlmsg.NestedAttr

	nestedAttrs.PutAttr(linux.NFTA_HOOK_HOOKNUM, nlmsg.PutU32(baseChainInfo.LinuxHookNum))
	nestedAttrs.PutAttr(linux.NFTA_HOOK_PRIORITY, nlmsg.PutU32(uint32(baseChainInfo.Priority.GetValue())))

	if isNetDevHook(chain.GetAddressFamily(), baseChainInfo.LinuxHookNum) {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Netdev basechains or basechains attached to Ingress or Egress are not currently supported for getting")
	}

	m.PutNestedAttr(linux.NFTA_CHAIN_HOOK, nestedAttrs)
	return nil
}

// dumpChainsForFamily populates the message set with information about all
// chains for a specific address family.
func dumpChainsForFamily(nft *nftables.NFTables, family stack.AddressFamily, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	for _, tab := range tablesOf(nft, family) {
		for _, chain := range chainsOf(tab) {
			if err := fillChainInfo(chain, ms); err != nil {
				return err
			}
		}
	}
	return nil
}

// dumpChains populates the message set with information about all chains for
// a given address family or all address families if the family is unspecified.
func dumpChains(nft *nftables.NFTables, family stack.AddressFamily, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	ms.Multi = true
	if family != stack.Unspec {
		return dumpChainsForFamily(nft, family, ms)
	}

	for family := range stack.NumAFs {
		if err := dumpChainsForFamily(nft, family, ms); err != nil {
			return err
		}
	}

	return nil
}

// fillChainInfo populates the message set with information about a chain.
func fillChainInfo(chain *nftables.Chain, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	m := ms.AddMessage(linux.NetlinkMessageHeader{
		Type: uint16(linux.NFNL_SUBSYS_NFTABLES)<<8 | uint16(linux.NFT_MSG_NEWCHAIN),
	})

	m.Put(&linux.NetFilterGenMsg{
		Family:  uint8(nftables.AfProtocol(chain.GetAddressFamily())),
		Version: uint8(linux.NFNETLINK_V0),
		// Unused, set to 0.
		ResourceID: uint16(0),
	})
	m.PutAttrString(linux.NFTA_CHAIN_TABLE, chain.GetTable().GetName())
	m.PutAttrString(linux.NFTA_CHAIN_NAME, chain.GetName())
	m.PutAttr(linux.NFTA_CHAIN_HANDLE, nlmsg.PutU64(chain.GetHandle()))

	if chain.IsBaseChain() {
		err := getBaseChainHookInfo(chain, m)
		if err != nil {
			return err
		}

		baseChainInfo := chain.GetBaseChainInfo()
		m.PutAttr(linux.NFTA_CHAIN_POLICY, nlmsg.PutU32(uint32(baseChainInfo.PolicyBoolToValue())))
		m.PutAttrString(linux.NFTA_CHAIN_TYPE, baseChainInfo.BcType.String())

		// Ref: net/netfilter/nf_tables_api.c:nft_dump_stats()
		if counter := chain.Counter(); counter != nil {
			var nestedAttrs nlmsg.NestedAttr
			bytes, packets := counter.Value()
			nestedAttrs.PutAttr(linux.NFTA_COUNTER_PACKETS, nlmsg.PutU64(packets))
			nestedAttrs.PutAttr(linux.NFTA_COUNTER_BYTES, nlmsg.PutU64(bytes))
			m.PutNestedAttr(linux.NFTA_CHAIN_COUNTERS, nestedAttrs)
		}
	}

	chainFlags := chain.GetFlags()
	if chainFlags != 0 {
		m.PutAttr(linux.NFTA_CHAIN_FLAGS, nlmsg.PutU32(uint32(chainFlags)))
	}

	m.PutAttr(linux.NFTA_CHAIN_USE, nlmsg.PutU32(uint32(chain.GetChainUse())))
	if chain.HasUserData() {
		m.PutAttr(linux.NFTA_CHAIN_USERDATA, primitive.AsByteSlice(chain.GetUserData()))
	}

	return nil
}

// deleteChain deletes a chain from a table.
func (p *handler) deleteChain(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, msgFlags uint16, msgType linux.NfTableMsgType, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	tabNameBytes, ok := attrs[linux.NFTA_TABLE_NAME]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_TABLE_NAME attribute is malformed or not found")
	}

	tab, err := nft.GetTable(family, tabNameBytes.String(), uint32(ms.PortID))
	if err != nil {
		return err
	}

	chain, err := getChain(tab, attrs)
	if err != nil {
		if err.GetError() == syserr.ErrNoFileOrDir && msgType == linux.NFT_MSG_DESTROYCHAIN {
			return nil
		}
		return err
	}
	if chain == nil {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain not found")
	}

	chainFlags := chain.GetFlags()
	if chainFlags&linux.NFT_CHAIN_BINDING != 0 {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Chains with binding cannot be deleted")
	}

	if nftables.HasAttr(linux.NFTA_CHAIN_HOOK, attrs) {
		if msgType == linux.NFT_MSG_DESTROYCHAIN && chainFlags&linux.NFT_CHAIN_HW_OFFLOAD != 0 {
			return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Hardware offload chains cannot be deleted")
		}

		if chain.IsBaseChain() {
			// TODO: b/434243967 - Support deleting netdev basechains.
			if isNetDevHook(family, chain.GetBaseChainInfo().LinuxHookNum) {
				return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Netdev basechains or basechains attached to Ingress or Egress are not currently supported for deleting")
			}
		}
	}

	if msgFlags&linux.NLM_F_NONREC != 0 && chain.GetChainUse() != 0 {
		return syserr.NewAnnotatedError(syserr.ErrBusy, fmt.Sprintf("Nftables: Non-recursive delete on a chain with use > 0 is not supported. Chain %s has chain use %d", chain.GetName(), chain.GetChainUse()))
	}

	// Check if the chain is in use by jumps or goto.
	if chain.GetChainUse() > 0 {
		return syserr.NewAnnotatedError(syserr.ErrBusy, fmt.Sprintf("Nftables: Deleting a chain with chain use > 0 is not supported. Chain %s has chain use %d", chain.GetName(), chain.GetChainUse()))
	}

	// We don't worry about whether a delete operation succeeded or not, rather
	// only that the chain is gone.
	deleted, err := nft.DeleteChainFromTable(tab, chain.GetName())
	if !deleted {
		log.Debugf("Failed to delete chain %s, err: %v", chain.GetName(), err)
	}
	return nil
}
