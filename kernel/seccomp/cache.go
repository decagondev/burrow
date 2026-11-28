package seccomp

// cache.go - the calls a chain allows whatever their arguments, found when
// a filter is pushed (Linux's seccomp_cache_prepare, since 5.11): the
// program is run with only the arch and the number known, and if it
// returns ALLOW without reading an argument or the instruction pointer,
// that number is allowed without running the chain again. Docker's
// profile is a thousand instructions long; most calls a program makes
// then cost one bit test.

// cacheNRs is how many call numbers the cache covers (Linux's x86-64
// numbers end below 512).
const cacheNRs = 512

type allowBits [cacheNRs / 64]uint64

// constAllow says whether prog returns ALLOW for nr on x86-64 without
// reading anything but the number and the arch.
func constAllow(prog []Insn, nr uint32) bool {
	var a, x uint32
	for pc := 0; pc < len(prog); pc++ {
		in := prog[pc]
		switch in.Code {
		case clsLD | sizeW | modeABS:
			switch in.K {
			case 0:
				a = nr
			case 4:
				a = ArchX86_64
			default:
				return false // an argument or the instruction pointer
			}
		case clsLD | sizeW | modeLEN:
			a = DataBytes
		case clsLD | modeIMM:
			a = in.K
		case clsLDX | modeIMM:
			x = in.K
		case clsLDX | sizeW | modeLEN:
			x = DataBytes
		case clsMISC | miscTAX:
			x = a
		case clsMISC | miscTXA:
			a = x
		case clsJMP | jmpJA:
			pc += int(in.K)
		case clsRET | retK:
			return Action(in.K) == RetAllow
		case clsRET | retA:
			return Action(a) == RetAllow
		default:
			switch {
			case in.Code&0x07 == clsJMP:
				v := in.K
				if in.Code&srcX != 0 {
					v = x
				}
				if jump(in.Code&0xf0, a, v) {
					pc += int(in.Jt)
				} else {
					pc += int(in.Jf)
				}
			case in.Code&0x07 == clsALU:
				v := in.K
				if in.Code&srcX != 0 {
					v = x
				}
				var div bool
				if a, div = alu(in.Code&0xf0, a, v); div {
					return false
				}
			default:
				return false // scratch memory: not worth following
			}
		}
	}
	return false
}

// prepare fills f's bits: allowed by f and by every filter below it.
func (f *Filter) prepare() {
	for nr := range uint32(cacheNRs) {
		if (f.prev == nil || f.prev.allows(int32(nr))) && constAllow(f.prog, nr) {
			f.allow[nr/64] |= 1 << (nr % 64)
		}
	}
}

// allows says whether the chain allows nr on x86-64 whatever its
// arguments.
func (f *Filter) allows(nr int32) bool {
	return nr >= 0 && nr < cacheNRs && f.allow[nr/64]&(1<<(nr%64)) != 0
}

// Allowed says whether d is allowed without running the chain: x86-64, a
// number the cache knows.
func (f *Filter) Allowed(d *Data) bool { return d.Arch == ArchX86_64 && f.allows(d.NR) }
