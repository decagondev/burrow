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

// chains.go - chains: NFT_MSG_NEWCHAIN (a new chain or an update of one) and adding it to its table.
// Adapted from gVisor's pkg/sentry/socket/netlink/netfilter/protocol.go at
// the vendored version (nfnl.go says why and what changed); its functions
// keep gVisor's shapes, so they are longer than CODING_STANDARDS.md asks.
// Never touches a stack's tables but through the copy a batch holds or
// under the stack's nftables update lock. Docs: WAVE-41-oci-podman.md (S06).

import (
	"fmt"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/atomicbitops"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/syserr"
	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// updateChain updates an existing chain.
// Ref: net/netfilter/nf_tables_api.c:nf_tables_updchain()
func (p *handler) updateChain(nft *nftables.NFTables, tab *nftables.Table, chain *nftables.Chain, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, flags uint16, policy uint8, updateFlags uint32) *syserr.AnnotatedError {
	cf := uint32(chain.GetFlags())
	if cf&linux.NFT_CHAIN_BINDING != 0 {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "cannot update binding chains")
	}
	if flags&linux.NLM_F_EXCL != 0 {
		return syserr.NewAnnotatedError(syserr.ErrExists, fmt.Sprintf("chain with handle: %d already exists and NLM_F_EXCL is set", chain.GetHandle()))
	}
	if flags&linux.NLM_F_REPLACE != 0 {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, fmt.Sprintf("chain with handle: %d already exists and NLM_F_REPLACE is not supported", chain.GetHandle()))
	}
	isBaseChain := chain.IsBaseChain()
	if isBaseChain {
		updateFlags |= linux.NFT_CHAIN_BASE
	}
	if cf^updateFlags != 0 {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "updating chain flags is not supported")
	}

	// Only base chains support the hook attribute.
	if hookDataBytes, ok := attrs[linux.NFTA_CHAIN_HOOK]; ok {
		if !isBaseChain {
			return syserr.NewAnnotatedError(syserr.ErrExists, "hook attribute specified for regular chain")
		}

		updateBCInfo, err := p.chainParseHook(family, nlmsg.AttrsView(hookDataBytes), attrs)
		if err != nil {
			return err
		}

		bcInfo := chain.GetBaseChainInfo()
		if bcInfo.LinuxHookNum != updateBCInfo.LinuxHookNum || bcInfo.Priority.GetValue() != updateBCInfo.Priority.GetValue() || bcInfo.BcType != updateBCInfo.BcType {
			return syserr.NewAnnotatedError(syserr.ErrExists, "updating hook, priority, or type of existing base chain is not supported")
		}
	}

	// Ref: net/netfilter/nf_tables_api.c:nft_stats_alloc()
	if countersBytes, ok := attrs[linux.NFTA_CHAIN_COUNTERS]; ok {
		if !chain.IsBaseChain() {
			return syserr.NewAnnotatedError(syserr.ErrNotSupported, "chain counters attribute specified for non-base chain")
		}
		counter, err := nftables.ParseChainCounter(countersBytes)
		if err != nil {
			return err
		}
		chain.SetCounter(counter)
	}

	newNameBytes, updateName := attrs[linux.NFTA_CHAIN_NAME]
	// Chain rename logic.
	if updateName && nftables.HasAttr(linux.NFTA_CHAIN_HANDLE, attrs) {
		newName := newNameBytes.String()
		if err := tab.RenameChain(chain, newName); err != nil {
			return err
		}
	}

	// Update base chain policy.
	if nftables.HasAttr(linux.NFTA_CHAIN_POLICY, attrs) {
		if err := chain.SetPolicy(policy); err != nil {
			return err
		}
	}

	return nil
}

// newChain creates a new chain for the given family.
func (p *handler) newChain(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, flags uint16, ms *nlmsg.MessageSet) (*nftables.Chain, *syserr.AnnotatedError) {
	tabNameBytes, ok := attrs[linux.NFTA_TABLE_NAME]
	if !ok {
		return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Table name attribute is malformed or not found")
	}

	tab, err := nft.GetTable(family, tabNameBytes.String(), uint32(ms.PortID))
	if err != nil {
		return nil, err
	}

	chain, err := getChain(tab, attrs)
	// NFTA_CHAIN_ID must exist if name and handle attributes are not set.
	if chain == nil && err == nil && !nftables.HasAttr(linux.NFTA_CHAIN_ID, attrs) {
		return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain handle or name attribute is malformed or not found")
	}

	// If the chain is not found, that means we are creating a completely new chain.
	if err != nil && err.GetError() != syserr.ErrNoFileOrDir {
		return nil, err
	}

	// Default policy is NF_ACCEPT.
	var policy uint8 = linux.NF_ACCEPT
	if policyBytes, ok := attrs[linux.NFTA_CHAIN_POLICY]; ok {
		if chain != nil && !chain.IsBaseChain() {
			return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Chain policy attribute is not supported for non-base chains")
		}

		if chain == nil && !nftables.HasAttr(linux.NFTA_CHAIN_HOOK, attrs) {
			return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Chain policy attribute is not supported for new chains without a hook")
		}
		policyData, ok := policyBytes.Uint32()

		if !ok {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain policy attribute is malformed or not found")
		}

		// The policy attribute is purposely truncated here to be one byte in size.
		// From net/netfilter/nf_tables_api.c:nf_tables_newchain
		policy = uint8(nlmsg.NetToHostU32(policyData))

		if policy != linux.NF_DROP && policy != linux.NF_ACCEPT {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, fmt.Sprintf("Nftables: Chain policy attribute %d is an invalid value", policy))
		}
	}

	var chainFlags uint32 = 0
	if chainFlagBytes, ok := attrs[linux.NFTA_CHAIN_FLAGS]; ok {
		flagData, ok := chainFlagBytes.Uint32()
		if !ok {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain flags attribute is malformed or not found")
		}
		chainFlags = nlmsg.NetToHostU32(flagData)
	} else if chain != nil {
		// If NFTA_CHAIN_FLAGS is not provided in a chain update request,
		// use the existing chain's flags.
		chainFlags = uint32(chain.GetFlags())
	}

	if chainFlags & ^linux.NFT_CHAIN_FLAGS != 0 {
		return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Chain flags set are not supported")
	}

	// Update the chain if it exists.
	if chain != nil {
		// Kernel returns different error codes based on when the hooks are parsed.
		// Ref: net/netfilter/nf_tables_api.c:nft_chain_parse_hook()
		if hookDataBytes, ok := attrs[linux.NFTA_CHAIN_HOOK]; ok {
			if !chain.IsBaseChain() {
				return nil, syserr.NewAnnotatedError(syserr.ErrExists, "hook attribute specified for regular chain")
			}
			updateBCInfo, err := p.chainParseHook(family, nlmsg.AttrsView(hookDataBytes), attrs)
			if err != nil {
				return nil, err
			}
			bcInfo := chain.GetBaseChainInfo()
			if bcInfo.LinuxHookNum != updateBCInfo.LinuxHookNum || bcInfo.Priority.GetValue() != updateBCInfo.Priority.GetValue() {
				return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "updating hook or priority of existing base chain is not supported")
			}
		}
		return chain, p.updateChain(nft, tab, chain, attrs, family, flags, policy, chainFlags)
	}

	return p.addChain(nft, attrs, tab, family, policy, chainFlags)
}

