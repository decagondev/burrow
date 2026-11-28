package pledge

// compile.go - a promise set as a classic BPF program (W38-S04): the arch
// first, then each allowed call as `jeq nr; ret ALLOW`, then each ruled
// call's block (its deny tests, then the requests it allows), and the
// refusal last. Every jump is forward and short: a block is a few dozen
// instructions. Never emits a program kernel/seccomp's Check would refuse.

import (
	"sort"

	"burrow/kernel/seccomp"
)

const (
	ldAbs   = 0x20 // BPF_LD|BPF_W|BPF_ABS
	aluAndK = 0x54 // BPF_ALU|BPF_AND|BPF_K
	jeqK    = 0x15
	jsetK   = 0x45
	ret     = 0x06

	offNR, offArch = 0, 4
	enosys         = 38
)

type op int

const (
	opEq   op = iota // deny if A&mask == k
	opNe             // deny if A&mask != k
	opSet            // deny if A&mask != 0
	opHigh           // deny if the argument's high word is not 0
)

type test struct {
	arg     int
	mask, k uint32
	op      op
}

// block is a ruled call's tests: deny ones in order, then (only) an
// allowed value among anyOf, else the refusal.
type block struct {
	denies []test
	anyOf  []test
	only   bool
}

func (b *block) deny(arg int, mask uint32, o op, k uint32) {
	b.denies = append(b.denies, test{arg: arg, mask: mask, k: k, op: o})
}
func (b *block) denyHigh(arg int) { b.denies = append(b.denies, test{arg: arg, op: opHigh}) }
func (b *block) allow(arg int, mask, v uint32) {
	b.anyOf = append(b.anyOf, test{arg: arg, mask: mask, k: v})
}

// Deny is what a refused call gets: a kill, or ENOSYS under "error".
func Deny(s Set) uint32 {
	if s&Error != 0 {
		return seccomp.RetErrno | enosys
	}
	return seccomp.RetKillProcess
}

// Compile is s's program.
func Compile(s Set) []seccomp.Insn {
	deny := Deny(s)
	p := []seccomp.Insn{
		{Code: ldAbs, K: offArch},
		{Code: jeqK, Jt: 1, K: seccomp.ArchX86_64},
		{Code: ret, K: deny},
		{Code: ldAbs, K: offNR},
	}
	for _, nr := range Allowed(s) {
		p = append(p, seccomp.Insn{Code: jeqK, Jf: 1, K: uint32(nr)}, seccomp.Insn{Code: ret, K: seccomp.RetAllow})
	}
	for _, r := range ruled {
		b := r.block(s)
		if b == nil {
			continue
		}
		body := b.emit(deny)
		p = append(p, seccomp.Insn{Code: jeqK, Jf: uint8(len(body)), K: uint32(r.nr)})
		p = append(p, body...)
	}
	return append(p, seccomp.Insn{Code: ret, K: deny})
}

// Allowed are the calls s allows whatever their arguments, sorted.
func Allowed(s Set) []int {
	seen := map[int]bool{}
	for _, nr := range always {
		seen[nr] = true
	}
	for bit, list := range calls {
		if s&bit != 0 {
			for _, nr := range list {
				seen[nr] = true
			}
		}
	}
	for _, r := range ruled { // a ruled call is never also plain
		delete(seen, r.nr)
	}
	out := make([]int, 0, len(seen))
	for nr := range seen {
		out = append(out, nr)
	}
	sort.Ints(out)
	return out
}

// emit is b's body; it ends with ret ALLOW then ret deny, and reloads the
// call number before leaving by neither (it never falls through).
func (b *block) emit(deny uint32) []seccomp.Insn {
	var p []seccomp.Insn
	var toDeny []int // jumps (index, which field) to patch to the refusal
	var toAllow []int
	for _, t := range b.denies {
		if t.op == opHigh {
			p = append(p, seccomp.Insn{Code: ldAbs, K: uint32(20 + 8*t.arg)})
			toDeny = append(toDeny, len(p))
			p = append(p, seccomp.Insn{Code: jeqK, K: 0}) // jf -> deny
			continue
		}
		p = append(p, seccomp.Insn{Code: ldAbs, K: uint32(16 + 8*t.arg)})
		switch t.op {
		case opSet:
			toDeny = append(toDeny, len(p))
			p = append(p, seccomp.Insn{Code: jsetK, K: t.mask}) // jt -> deny
		default:
			if t.mask != 0xFFFFFFFF {
				p = append(p, seccomp.Insn{Code: aluAndK, K: t.mask})
			}
			toDeny = append(toDeny, len(p))
			p = append(p, seccomp.Insn{Code: jeqK, K: t.k})
		}
	}
	for _, t := range b.anyOf {
		p = append(p, seccomp.Insn{Code: ldAbs, K: uint32(16 + 8*t.arg)})
		if t.mask != 0xFFFFFFFF {
			p = append(p, seccomp.Insn{Code: aluAndK, K: t.mask})
		}
		toAllow = append(toAllow, len(p))
		p = append(p, seccomp.Insn{Code: jeqK, K: t.k}) // jt -> allow
	}
	if b.only {
		p = append(p, seccomp.Insn{Code: ret, K: deny})
	}
	allowAt := len(p)
	p = append(p, seccomp.Insn{Code: ret, K: seccomp.RetAllow})
	denyAt := len(p)
	p = append(p, seccomp.Insn{Code: ret, K: deny})
	for _, i := range toAllow {
		p[i].Jt = uint8(allowAt - i - 1)
	}
	for k, i := range toDeny {
		d := uint8(denyAt - i - 1)
		switch t := b.denies[k]; t.op {
		case opEq, opSet:
			p[i].Jt = d
		default: // opNe, opHigh: equal goes on, anything else is refused
			p[i].Jf = d
		}
	}
	return p
}

// Lacks is the first promise that, added to s, would allow call nr with
// arguments a (Needs's answer when no one promise would): what a refusal
// says the process lacked.
func Lacks(s Set, nr int, a [6]uint64) string {
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64, Args: a}
	for i, n := range names {
		p := Set(1) << i
		if s&p == 0 && seccomp.Run(Compile(s|p), &d) == seccomp.RetAllow {
			return n
		}
	}
	return Needs(nr)
}
