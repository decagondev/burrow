package seccomp

// compile.go - a profile as a classic BPF program: the arch checked
// first, x32's numbers sent to the default action, then one block per
// rule and call, in the profile's order (the first that matches decides,
// as libseccomp's tree does for profiles whose rules for one call share an
// action), and the default action last. Each block is
//
//	ld nr; jeq NR ? next : end-of-block
//	for each condition: ld the argument's halves and test them;
//	                    a failed test jumps to end-of-block
//	ret ACTION
//
// so every jump stays inside a block, far below cBPF's 255.

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// The seccomp and BPF numbers the compiler emits.
const (
	retKillProcess = 0x80000000
	retKillThread  = 0x00000000
	retTrap        = 0x00030000
	retErrno       = 0x00050000
	retTrace       = 0x7ff00000
	retLog         = 0x7ffc0000
	retAllow       = 0x7fff0000

	archX86_64 = 0xC000003E
	x32Bit     = 0x40000000

	bpfLdAbs = 0x20 // BPF_LD|BPF_W|BPF_ABS
	bpfJeq   = 0x15 // BPF_JMP|BPF_JEQ|BPF_K
	bpfJgt   = 0x25
	bpfJge   = 0x35
	bpfAnd   = 0x54 // BPF_ALU|BPF_AND|BPF_K
	bpfRet   = 0x06 // BPF_RET|BPF_K
)

// Insn is one struct sock_filter.
type Insn struct {
	Code   uint16
	Jt, Jf uint8
	K      uint32
}

// Bytes is prog as the kernel reads it.
func Bytes(prog []Insn) []byte {
	b := make([]byte, 8*len(prog))
	for i, in := range prog {
		binary.LittleEndian.PutUint16(b[8*i:], in.Code)
		b[8*i+2], b[8*i+3] = in.Jt, in.Jf
		binary.LittleEndian.PutUint32(b[8*i+4:], in.K)
	}
	return b
}

// Compile turns p into a program for env. Names the x86-64 table does not
// know are skipped, as libseccomp skips another arch's calls.
func Compile(p *Profile, env Env) ([]Insn, error) {
	def, err := action(p.DefaultAction, p.DefaultErrnoRet)
	if err != nil {
		return nil, err
	}
	prog := []Insn{
		{Code: bpfLdAbs, K: 4}, // arch
		{Code: bpfJeq, Jt: 1, K: archX86_64},
		{Code: bpfRet, K: retKillProcess},
		{Code: bpfLdAbs, K: 0}, // nr
		{Code: bpfJge, Jt: 0, Jf: 1, K: x32Bit},
		{Code: bpfRet, K: def},
	}
	for _, r := range p.Syscalls {
		if !r.applies(env) {
			continue
		}
		act, err := action(r.Action, r.ErrnoRet)
		if err != nil {
			return nil, err
		}
		nrs := []int{}
		for _, name := range r.Names {
			if nr, ok := Numbers[name]; ok {
				nrs = append(nrs, nr)
			}
		}
		sort.Ints(nrs)
		for _, nr := range nrs {
			b, err := block(uint32(nr), r.Args, act)
			if err != nil {
				return nil, err
			}
			prog = append(prog, b...)
		}
	}
	prog = append(prog, Insn{Code: bpfRet, K: def})
	if len(prog) > 4096 {
		return nil, fmt.Errorf("seccomp: %d instructions, more than BPF_MAXINSNS", len(prog))
	}
	return prog, nil
}

