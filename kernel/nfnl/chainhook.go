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

// chainhook.go - chains: a base chain's hook (its family, hook number, priority, device).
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

// chainParseHook parses the hook attributes and returns a complete
// BaseChainInfo.
func (p *handler) chainParseHook(family stack.AddressFamily, hdata nlmsg.AttrsView, attrs map[uint16]nlmsg.BytesView) (*nftables.BaseChainInfo, *syserr.AnnotatedError) {
	hookAttrs, ok := nftables.NfParse(hdata)
	if !ok {
		return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Failed to parse hook attributes")
	}

	var hookInfo nftables.HookInfo

	if !nftables.HasAttr(linux.NFTA_HOOK_HOOKNUM, hookAttrs) || !nftables.HasAttr(linux.NFTA_HOOK_PRIORITY, hookAttrs) {
		return nil, syserr.NewAnnotatedError(syserr.ErrNoFileOrDir, "Nftables: Hook attributes HOOK_HOOKNUM and/or HOOK_PRIORITY are not found")
	}

	// These attributes are known to exist after the previous check.
	if hookNumBytes, ok := hookAttrs[linux.NFTA_HOOK_HOOKNUM]; ok {
		hookNum, ok := hookNumBytes.Uint32()
		if !ok {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Hook attributes HOOK_HOOKNUM is malformed or not found")
		}
		hookInfo.HookNum = nlmsg.NetToHostU32(hookNum)
	}

	if priorityBytes, ok := hookAttrs[linux.NFTA_HOOK_PRIORITY]; ok {
		priority, ok := priorityBytes.Uint32()
		if !ok {
			return nil, syserr.NewAnnotatedError(syserr.ErrInvalidArgument, "Nftables: Hook attributes HOOK_PRIORITY is malformed or not found")
		}
		hookInfo.Priority = int32(nlmsg.NetToHostU32(priority))
	}

	// All families default to filter type.
	hookInfo.ChainType = nftables.BaseChainTypeFilter

	if chainTypeBytes, ok := attrs[linux.NFTA_CHAIN_TYPE]; ok {
		// TODO - b/434243967: Support base chain types other than filter.
		switch chainType := chainTypeBytes.String(); chainType {
		case "filter":
			hookInfo.ChainType = nftables.BaseChainTypeFilter
		case "route":
			hookInfo.ChainType = nftables.BaseChainTypeRoute
		case "nat":
			hookInfo.ChainType = nftables.BaseChainTypeNat
		default:
			return nil, syserr.NewAnnotatedError(syserr.ErrNoFileOrDir, fmt.Sprintf("Nftables: Unknown chain type not found: %s", chainType))
		}
	}

	// Check whether the chain type is supported for the given hook number and
	// family.
	if !nftables.ValidLinuxHook(family, hookInfo.ChainType, hookInfo.HookNum) {
		return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Hook attributes HOOK_HOOKNUM is invalid for the given family and chain type")
	}

	if hookInfo.ChainType == nftables.BaseChainTypeNat && hookInfo.Priority <= linux.NF_IP_PRI_CONNTRACK {
		return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Hook attributes HOOK_PRIORITY is invalid for chain type NAT")
	}

	var netDevName string
	if isNetDevHook(family, hookInfo.HookNum) {
		// TODO: b/434243967 - Support chains for the netdev family.
		return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Netdev hooks are not currently supported")
	}

	if nftables.HasAttr(linux.NFTA_HOOK_DEV, hookAttrs) || nftables.HasAttr(linux.NFTA_HOOK_DEVS, hookAttrs) {
		return nil, syserr.NewAnnotatedError(syserr.ErrNotSupported, "Nftables: Hook attributes DEV and DEVS are not supported for non-netdev hooks")
	}

	stackHook, err := nftables.StackHook(family, hookInfo.HookNum)
	if err != nil {
		return nil, err
	}

	baseChainInfo := &nftables.BaseChainInfo{
		Hook:         stackHook,
		LinuxHookNum: hookInfo.HookNum,
		BcType:       hookInfo.ChainType,
		Priority:     nftables.NewIntPriority(int(hookInfo.Priority)),
		Device:       netDevName,
	}

	return baseChainInfo, nil
}
