package i915

// parser.go - reading a program's commands before the chip does, on
// Haswell (Linux's i915_cmd_parser.c). Without privilege the chip there
// carries out less than programs need: it turns every command that loads a
// register into nothing. So the driver copies a batch to where the program
// cannot change it any more, reads the copy word by word, and if all it
// does is harmless has the chip run it with privilege. What is not harmless
// runs as it is, without. Must never let a command through that reaches the
// kernel's own addresses or a register that is not in the list.

import "syscall"

// inspect says whether the commands may run with privilege. EINVAL: they
// are no commands at all.
func inspect(words []uint32) (bool, error) {
	for len(words) > 0 {
		if words[0] == miBatchEnd {
			return true, nil
		}
		r, known := ruleFor(words[0])
		if !known {
			return false, syscall.EINVAL
		}
		n := r.words
		if n == 0 {
			n = int(words[0]&r.length) + 2
		}
		if n > len(words) {
			return false, syscall.EINVAL
		}
		if !r.allows(words[:n]) {
			return false, nil
		}
		words = words[n:]
	}
	return false, syscall.EINVAL // it has no end
}

// ruleFor finds a command's; one that has none is let through, by the
// length its kind has.
func ruleFor(cmd uint32) (rule, bool) {
	const kindShift, mi, pipeline, subShift, media = 29, 0, 3, 27, 2
	switch cmd >> kindShift {
	case mi:
		if r, ok := miRules[cmd>>miShift]; ok {
			return r, true
		}
		return rule{length: 0x3F}, true
	case pipeline:
		if r, ok := pipeRules[cmd>>pipeShift]; ok {
			return r, true
		}
		if cmd>>subShift&3 == media {
			return rule{length: 0xFFFF}, true
		}
		return rule{length: 0xFF}, true
	}
	return rule{}, false
}

func (r *rule) allows(cmd []uint32) bool {
	switch r.do {
	case refuse:
		return false
	case registers:
		if !r.registersOf(cmd) {
			return false
		}
	}
	for _, b := range r.bits {
		if b.at < len(cmd) && b.when != 0 && cmd[b.at]&b.when == 0 {
			continue
		}
		if b.at >= len(cmd) || cmd[b.at]&b.bits != 0 {
			return false
		}
	}
	return true
}

// registersOf looks at every register a command names.
func (r *rule) registersOf(cmd []uint32) bool {
	const names = 0x7FFFFC
	step := r.step
	if step == 0 {
		step = len(cmd)
	}
	for i := r.at; i < len(cmd); i += step {
		fixed, ok := allowed7[cmd[i]&names]
		if !ok {
			return false
		}
		if fixed == 0 || cmd[0]>>miShift == miStoreReg7>>miShift {
			continue
		}
		immediate := cmd[0]>>miShift == miLoadRegs>>miShift
		if !immediate || i+1 >= len(cmd) || cmd[i+1]&uint32(fixed) != 0 {
			return false
		}
	}
	return true
}

// shadow is a batch the program cannot reach: o's n bytes from start, in
// the kernel's addresses. ok is false when it must run without privilege
// from where it is, and there is no shadow then.
func (g *GPU) shadow(read func([]byte, int64) (int, error), start int64, n int) (b *buffer, ok bool, err error) {
	raw := make([]byte, n)
	if got, err := read(raw, start); err != nil || got != n {
		return nil, false, syscall.EINVAL
	}
	words := make([]uint32, n/4)
	for i := range words {
		words[i] = le.Uint32(raw[i*4:])
	}
	if ok, err = inspect(words); !ok || err != nil {
		return nil, false, err
	}
	pages := 1
	for pages*pageBytes < n+lineBytes { // a few sizes, so that they are used again
		pages *= 2
	}
	if b, err = g.table.make(pages); err != nil {
		return nil, false, syscall.ENOMEM
	}
	for i, v := range words {
		b.put(i*4, v)
	}
	return b, true, nil
}
