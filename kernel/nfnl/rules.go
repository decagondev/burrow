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

// rules.go - rules: NFT_MSG_NEWRULE (its expressions compiled by gVisor's nftables), GETRULE and the rule dump.
// Adapted from gVisor's pkg/sentry/socket/netlink/netfilter/protocol.go at
// the vendored version (nfnl.go says why and what changed); its functions
// keep gVisor's shapes, so they are longer than CODING_STANDARDS.md asks.
// Never touches a stack's tables but through the copy a batch holds or
// under the stack's nftables update lock. Docs: WAVE-41-oci-podman.md (S06).

import (
	"fmt"

	"gvisor.dev/gvisor/pkg/abi/linux"
	"gvisor.dev/gvisor/pkg/sentry/socket/netlink/nlmsg"
	"gvisor.dev/gvisor/pkg/syserr"
	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// maxExprs is the maximum number of expressions that can be specified
// See `NFT_RULE_MAXEXPRS` in kernel.
const maxExprs = 128

// newRule creates a new rule in the given chain.
func (p *handler) newRule(nft *nftables.NFTables, st *stack.Stack, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, msgFlags uint16, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	tabNameBytes, ok := attrs[linux.NFTA_RULE_TABLE]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_CHAIN_TABLE attribute is malformed or not found")
	}

	tab, err := nft.GetTable(family, tabNameBytes.String(), uint32(ms.PortID))
	if err != nil {
		return err
	}

	var chain *nftables.Chain
	if chainNameBytes, ok := attrs[linux.NFTA_RULE_CHAIN]; ok {
		chain, err = tab.GetChain(chainNameBytes.String())
		if err != nil {
			return err
		}
	} else if chainIDBytes, ok := attrs[linux.NFTA_RULE_CHAIN_ID]; ok {
		chainID, ok := chainIDBytes.Uint32()
		if !ok {
			return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_RULE_CHAIN_ID attribute is malformed or not found")
		}

		chain, err = tab.GetChainByID(nlmsg.NetToHostU32(chainID))
		if err != nil {
			return err
		}
	} else {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_RULE_CHAIN or NFTA_RULE_CHAIN_ID attribute is malformed or not found")
	}

	if chain.IsBound() {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: New rules cannot be added to bound chains")
	}

	var oldRule *nftables.Rule
	// NFTA_RULE_HANDLE is used in the replace case. NFTA_RULE_POSITION is used to
	// to insert before or after an existing rule.
	if handleBytes, ok := attrs[linux.NFTA_RULE_HANDLE]; ok {
		ruleHandle, ok := handleBytes.Uint64()
		if !ok {
			return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Rule handle attribute is malformed or not found")
		}

		rule, err := chain.GetRuleByHandle(nlmsg.NetToHostU64(ruleHandle))
		if err != nil {
			return err
		}

		if msgFlags&linux.NLM_F_EXCL != 0 {
			return syserr.NewAnnotatedError(syserr.ErrExists, fmt.Sprintf("Nftables: Rule handle %d already exists and NLM_F_EXCL is set", ruleHandle))
		}

		if msgFlags&linux.NLM_F_REPLACE == 0 {
			return syserr.NewAnnotatedError(syserr.ErrNotSupported, fmt.Sprintf("Nftables: Rule handle %d exists but NLM_F_REPLACE is not set", ruleHandle))
		}

		oldRule = rule
	} else {
		// Create or replace a rule.
		if msgFlags&linux.NLM_F_CREATE == 0 ||
			msgFlags&linux.NLM_F_REPLACE != 0 {
			return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Rule handle is not specified and NLM_F_CREATE is not set or NLM_F_REPLACE is set")
		}

		if posHandleBytes, ok := attrs[linux.NFTA_RULE_POSITION]; ok {
			posHandle, ok := posHandleBytes.Uint64()
			if !ok {
				return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Rule position attribute is malformed or not found")
			}

			oldRule, err = chain.GetRuleByHandle(nlmsg.NetToHostU64(posHandle))
			if err != nil {
				return err
			}
		} else if _, ok := attrs[linux.NFTA_RULE_POSITION_ID]; ok {
			// TODO - b/434244017: Support looking up rules via their position id.
			// ID is used for Linux's transaction system like stated above.
			return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Rule position id is not supported.")
		}
	}

	var exprInfos []nftables.ExprInfo
	if exprBytes, ok := attrs[linux.NFTA_RULE_EXPRESSIONS]; ok {
		exprInfos, err = nftables.ParseNestedExprs(nlmsg.AttrsView(exprBytes), maxExprs)
		if err != nil {
			return err
		}
	}

	rule := &nftables.Rule{}
	// TODO: b/434244017 - Support error-checking the size of the expressions.
	if udataBytes, ok := attrs[linux.NFTA_RULE_USERDATA]; ok {
		if err := rule.SetUserData(udataBytes); err != nil {
			return err
		}
	}

	// TODO: b/486197011 - Support uninitialized register verification in gvisor.
	// Should reject the rule if any of the registers are uninitialized.
	for _, exprInfo := range exprInfos {
		err = rule.AddOpFromExprInfo(nft, tab, exprInfo)
		// TODO - b/434244017: Create a copy of nftables structure when modifying the table.
		// Because we will create a copy of the table, no cleanup is necessary on the error case.
		// The table will simply be reverted to the original state.
		if err != nil {
			return err
		}
	}

	if chain.GetFlags()&linux.NFT_CHAIN_HW_OFFLOAD != 0 {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Hardware offload chains are not supported.")
	}

	// TODO - b/434244017: Support replace operations on rules.
	if msgFlags&linux.NLM_F_REPLACE != 0 {
		return syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Replace operations are not currently supported.")
	}

	if msgFlags&linux.NLM_F_APPEND != 0 {
		if oldRule != nil {
			err = chain.RegisterAfterExistingRule(rule, oldRule)
		} else {
			err = chain.RegisterRule(rule, -1)
		}
	} else {
		if oldRule != nil {
			err = chain.RegisterBeforeExistingRule(rule, oldRule)
		} else {
			err = chain.RegisterRule(rule, 0)
		}
	}
	if err != nil {
		return err
	}
	keepExprs(st, rule, exprInfos) // Burrow: for the dumps gVisor lacks (exprkeep.go)

	// Once we have a at least one rule registered on a base chain, nftables can
	// be called to potentially filter the packet.
	if !st.IsNFTablesConfigured() && chain.IsBaseChain() {
		st.SetNFTablesConfigured(true)
	}

	// TODO - b/434244017: Support validating the entire table before returning.
	return nil
}

