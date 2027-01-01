package i915

// maxSteps in one turn: more is work that never ends.
const maxSteps = 200_000

// runner carries out commands.
type runner struct {
	f     *fakeChip
	c     *class
	root  uint64
	image uint32
	hung  bool
	steps int
	depth int
}

// command does the one at hand and says how many words it was.
func (x *runner) command(w func(int) uint32) int {
	if x.steps++; x.steps > maxSteps {
		x.hung = true
		return 1
	}
	cmd := w(0)
	n := 1
	if op := cmd >> 23; op >= 0x10 {
		n = int(cmd&0xFF) + 2
	}
	switch {
	case cmd&^(1<<8) == miBatch:
		x.batch(uint64(w(2))<<32 | uint64(w(1)))
	case cmd>>23 == miStore>>23 && cmd&globalAddr == 0:
		b := x.f.own(x.root, uint64(w(2))<<32|uint64(w(1)), true)
		storeWord(b, w(3))
	case cmd == pipeControl && w(1)&pcWrite != 0 && w(1)&pcGlobal != 0:
		storeWord(x.f.global(w(2)), w(4))
	case cmd == miFlush+1|flushStore && w(1)&flushGlobal != 0:
		storeWord(x.f.global(w(1)&^flushGlobal), w(3))
	case cmd>>23 == miLoadRegs>>23 && x.depth == 0:
		for i := 1; i+1 < n; i += 2 {
			x.f.regs[w(i)] = w(i + 1)
		}
	case cmd == 0xDEADBEEF:
		x.f.regs[x.c.base+ringErrors] = errInstruction
		x.f.raise(x.c, irqError)
		x.f.mu.Lock()
		x.hung = true
	case cmd == miUserIRQ:
		x.f.raise(x.c, irqUser)
		x.f.mu.Lock()
	}
	return n
}

// batch runs a batch until its end.
func (x *runner) batch(va uint64) {
	x.depth++
	for !x.hung {
		at := va
		w := func(i int) uint32 {
			return loadWord(x.f.own(x.root, at+uint64(i)*4, false))
		}
		if w(0) == miBatchEnd {
			break
		}
		if w(0)&^(1<<8) == miBatch { // a jump, not a call
			if x.steps++; x.steps > maxSteps {
				x.hung = true
			}
			va = uint64(w(2))<<32 | uint64(w(1))
			continue
		}
		va += uint64(x.command(w)) * 4
	}
	x.depth--
}
