// Package syscpu is /sys/devices/system/cpu and node (W44-S04): the CPUs
// online and their caches, and one memory node, as Linux writes them. The
// runtimes size themselves from these files: .NET counts
// cpu/possible and online and sizes its GC's generations from
// cpu0/cache/index*/size and level; HotSpot and libnuma read node/. The
// caches are CPUID's deterministic cache leaf (4, or AMD's 0x8000001D),
// decoded here from the raw registers so it is host-tested with tables;
// the caller passes the instruction. Every CPU is described alike (they
// are under QEMU), and a cache's sharers are CPUs numbered together in
// groups of the size CPUID gives. Never names a CPU that is not online,
// never a second node. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S04).
package syscpu

import (
	"fmt"
	"strings"
)

// CPUIDFunc runs CPUID for a leaf and subleaf.
type CPUIDFunc func(leaf, sub uint32) (a, b, c, d uint32)

// Cache is one level and kind of cache, as CPUID describes it.
type Cache struct {
	Level      int
	Type       string // Linux's names: Data, Instruction, Unified
	LineBytes  int
	Partitions int
	Ways       int
	Sets       int
	SharedBy   int // logical CPUs sharing one
}

// SizeBytes is the cache's capacity.
func (c Cache) SizeBytes() int { return c.Ways * c.Partitions * c.LineBytes * c.Sets }

const (
	leafStd       = 4          // Intel's deterministic cache parameters
	leafAMD       = 0x8000001D // AMD's, with TOPOEXT
	leafExtFeat   = 0x80000001
	topoExtBit    = 22 // in 0x80000001's ECX
	maxCacheLeafs = 16
)

var typeNames = map[uint32]string{1: "Data", 2: "Instruction", 3: "Unified"}

// Caches reads the caches through cpuid; none when the CPU has no leaf
// for them.
func Caches(cpuid CPUIDFunc) []Cache {
	maxStd, b, c, d := cpuid(0, 0)
	vendor := string(le32(b)) + string(le32(d)) + string(le32(c))
	if vendor == "AuthenticAMD" || vendor == "HygonGenuine" {
		maxExt, _, _, _ := cpuid(0x80000000, 0)
		if _, _, ecx, _ := cpuid(leafExtFeat, 0); maxExt >= leafAMD && ecx&(1<<topoExtBit) != 0 {
			if out := deterministic(cpuid, leafAMD); len(out) > 0 {
				return out
			}
		}
		return amdLegacy(cpuid, maxExt) // amdlegacy.go
	}
	if maxStd < leafStd {
		return nil
	}
	return deterministic(cpuid, leafStd)
}

// deterministic reads leaf 4's layout, at leaf, until a subleaf says none.
func deterministic(cpuid CPUIDFunc, leaf uint32) []Cache {
	var out []Cache
	for sub := uint32(0); sub < maxCacheLeafs; sub++ {
		a, b, c, _ := cpuid(leaf, sub)
		name, known := typeNames[a&0x1F]
		if !known {
			break
		}
		out = append(out, Cache{Level: int(a >> 5 & 7), Type: name, SharedBy: int(a>>14&0xFFF) + 1,
			LineBytes: int(b&0xFFF) + 1, Partitions: int(b>>12&0x3FF) + 1, Ways: int(b>>22) + 1, Sets: int(c) + 1})
	}
	return out
}

func le32(v uint32) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }

// List is Linux's CPU list for [first, last]: "0", or "0-3".
func List(first, last int) string {
	if first == last {
		return fmt.Sprint(first)
	}
	return fmt.Sprintf("%d-%d", first, last)
}

// Map is Linux's CPU mask of n CPUs for [first, last]: hexadecimal, in
// words of 32 CPUs separated by commas, the first only as wide as it needs.
func Map(n, first, last int) string {
	words := (n + 31) / 32
	parts := make([]string, words)
	for w := 0; w < words; w++ {
		var v uint32
		for i := 0; i < 32; i++ {
			if cpu := w*32 + i; cpu >= first && cpu <= last {
				v |= 1 << i
			}
		}
		width := 8
		if w == words-1 && n%32 != 0 {
			width = (n%32 + 3) / 4
		}
		parts[words-1-w] = fmt.Sprintf("%0*x", width, v)
	}
	return strings.Join(parts, ",")
}
