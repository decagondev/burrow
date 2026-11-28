// Package seccomp is seccomp's filters (W38-S02): classic BPF programs
// over struct seccomp_data, checked by Linux's rules (kernel/seccomp.c's
// seccomp_check_filter and bpf_check_classic) and run by an interpreter,
// and a chain of them whose strictest answer wins. Pure: it reads no
// memory but a Data it is handed, and knows nothing of processes. Never
// accepts a program Linux would refuse, nor runs one it has not checked.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S02).
package seccomp

import (
	"encoding/binary"
	"errors"
)

// Insn is one struct sock_filter.
type Insn struct {
	Code   uint16
	Jt, Jf uint8
	K      uint32
}

// InsnBytes is a struct sock_filter's size.
const InsnBytes = 8

// Decode reads n instructions from b (n*8 bytes, little-endian).
func Decode(b []byte) []Insn {
	out := make([]Insn, len(b)/InsnBytes)
	for i := range out {
		e := b[i*InsnBytes:]
		out[i] = Insn{binary.LittleEndian.Uint16(e), e[2], e[3], binary.LittleEndian.Uint32(e[4:])}
	}
	return out
}

// Classic BPF's fields (include/uapi/linux/bpf_common.h, filter.h).
const (
	clsLD, clsLDX, clsST, clsSTX, clsALU, clsJMP, clsRET, clsMISC = 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07

	sizeW            = 0x00
	modeIMM, modeABS = 0x00, 0x20
	modeMEM, modeLEN = 0x60, 0x80
	srcK, srcX       = 0x00, 0x08
	aluAdd, aluSub   = 0x00, 0x10
	aluMul, aluDiv   = 0x20, 0x30
	aluOr, aluAnd    = 0x40, 0x50
	aluLsh, aluRsh   = 0x60, 0x70
	aluNeg, aluMod   = 0x80, 0x90
	aluXor           = 0xa0
	jmpJA, jmpJEQ    = 0x00, 0x10
	jmpJGT, jmpJGE   = 0x20, 0x30
	jmpJSET          = 0x40
	retK, retA       = 0x00, 0x10
	miscTAX, miscTXA = 0x00, 0x80
	memWords         = 16 // BPF_MEMWORDS
	MaxInsns         = 4096
	maxPathInsns     = 32768 // MAX_INSNS_PER_PATH: a chain's total, each filter counting 4 more
	DataBytes        = 64    // sizeof(struct seccomp_data)
)

var (
	ErrInvalid = errors.New("seccomp: invalid filter") // EINVAL
	ErrTooLong = errors.New("seccomp: chain too long") // ENOMEM
)

// allowed is seccomp_check_filter's list of instructions, plus the loads it
// rewrites (BPF_LD|BPF_W|BPF_ABS inside seccomp_data, BPF_LEN).
var allowed = func() map[uint16]bool {
	m := map[uint16]bool{
		clsLD | sizeW | modeABS: true, clsLD | sizeW | modeLEN: true, clsLDX | sizeW | modeLEN: true,
		clsRET | retK: true, clsRET | retA: true,
		clsLD | modeIMM: true, clsLDX | modeIMM: true, clsMISC | miscTAX: true, clsMISC | miscTXA: true,
		clsLD | modeMEM: true, clsLDX | modeMEM: true, clsST: true, clsSTX: true,
		clsALU | aluNeg: true, clsJMP | jmpJA: true,
	}
	for _, op := range []uint16{aluAdd, aluSub, aluMul, aluDiv, aluOr, aluAnd, aluLsh, aluRsh, aluMod, aluXor} {
		m[clsALU|op|srcK], m[clsALU|op|srcX] = true, true
	}
	for _, op := range []uint16{jmpJEQ, jmpJGT, jmpJGE, jmpJSET} {
		m[clsJMP|op|srcK], m[clsJMP|op|srcX] = true, true
	}
	return m
}()

// Check refuses what Linux refuses: an empty or too long program, an
// instruction off the list, a load outside seccomp_data or unaligned, a
// constant division by zero, a jump out of the program, a scratch word
// out of range or read before any path wrote it, and a last instruction
// that is not a return.
func Check(prog []Insn) error {
	n := len(prog)
	if n == 0 || n > MaxInsns {
		return ErrInvalid
	}
	for i, in := range prog {
		switch {
		case !allowed[in.Code]:
			return ErrInvalid
		case in.Code == clsLD|sizeW|modeABS && (in.K >= DataBytes || in.K&3 != 0):
			return ErrInvalid
		case (in.Code == clsALU|aluDiv|srcK || in.Code == clsALU|aluMod|srcK) && in.K == 0:
			return ErrInvalid
		case in.Code&0x07 == clsJMP && in.Code != clsJMP|jmpJA && (i+1+int(in.Jt) >= n || i+1+int(in.Jf) >= n):
			return ErrInvalid
		case in.Code == clsJMP|jmpJA && uint64(i)+1+uint64(in.K) >= uint64(n):
			return ErrInvalid
		case (in.Code == clsLD|modeMEM || in.Code == clsLDX|modeMEM || in.Code == clsST || in.Code == clsSTX) && in.K >= memWords:
			return ErrInvalid
		}
	}
	if prog[n-1].Code&0x07 != clsRET {
		return ErrInvalid
	}
	return checkStores(prog)
}

// checkStores is check_load_and_stores: a scratch word must be written on
// every path before it is read. Jumps go forward only, so one pass over
// the program carries each instruction's "written" set to its targets.
func checkStores(prog []Insn) error {
	const all = 1<<memWords - 1
	in := make([]uint16, len(prog)) // words valid on every path reaching i
	for i := range in {
		in[i] = all
	}
	in[0] = 0
	for i, x := range prog {
		w := in[i]
		switch x.Code {
		case clsST, clsSTX:
			w |= 1 << x.K
		case clsLD | modeMEM, clsLDX | modeMEM:
			if w&(1<<x.K) == 0 {
				return ErrInvalid
			}
		}
		flow := func(to int) { in[to] &= w }
		switch {
		case x.Code&0x07 == clsRET:
		case x.Code == clsJMP|jmpJA:
			flow(i + 1 + int(x.K))
		case x.Code&0x07 == clsJMP:
			flow(i + 1 + int(x.Jt))
			flow(i + 1 + int(x.Jf))
		default:
			flow(i + 1)
		}
	}
	return nil
}