// getRule returns the rule for the given family and message flags.
func (p *handler) getRule(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, msgFlags uint16, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	if (msgFlags & linux.NLM_F_DUMP) != 0 {
		return p.dumpRules(nft, attrs, family, ms)
	}

	tabName, ok := attrs[linux.NFTA_RULE_TABLE]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_TABLE attribute is malformed or not found")
	}

	// Any process can get any table.
	tab, err := nft.GetTable(family, tabName.String(), 0)
	if err != nil {
		return err
	}

	chainName, ok := attrs[linux.NFTA_RULE_CHAIN]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_CHAIN_NAME attribute is malformed or not found")
	}

	chain, err := tab.GetChain(chainName.String())
	if err != nil {
		return err
	}

	ruleHandleBytes, ok := attrs[linux.NFTA_RULE_HANDLE]
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: NFTA_RULE_HANDLE attribute is malformed or not found")
	}

	ruleHandle, ok := ruleHandleBytes.Uint64()
	if !ok {
		return syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Rule handle attribute is malformed or not found")
	}

	ruleHandle = nlmsg.NetToHostU64(ruleHandle)
	rule, err := chain.GetRuleByHandle(ruleHandle)
	if err != nil {
		return err
	}

	return p.fillRuleInfo(rule, ms)
}

// dumpRulesForFamily dumps all rules for a given family.
func (p *handler) dumpRulesForFamily(nft *nftables.NFTables, family stack.AddressFamily, tabName *string, chainName *string, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	// Linux allows rules to be retrieved for specific tables and chains via
	// attributes, unlike dump operations for tables and chains.
	// From linux/net/netfilter/nf_tables_api.c: nf_tables_dump_rules
	for _, tab := range tablesOf(nft, family) {
		if tabName != nil && tab.GetName() != *tabName {
			continue
		}

		for _, chain := range chainsOf(tab) {
			if chainName != nil && chain.GetName() != *chainName {
				continue
			}

			for _, rule := range chain.GetRules() {
				if err := p.fillRuleInfo(rule, ms); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// dumpRules dumps all rules for a given family or all families if the family
// is unspecified.
func (p *handler) dumpRules(nft *nftables.NFTables, attrs map[uint16]nlmsg.BytesView, family stack.AddressFamily, ms *nlmsg.MessageSet) *syserr.AnnotatedError {
	ms.Multi = true
	var tabName *string
	var chainName *string

	if tabNameBytes, ok := attrs[linux.NFTA_RULE_TABLE]; ok {
		attrName := tabNameBytes.String()
		tabName = &attrName
	}

	if chainNameBytes, ok := attrs[linux.NFTA_RULE_CHAIN]; ok {
		attrName := chainNameBytes.String()
		chainName = &attrName
	}
	if family != stack.Unspec {
		return p.dumpRulesForFamily(nft, family, tabName, chainName, ms)
	}

	for family := range stack.NumAFs {
		if err := p.dumpRulesForFamily(nft, family, tabName, chainName, ms); err != nil {
			return err
		}
	}
	return nil
}
