package nfnl

// order.go - dumps in Linux's order (W41-S06): Linux keeps tables and
// chains on lists in the order they were made, and `nft list` prints them
// as dumped; gVisor keeps them in maps, so a dump here walks them sorted by
// handle, which grows with each one made. Never changes the tables.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S06).

import (
	"slices"

	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// tablesOf are family's tables, oldest first.
func tablesOf(nft *nftables.NFTables, family stack.AddressFamily) []*nftables.Table {
	var out []*nftables.Table
	for _, t := range nft.GetAddressFamilyTables(family) {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *nftables.Table) int { return cmpHandle(a.GetHandle(), b.GetHandle()) })
	return out
}

// chainsOf are tab's chains, oldest first.
func chainsOf(tab *nftables.Table) []*nftables.Chain {
	var out []*nftables.Chain
	for _, c := range tab.GetChains() {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b *nftables.Chain) int { return cmpHandle(a.GetHandle(), b.GetHandle()) })
	return out
}

func cmpHandle(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