// block is one call's rule: fail is a jump to the instruction after it.
func block(nr uint32, args []Arg, act uint32) ([]Insn, error) {
	var body []Insn
	var exits []exitArm
	ld := func(off uint32) { body = append(body, Insn{Code: bpfLdAbs, K: off}) }
	test := func(code uint16, k uint32, failOnFalse bool) {
		exits = append(exits, exitArm{len(body), failOnFalse})
		body = append(body, Insn{Code: code, K: k})
	}
	for _, a := range args {
		if a.Index > 5 {
			return nil, fmt.Errorf("seccomp: argument %d", a.Index)
		}
		lo, hi := 16+8*uint32(a.Index), 16+8*uint32(a.Index)+4
		v := a.Value
		switch a.Op {
		case "SCMP_CMP_EQ":
			ld(hi)
			test(bpfJeq, uint32(v>>32), true)
			ld(lo)
			test(bpfJeq, uint32(v), true)
		case "SCMP_CMP_MASKED_EQ": // (arg & value) == valueTwo
			m, w := a.Value, a.ValueTwo
			ld(hi)
			body = append(body, Insn{Code: bpfAnd, K: uint32(m >> 32)})
			test(bpfJeq, uint32(w>>32), true)
			ld(lo)
			body = append(body, Insn{Code: bpfAnd, K: uint32(m)})
			test(bpfJeq, uint32(w), true)
		case "SCMP_CMP_LT", "SCMP_CMP_LE", "SCMP_CMP_GT", "SCMP_CMP_GE", "SCMP_CMP_NE":
			b, err := ordered(a.Op, hi, lo, v)
			if err != nil {
				return nil, err
			}
			base := len(body)
			for _, e := range b.exits {
				exits = append(exits, exitArm{base + e.at, e.onFalse})
			}
			body = append(body, b.insns...)
		default:
			return nil, fmt.Errorf("seccomp: op %q", a.Op)
		}
	}
	body = append(body, Insn{Code: bpfRet, K: act})
	// head: ld nr; jeq nr ? body : out
	out := []Insn{{Code: bpfLdAbs, K: 0}, {Code: bpfJeq, K: nr}}
	if len(body) > 255 {
		return nil, fmt.Errorf("seccomp: a rule of %d instructions", len(body))
	}
	out[1].Jf = uint8(len(body))
	for _, e := range exits { // a failed test jumps past the block's return
		to := len(body) - e.at - 1
		if e.onFalse {
			body[e.at].Jf = uint8(to)
		} else {
			body[e.at].Jt = uint8(to)
		}
	}
	return append(out, body...), nil
}

// exitArm is a test's jump that leaves its block when it fails: its false
// arm (onFalse) or its true one.
type exitArm struct {
	at      int
	onFalse bool
}

type orderedTest struct {
	insns []Insn
	exits []exitArm
}

// ordered is an unsigned 64-bit <, <=, >, >= or != of an argument against
// v: the high words decide unless they are equal, then the low words do.
// A jump to "pass" lands after the test (the next condition or the return).
func ordered(op string, hi, lo uint32, v uint64) (orderedTest, error) {
	vh, vl := uint32(v>>32), uint32(v)
	var t orderedTest
	exit := func(at int, onFalse bool) { t.exits = append(t.exits, exitArm{at, onFalse}) }
	if op == "SCMP_CMP_NE" { // fails only when both halves are equal
		t.insns = []Insn{
			{Code: bpfLdAbs, K: hi},
			{Code: bpfJeq, Jt: 0, Jf: 2, K: vh}, // high differs: pass
			{Code: bpfLdAbs, K: lo},
			{Code: bpfJeq, K: vl}, // equal: fail
		}
		exit(3, false)
		return t, nil
	}
	// a > v (GT), a >= v (GE); LT and LE are their negations
	strict := op == "SCMP_CMP_GT" || op == "SCMP_CMP_LE"
	low := uint16(bpfJge)
	if strict {
		low = bpfJgt
	}
	t.insns = []Insn{
		{Code: bpfLdAbs, K: hi},
		{Code: bpfJgt, K: vh},        // 1: high greater
		{Code: bpfJeq, Jt: 0, K: vh}, // 2: high equal: compare low; else high smaller
		{Code: bpfLdAbs, K: lo},      // 3
		{Code: low, K: vl},           // 4: low compare
	}
	ge := op == "SCMP_CMP_GT" || op == "SCMP_CMP_GE"
	if ge { // pass when greater: 1's true arm passes (to after 4), 2's false fails, 4's false fails
		t.insns[1].Jt = 3
		exit(2, true)
		exit(4, true)
	} else { // pass when not greater: 1's true fails, 2's false passes, 4's true fails
		t.insns[2].Jf = 2
		exit(1, false)
		exit(4, false)
	}
	return t, nil
}
