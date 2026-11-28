package seccomp

// run.go - the interpreter over seccomp_data, the actions, and a chain of
// filters (a thread's stack of them; a fork's child shares its parent's).

import "encoding/binary"

// Data is struct seccomp_data.
type Data struct {
	NR   int32
	Arch uint32
	IP   uint64
	Args [6]uint64
}

// ArchX86_64 is AUDIT_ARCH_X86_64, the only arch Burrow serves.
const ArchX86_64 = 0xC000003E

func (d *Data) bytes() [DataBytes]byte {
	var b [DataBytes]byte
	le := binary.LittleEndian
	le.PutUint32(b[0:], uint32(d.NR))
	le.PutUint32(b[4:], d.Arch)
	le.PutUint64(b[8:], d.IP)
	for i, a := range d.Args {
		le.PutUint64(b[16+8*i:], a)
	}
	return b
}

// Return values (include/uapi/linux/seccomp.h).
const (
	RetKillProcess = 0x80000000
	RetKillThread  = 0x00000000
	RetTrap        = 0x00030000
	RetErrno       = 0x00050000
	RetUserNotif   = 0x7fc00000
	RetTrace       = 0x7ff00000
	RetLog         = 0x7ffc0000
	RetAllow       = 0x7fff0000
	RetActionFull  = 0xffff0000
	RetData        = 0x0000ffff
)

// Action is ret's action, its data cleared.
func Action(ret uint32) uint32 { return ret & RetActionFull }

// stricter says whether a is a stricter answer than b: Linux compares the
// actions as signed numbers (KILL_PROCESS is the most negative).
func stricter(a, b uint32) bool { return int32(Action(a)) < int32(Action(b)) }

// Known says whether Linux knows action (SECCOMP_GET_ACTION_AVAIL; USER_NOTIF
// is Linux's but not Burrow's).
func Known(action uint32) bool {
	switch action {
	case RetKillProcess, RetKillThread, RetTrap, RetErrno, RetTrace, RetLog, RetAllow:
		return true
	}
	return false
}

// Run is prog's answer for d. prog must have passed Check. A division by
// a zero X ends the program with 0 (KILL_THREAD), as Linux's conversion of
// classic BPF does.
func Run(prog []Insn, d *Data) uint32 {
	raw := d.bytes()
	var a, x uint32
	var mem [memWords]uint32
	for pc := 0; pc < len(prog); pc++ {
		in := prog[pc]
		src := in.K
		if in.Code&srcX != 0 && (in.Code&0x07 == clsALU || in.Code&0x07 == clsJMP) {
			src = x
		}
		switch in.Code & 0x07 {
		case clsLD:
			switch in.Code {
			case clsLD | sizeW | modeABS:
				a = binary.LittleEndian.Uint32(raw[in.K:])
			case clsLD | sizeW | modeLEN:
				a = DataBytes
			case clsLD | modeIMM:
				a = in.K
			case clsLD | modeMEM:
				a = mem[in.K]
			}
		case clsLDX:
			switch in.Code {
			case clsLDX | sizeW | modeLEN:
				x = DataBytes
			case clsLDX | modeIMM:
				x = in.K
			case clsLDX | modeMEM:
				x = mem[in.K]
			}
		case clsST:
			mem[in.K] = a
		case clsSTX:
			mem[in.K] = x
		case clsALU:
			var div bool
			a, div = alu(in.Code&0xf0, a, src)
			if div {
				return 0
			}
		case clsJMP:
			if in.Code == clsJMP|jmpJA {
				pc += int(in.K)
			} else if jump(in.Code&0xf0, a, src) {
				pc += int(in.Jt)
			} else {
				pc += int(in.Jf)
			}
		case clsRET:
			if in.Code == clsRET|retA {
				return a
			}
			return in.K
		case clsMISC:
			if in.Code == clsMISC|miscTAX {
				x = a
			} else {
				a = x
			}
		}
	}
	return 0 // Check makes the last instruction a return
}

// alu is one ALU operation; div is true for a division by zero.
func alu(op uint16, a, v uint32) (uint32, bool) {
	switch op {
	case aluAdd:
		return a + v, false
	case aluSub:
		return a - v, false
	case aluMul:
		return a * v, false
	case aluDiv, aluMod:
		if v == 0 {
			return 0, true
		}
		if op == aluDiv {
			return a / v, false
		}
		return a % v, false
	case aluOr:
		return a | v, false
	case aluAnd:
		return a & v, false
	case aluLsh:
		return a << (v & 31), false
	case aluRsh:
		return a >> (v & 31), false
	case aluNeg:
		return -a, false
	case aluXor:
		return a ^ v, false
	}
	return a, false
}

func jump(op uint16, a, v uint32) bool {
	switch op {
	case jmpJEQ:
		return a == v
	case jmpJGT:
		return a > v
	case jmpJGE:
		return a >= v
	case jmpJSET:
		return a&v != 0
	}
	return false
}

// Filter is one installed program and the chain below it (the filters
// installed before it); immutable once made, so threads share it.
type Filter struct {
	prog    []Insn
	prev    *Filter
	Log     bool      // SECCOMP_FILTER_FLAG_LOG: its non-allow answers are recorded
	NeedsIP bool      // the program reads instruction_pointer
	count   int       // filters in the chain, this one included
	insns   int       // the chain's MAX_INSNS_PER_PATH count
	allow   allowBits // calls the chain allows whatever their arguments (cache.go)
}

// Push puts prog (checked by the caller with Check) on top of prev.
func Push(prev *Filter, prog []Insn, log bool) (*Filter, error) {
	f := &Filter{prog: prog, prev: prev, Log: log, count: 1, insns: len(prog) + 4}
	for _, in := range prog {
		if in.Code == clsLD|sizeW|modeABS && in.K >= 8 && in.K < 16 {
			f.NeedsIP = true
		}
	}
	if prev != nil {
		f.count += prev.count
		f.insns += prev.insns
		f.NeedsIP = f.NeedsIP || prev.NeedsIP
	}
	if f.insns > maxPathInsns {
		return nil, ErrTooLong
	}
	f.prepare()
	return f, nil
}

// Count is how many filters the chain holds (/proc's Seccomp_filters).
func (f *Filter) Count() int {
	if f == nil {
		return 0
	}
	return f.count
}

// Descends says whether f is anc or was pushed on top of it (TSYNC's test).
func (f *Filter) Descends(anc *Filter) bool {
	for g := f; ; g = g.prev {
		if g == anc {
			return true
		}
		if g == nil {
			return false
		}
	}
}

// Decide runs every filter of the chain, newest first, and returns the
// strictest answer (on a tie the newest's data) and the filter that gave it.
func (f *Filter) Decide(d *Data) (uint32, *Filter) {
	if f.Allowed(d) {
		return RetAllow, nil
	}
	ret, by := uint32(RetAllow), (*Filter)(nil)
	for g := f; g != nil; g = g.prev {
		if r := Run(g.prog, d); by == nil || stricter(r, ret) {
			ret, by = r, g
		}
	}
	return ret, by
}
