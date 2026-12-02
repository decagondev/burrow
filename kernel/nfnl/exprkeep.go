package nfnl

// exprkeep.go - expressions gVisor cannot dump (W41-S06): its nat, range,
// byteorder, rt and last expressions answer Dump with nothing, so `nft
// list` would print a DNAT rule as a bare "snat" and `nft -j -f` of its
// own listing would fail. Each rule's expressions are kept as NEWRULE sent
// them, by stack, table, chain and handle, and a dump puts back the kept
// attributes of an expression whose Dump is empty; for these expressions
// that is what Linux dumps (nft writes them in the kernel's own form).
// Never answers for an expression whose name differs from the one kept;
// a namespace's closed stack is forgotten (Forget), never kept alive.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S06).

import (
	"sync"

	"gvisor.dev/gvisor/pkg/tcpip/nftables"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

type ruleKey struct {
	family       stack.AddressFamily
	table, chain string
	handle       uint64
}

type keptExpr struct {
	name string
	data []byte
}

var (
	keptMu sync.Mutex
	kept   = map[*stack.Stack]map[ruleKey][]keptExpr{}
)

func keyOf(r *nftables.Rule) ruleKey {
	c := r.GetChain()
	return ruleKey{r.GetAddressFamily(), c.GetTable().GetName(), c.GetName(), r.GetHandle()}
}

// Forget drops what was kept for st, whose namespace is gone.
func Forget(st *stack.Stack) {
	keptMu.Lock()
	delete(kept, st)
	keptMu.Unlock()
}

// keepExprs keeps the expressions a new rule was made from.
func keepExprs(st *stack.Stack, r *nftables.Rule, infos []nftables.ExprInfo) {
	out := make([]keptExpr, len(infos))
	for i, e := range infos {
		out[i] = keptExpr{e.ExprName, append([]byte(nil), e.ExprData...)}
	}
	keptMu.Lock()
	if kept[st] == nil {
		kept[st] = map[ruleKey][]keptExpr{}
	}
	kept[st][keyOf(r)] = out
	keptMu.Unlock()
}

// keptData is the i'th expression of r as it was sent, if it is named name.
func keptData(st *stack.Stack, r *nftables.Rule, i int, name string) []byte {
	keptMu.Lock()
	exprs := kept[st][keyOf(r)]
	keptMu.Unlock()
	if i >= len(exprs) || exprs[i].name != name {
		return nil
	}
	return exprs[i].data
}
