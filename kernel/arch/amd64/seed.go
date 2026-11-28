//go:build burrow

package amd64

// seed.go - entropy from the CPU for kernel/random (W14-S03; W37-S01):
// RDSEED when CPUID says the CPU has it, else RDRAND, and TSC jitter
// always, all condensed by SHA-256 into 32 bytes. It only gathers: it
// never keeps state or gives bytes to programs (kernel/random does).
// Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"crypto/sha256"
	"encoding/binary"
)

// Implemented in seed_amd64.s.
func cpuid(leaf, sub uint32) (a, b, c, d uint32)
func rdrand() (v uint64, ok bool)
func rdseed() (v uint64, ok bool)
func rdtsc() uint64

// CPUID runs the instruction for a leaf and subleaf (/proc/cpuinfo, W23-S01).
func CPUID(leaf, sub uint32) (a, b, c, d uint32) { return cpuid(leaf, sub) }

const (
	cpuidRDRAND   = 1 << 30 // CPUID.1:ECX
	cpuidRDSEED   = 1 << 18 // CPUID.(7,0):EBX
	hwTries       = 64      // RDSEED may say "not yet" for a while; Intel's advice for RDRAND is 10
	hwWords       = 8       // 512 bits from the CPU each time
	jitterSamples = 256     // TSC deltas around a little work, mixed in always
)

// Entropy returns 32 bytes and the strongest source that gave all of
// hwWords: "RDSEED", "RDRAND", or "TSC jitter" when the CPU gave neither.
func Entropy() (seed [32]byte, source string) {
	h := sha256.New()
	var w [8]byte
	source = "TSC jitter"
	_, _, ecx, _ := cpuid(1, 0)
	max, _, _, _ := cpuid(0, 0)
	ebx7 := uint32(0)
	if max >= 7 {
		_, ebx7, _, _ = cpuid(7, 0)
	}
	if ebx7&cpuidRDSEED != 0 && gather(h, rdseed) {
		source = "RDSEED"
	} else if ecx&cpuidRDRAND != 0 && gather(h, rdrand) {
		source = "RDRAND"
	}
	prev := rdtsc()
	x := prev
	for i := 0; i < jitterSamples; i++ {
		for j := 0; j < 16; j++ { // a little work whose time varies
			x = x*6364136223846793005 + 1442695040888963407
		}
		now := rdtsc()
		binary.LittleEndian.PutUint64(w[:], now-prev^x)
		h.Write(w[:])
		prev = now
	}
	h.Sum(seed[:0])
	return seed, source
}

// gather writes hwWords from f into h; false if any word failed hwTries times.
func gather(h interface{ Write([]byte) (int, error) }, f func() (uint64, bool)) bool {
	var w [8]byte
	for i := 0; i < hwWords; i++ {
		v, ok := uint64(0), false
		for try := 0; !ok && try < hwTries; try++ {
			v, ok = f()
		}
		if !ok {
			return false
		}
		binary.LittleEndian.PutUint64(w[:], v)
		h.Write(w[:])
	}
	return true
}
