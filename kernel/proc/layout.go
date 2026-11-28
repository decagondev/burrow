package proc

// layout.go - where a program's regions go (W38-S05): one Layout per
// address space, chosen at execve and kept by fork (Mem.Layout). The fixed
// layout is Burrow's from W9-W37 (MEMORY_MAP.md's user space); a random
// one moves each region by pages from the kernel's generator, as Linux's
// randomize_va_space 2 does: the stack's top (and [vvar]/[vdso] above it)
// down by 28 bits of pages, the mmap base and a static PIE's or dynamic
// program's base up by 28, musl's loader by 27 within its own TiB, and
// brk's start by 13 (32 MiB) past the image. The ranges never meet, so no
// choice can overlap another. Never moves the Go kernel or the nucleus.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S05).

import (
	"encoding/binary"

	"burrow/kernel/random"
)

// Layout is an address space's bases.
type Layout struct {
	StackTop   uint64 // the stack ends here; [vvar] is the page at it, [vdso] above
	MmapBase   uint64 // mmap without an address grows up from here
	PIEBase    uint64 // an ET_DYN program's load address
	InterpBase uint64 // a dynamic program's loader
	BrkGap     uint64 // between the image's end and brk's start
}

const (
	stackRandBits  = 28
	mmapRandBits   = 28
	pieRandBits    = 28
	interpRandBits = 27
	brkRandBits    = 13
	interpRandBase = 0x7E00_0000_0000 // the loader's TiB when moved: below the stack's lowest top
)

// FixedLayout is the layout without randomness (ADDR_NO_RANDOMIZE, kargs
// norandmaps, host tests).
var FixedLayout = Layout{StackTop: StackTop, MmapBase: mmapBase, PIEBase: PIEBase, InterpBase: InterpBase}

// VdsoBase is where l's vDSO code starts (its data page is at StackTop).
func (l Layout) VdsoBase() uint64 { return l.StackTop + PageSize }

// RandomLayout draws a layout from the kernel's generator.
func RandomLayout() Layout {
	var b [40]byte
	random.Kernel.Read(b[:])
	pages := func(i, bits int) uint64 {
		return (binary.LittleEndian.Uint64(b[8*i:]) & (1<<bits - 1)) * PageSize
	}
	return Layout{
		StackTop:   StackTop - pages(0, stackRandBits),
		MmapBase:   mmapBase + pages(1, mmapRandBits),
		PIEBase:    PIEBase + pages(2, pieRandBits),
		InterpBase: interpRandBase + pages(3, interpRandBits),
		BrkGap:     pages(4, brkRandBits),
	}
}

// SetRandomize turns random layouts on for every later execve (cmd/kernel
// does unless kargs norandmaps); host tests keep the fixed one.
func (s *System) SetRandomize(on bool) { s.randomize.Store(on) }

// Randomizes says whether execve draws a random layout
// (/proc/sys/kernel/randomize_va_space: 2, else 0).
func (s *System) Randomizes() bool { return s.randomize.Load() }
