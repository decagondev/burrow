package i915

// runner7 carries out a Haswell ring's commands.
type runner7 struct {
	f     *fake7
	c     *class
	m     *ringModel
	hung  bool
	steps int
}

// turn is an engine at work until its ring is empty.
func (f *fake7) turn(c *class) {
	f.mu.Lock()
	defer f.mu.Unlock()
	x := &runner7{f: f, c: c, m: f.rings[c.base]}
	head := f.regs[c.base+ringHead]
	if f.regs[c.base+ringGfxMode]&gfxOwnAddresses == 0 || f.regs[c.base+ringDirValid] != dirAll || x.m.dir == 0 {
		f.wrong("%s: work for an engine without page tables", c.name)
	}
	for head != f.regs[c.base+ringTail] && !x.hung {
		start := f.regs[c.base+ringStart]
		n := x.ring(func(i int) uint32 {
			at := head + uint32(i)*4
			if at >= ringBytes7 {
				f.wrong("%s: a command crosses the ring's end", c.name)
				at -= ringBytes7
			}
			return loadWord(f.global7(start + at))
		})
		if f.regs[c.base+ringCtl]&ringValid == 0 {
			return // reset meanwhile
		}
		head = (head + uint32(n)*4) % ringBytes7
		f.regs[c.base+ringHead] = head
	}
	if !x.hung {
		x.m.busy = false
	}
}

// length is how many words a command has.
func length(cmd uint32) int {
	r, _ := ruleFor(cmd)
	if r.words != 0 {
		return r.words
	}
	return int(cmd&r.length) + 2
}

// ring does the kernel's own command at hand.
func (x *runner7) ring(w func(int) uint32) int {
	f, m, cmd := x.f, x.m, w(0)
	n := length(cmd)
	stalled := m.stalled
	m.stalled = false
	switch cmd >> miShift {
	case miNoop:
	case miUserIRQ >> miShift:
		m.quiet = false
		f.raise7(x.c)
	case miArbiter >> miShift:
		m.locked = cmd&stopYes == 0
	case miLoadRegs >> miShift:
		for i := 1; i+1 < n; i += 2 {
			f.load(w(i), w(i+1))
		}
	case miStoreReg7 >> miShift:
		storeWord(f.global7(w(2)), f.regs[w(1)])
	case miSetContext >> miShift:
		n = 2
		x.change(w(1))
		if w(2) != miNoop {
			f.wrong("MI_SET_CONTEXT without MI_NOOP after it")
		}
	case miStoreIndex >> miShift:
		storeWord(f.global7(f.regs[regStatusBlit]+w(1)), w(2))
	case miFlush >> miShift:
		if x.c.render {
			f.wrong("the copy engine's flush on the render engine")
		}
		m.quiet = m.quiet || cmd&flushTLB != 0
		if cmd&flushIndex != 0 {
			storeWord(f.global7(f.regs[regStatusBlit]+w(1)&^flushGlobal), w(2))
		}
	case miBatch7 >> miShift:
		if !m.quiet {
			f.wrong("%s: work before the engine forgot its addresses", x.c.name)
		}
		x.batch7(w(1), cmd&batchBound == 0)
	default:
		if cmd != pipeControl7 {
			f.wrong("%s: %#x in the ring", x.c.name, cmd)
			return n
		}
		m.stalled = w(1)&pcStall != 0
		m.flushed = m.flushed || w(1)&pcFlushAll == pcFlushAll
		if w(1)&pcStateInval != 0 && !stalled {
			f.wrong("the state cache emptied without a stop before it")
		}
		m.quiet = m.quiet || w(1)&pcTLB != 0
		if w(1)&pcNumber == pcNumber {
			storeWord(f.global7(w(2)), w(3))
		}
	}
	return n
}

// load is a command's write to a register.
func (f *fake7) load(reg, v uint32) {
	for base, m := range f.rings {
		switch reg {
		case base + ringDirBase:
			m.dir = v
		case base + ringSleep:
			f.regs[reg] = f.regs[reg]&^(v>>16) | v&(v>>16)
			return
		}
	}
	if reg == 0x2600 {
		f.rings[baseRender].numbers = v
	}
	f.regs[reg] = v
}

// A context's image, as far as the model has one.
const (
	imageNumbers = 40
	imageSaved   = 44
	savedMark    = 0x5AFED
)

// change saves the context there is and loads another.
func (x *runner7) change(v uint32) {
	f, m := x.f, x.m
	if !m.locked || f.regs[baseBlitter+ringSleep]&sleepNoMessage == 0 {
		f.wrong("another context while the engines may sleep or turn away")
	}
	if !m.flushed || v&contextGlobal == 0 {
		f.wrong("another context without a flush (%#x)", v)
	}
	m.flushed = false
	image := v &^ (pageBytes - 1)
	if m.context == image {
		f.wrong("the same context again")
	}
	if m.context != 0 {
		to := f.global7(m.context)
		if g := f.gpu.Load(); g != nil && &to[0] == &g.table.zeros.mem[0] {
			f.wrong("a state is saved to memory that was given back")
		}
		storeWord(to[imageNumbers:], m.numbers)
		storeWord(to[imageSaved:], savedMark)
	}
	if v&contextNoLoad == 0 {
		from := f.global7(image)
		if loadWord(from[imageSaved:]) != savedMark {
			f.wrong("a context without state is loaded")
		}
		m.numbers = loadWord(from[imageNumbers:])
	}
	m.context = image
}

// batch7 runs a batch until its end.
func (x *runner7) batch7(va uint32, trusted bool) {
	f := x.f
	for !x.hung {
		if x.steps++; x.steps > maxSteps {
			x.hung = true
			return
		}
		at := va
		w := func(i int) uint32 {
			if trusted {
				return loadWord(f.global7(at + uint32(i)*4))
			}
			return loadWord(f.own7(x.m, at+uint32(i)*4))
		}
		cmd := w(0)
		if cmd == miBatchEnd {
			return
		}
		if _, known := ruleFor(cmd); !known {
			x.hung = true // it says nothing
			return
		}
		va += uint32(length(cmd)) * 4
		switch cmd >> miShift {
		case miBatch7 >> miShift:
			va = w(1)
			if trusted {
				f.wrong("a trusted batch goes on elsewhere")
			}
		case miStore7 >> miShift:
			if cmd&globalAddr == 0 {
				storeWord(f.own7(x.m, w(2)), w(3))
			} else if trusted {
				f.wrong("a program writes to the kernel's memory")
			}
		case miLoadRegs >> miShift:
			if trusted { // else it is nothing
				f.load(w(1), w(2))
			}
		case miStoreReg7 >> miShift:
			if trusted {
				v := f.regs[w(1)]
				if w(1) == 0x2600 {
					v = x.m.numbers
				}
				storeWord(f.own7(x.m, w(2)), v)
			}
		}
	}
}