// getChain returns a chain if it exists.
func getChain(tab *nftables.Table, attrs map[uint16]nlmsg.BytesView) (*nftables.Chain, *syserr.AnnotatedError) {
	var chain *nftables.Chain
	var err *syserr.AnnotatedError
	// Not using Chain-ID to search as the chain-id is only used
	// for referring a chain in a rule or a verdict map.
	// Ref: net/netfilter/nf_tables_api.c:nft_chain_lookup_byid()
	if chainHandleBytes, ok := attrs[linux.NFTA_CHAIN_HANDLE]; ok {
		chainHandle, ok := chainHandleBytes.Uint64()
		if !ok {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain handle attribute is malformed or not found")
		}

		chain, err = tab.GetChainByHandle(nlmsg.NetToHostU64(chainHandle))
		if err != nil {
			return nil, err
		}
	} else if chainNameBytes, ok := attrs[linux.NFTA_CHAIN_NAME]; ok {
		chainName := chainNameBytes.String()
		chain, err = tab.GetChain(chainName)
		// Only continue if the error is that the chain does not exist.
		if err != nil {
			return nil, err
		}
	}
	return chain, nil
}

var chainCounter atomicbitops.Uint64

// addChain adds a chain to a table.
func (p *handler) addChain(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, tab *nftables.Table, family stack.AddressFamily, policy uint8, chainFlags uint32) (*nftables.Chain, *syserr.AnnotatedError) {
	var bcInfo *nftables.BaseChainInfo
	var err *syserr.AnnotatedError
	if hookDataBytes, ok := attrs[linux.NFTA_CHAIN_HOOK]; ok {
		if chainFlags&linux.NFT_CHAIN_BINDING != 0 {
			return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Chain binding attribute is not supported for chains with a hook")
		}

		bcInfo, err = p.chainParseHook(family, nlmsg.AttrsView(hookDataBytes), attrs)
		if err != nil {
			return nil, err
		}
		chainFlags |= linux.NFT_CHAIN_BASE
	} else {
		if chainFlags&linux.NFT_CHAIN_BASE != 0 {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain base attribute is invalid for chains without a hook")
		}
		if chainFlags&linux.NFT_CHAIN_HW_OFFLOAD != 0 {
			return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Chain hardware offload attribute is not supported for chains without a hook")
		}
	}

	var counter *nftables.ChainCounter
	// For regular non-base chains, nft_addchain ignores NFTA_CHAIN_COUNTERS.
	if countersBytes, ok := attrs[linux.NFTA_CHAIN_COUNTERS]; ok && bcInfo != nil {
		var err *syserr.AnnotatedError
		counter, err = nftables.ParseChainCounter(countersBytes)
		if err != nil {
			return nil, err
		}
	}

	var name string
	if nameBytes, ok := attrs[linux.NFTA_CHAIN_NAME]; ok {
		name = nameBytes.String()
	} else {
		if chainFlags&linux.NFT_CHAIN_BINDING == 0 {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Chain name attribute is not found and chain binding is not set")
		}
		name = fmt.Sprintf("__chain%d", chainCounter.Add(1))
	}

	var udata []byte
	if udataAttr, ok := attrs[linux.NFTA_CHAIN_USERDATA]; ok {
		udata = udataAttr
	}

	chain, err := nft.AddChainToTable(tab, name, bcInfo, "" /* comment */, true /* errorOnDuplicate */, chainFlags, udata, policy)
	if err != nil {
		return nil, err
	}

	if counter != nil {
		chain.SetCounter(counter)
	}

	// Register the chain ID if it is set.
	// The userspace can use the chain ID for other requests
	// in the same Netlink batch.
	chainID, ok := nftables.AttrNetToHost[uint32](linux.NFTA_CHAIN_ID, attrs)
	if !ok {
		return chain, nil
	}
	tab.RegisterChainID(chainID, chain)
	return chain, nil
}
