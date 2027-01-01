package i915

import (
	"syscall"
	"testing"
)

// TestInspect: one of every kind of thing the lists say.
func TestInspect(t *testing.T) {
	const addr = 0x1000000
	lrm, lrr := uint32(0x29<<23|1), uint32(0x2A<<23|1)
	for _, c := range []struct {
		name  string
		words []uint32
		ok    bool
		err   error
	}{
		{"nothing", []uint32{}, false, syscall.EINVAL},
		{"the end", []uint32{miBatchEnd, 0xFFFFFFFF}, true, nil},
		{"a command longer than the rest", []uint32{miLoadRegs | 1, 0x2600}, false, syscall.EINVAL},
		{"loads a number", []uint32{miLoadRegs | 1, 0x2600, 1, miBatchEnd}, true, nil},
		{"loads two, the second not allowed", []uint32{miLoadRegs | 3, 0x2600, 1, 0x2244, 1, miBatchEnd}, false, nil},
		{"loads the page tables' place", []uint32{miLoadRegs | 1, 0x2228, 1, miBatchEnd}, false, nil},
		{"the register's name has more bits", []uint32{miLoadRegs | 1, 0x80002600, 1, miBatchEnd}, true, nil},
		{"lets atomics into the L3", []uint32{miLoadRegs | 1, 0xB038, 0, miBatchEnd}, true, nil},
		{"and keeps them out", []uint32{miLoadRegs | 1, 0xB038, 1 << 27, miBatchEnd}, true, nil},
		{"and changes something else", []uint32{miLoadRegs | 1, 0xB038, 1 << 26, miBatchEnd}, false, nil},
		{"the same of the units", []uint32{miLoadRegs | 1, 0xE49C, 1<<22 | 1<<6, miBatchEnd}, true, nil},
		{"and something else", []uint32{miLoadRegs | 1, 0xE49C, 1 << 23, miBatchEnd}, false, nil},
		{"from memory", []uint32{lrm, 0xB038, addr, miBatchEnd}, false, nil},
		{"from a register", []uint32{lrr, 0x2600, 0xB038, miBatchEnd}, false, nil},
		{"to memory", []uint32{miStoreReg7, 0xB038, addr, miBatchEnd}, true, nil},
		{"a number from memory", []uint32{lrm, 0x2608, addr, miBatchEnd}, true, nil},
		{"from the kernel's memory", []uint32{lrm | globalAddr, 0x2608, addr, miBatchEnd}, false, nil},
		{"to the kernel's", []uint32{miStoreReg7 | globalAddr, 0x2358, addr, miBatchEnd}, false, nil},
		{"a word to the kernel's", []uint32{miStore7 | globalAddr, 0, addr, 1, miBatchEnd}, false, nil},
		{"a word", []uint32{miStore7, 0, addr, 1, miBatchEnd}, true, nil},
		{"another batch", []uint32{miBatch7, addr, miBatchEnd}, false, nil},
		{"another context", []uint32{miSetContext, addr, miBatchEnd}, false, nil},
		{"a flush that writes", []uint32{pipeControl7 | 1, pcWrite, addr, 0, 0, miBatchEnd}, true, nil},
		{"to the kernel's memory", []uint32{pipeControl7 | 1, pcWrite | pcGlobal, addr, 0, 0, miBatchEnd}, false, nil},
		{"that bit without a write", []uint32{pipeControl7 | 1, pcGlobal, addr, 0, 0, miBatchEnd}, true, nil},
		{"to a register", []uint32{pipeControl7 | 1, pcRegister, 0x2244, 0, 0, miBatchEnd}, false, nil},
		{"and interrupts", []uint32{pipeControl7 | 1, pcNotify, 0, 0, 0, miBatchEnd}, false, nil},
		{"threads that may use registers", []uint32{0x70000000 | 6, 0, 1 << 3, 0, 0, 0, 0, 0, miBatchEnd}, false, nil},
		{"threads that may not", []uint32{0x70000000 | 6, 0, 0, 0, 0, 0, 0, 0, miBatchEnd}, true, nil},
		{"a command in no list", []uint32{0x78050005, 0, 0, 0, 0, 0, 0, miBatchEnd}, true, nil},
		{"the video engine's", []uint32{0x50000000, 0, miBatchEnd}, false, syscall.EINVAL},
	} {
		if ok, err := inspect(c.words); ok != c.ok || err != c.err {
			t.Errorf("%s: %v, %v", c.name, ok, err)
		}
	}
	for cmd, r := range miRules {
		if (r.words == 0) == (r.length == 0) {
			t.Errorf("command %#x has no length, or two", cmd)
		}
	}
	// what the first work does is harmless by these lists
	b := &buffer{pg: []page{{mem: make([]byte, pageBytes)}}}
	nullState(b)
	words := make([]uint32, pageBytes/4)
	for i := range words {
		words[i] = b.get(i * 4)
	}
	if ok, err := inspect(words); !ok || err != nil {
		t.Errorf("the first work: %v, %v", ok, err)
	}
}
