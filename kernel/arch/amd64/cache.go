//go:build burrow

package amd64

// cache.go - for the one reader of memory that does not look in the
// processor's caches: a graphics chip's screen (W61-S09). Nothing else may
// need this; devices on the bus see the caches (ADR-0011). Docs:
// docs/04-plan/waves/WAVE-61-bare-metal.md.

// Implemented in cache_amd64.s.
func flushPage(page uintptr)
func flushPageOpt(page uintptr)

const cpuidCLFLUSHOPT = 1 << 23 // CPUID.(7,0):EBX

// FlushFrames writes back what any processor's cache holds of the 4 KiB
// pages of RAM at frames.
func FlushFrames(frames []uint64) {
	flush := flushPage
	if most, _, _, _ := cpuid(0, 0); most >= 7 {
		if _, b, _, _ := cpuid(7, 0); b&cpuidCLFLUSHOPT != 0 {
			flush = flushPageOpt
		}
	}
	base := PhysmapBase()
	for _, pa := range frames {
		flush(base + uintptr(pa))
	}
}
