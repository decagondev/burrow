package syscpu

// amdlegacy.go - AMD's older cache leaves, 0x80000005 (L1) and 0x80000006
// (L2, L3), for an AMD CPU whose 0x8000001D is absent or empty: what
// Linux's amd_cpuid4 does, and what QEMU's KVM with -cpu host gives on an
// AMD host. The level-1 caches belong to one CPU, the level-2 too (Linux
// treats them per core; Burrow numbers no cores here), the level-3 to all.
// Never invents a cache whose size reads 0.

const (
	leafL1 = 0x80000005
	leafL2 = 0x80000006
	allCPU = 1 << 12 // a sharer count above any CPU count: every CPU
)

// l2Ways is 0x80000006's associativity code as ways; 0 for none, -1 full.
var l2Ways = map[uint32]int{1: 1, 2: 2, 4: 4, 6: 8, 8: 16, 0xA: 32, 0xB: 48, 0xC: 64, 0xD: 96, 0xE: 128, 0xF: -1}

// legacyCache is one cache of sizeBytes, ways (-1 full) and line size.
func legacyCache(level int, typ string, sizeBytes, ways, line, shared int) (Cache, bool) {
	if sizeBytes == 0 || line == 0 || ways == 0 {
		return Cache{}, false
	}
	if ways < 0 || ways > sizeBytes/line {
		ways = sizeBytes / line
	}
	return Cache{Level: level, Type: typ, LineBytes: line, Partitions: 1, Ways: ways,
		Sets: sizeBytes / (ways * line), SharedBy: shared}, true
}

// amdLegacy reads the caches from 0x80000005 and 0x80000006.
func amdLegacy(cpuid CPUIDFunc, maxExt uint32) []Cache {
	var out []Cache
	add := func(c Cache, ok bool) {
		if ok {
			out = append(out, c)
		}
	}
	l1Ways := func(r uint32) int {
		if w := int(r >> 16 & 0xFF); w != 0xFF {
			return w
		}
		return -1
	}
	if maxExt >= leafL1 {
		_, _, c, d := cpuid(leafL1, 0)
		add(legacyCache(1, "Data", int(c>>24)<<10, l1Ways(c), int(c&0xFF), 1))
		add(legacyCache(1, "Instruction", int(d>>24)<<10, l1Ways(d), int(d&0xFF), 1))
	}
	if maxExt >= leafL2 {
		_, _, c, d := cpuid(leafL2, 0)
		add(legacyCache(2, "Unified", int(c>>16)<<10, l2Ways[c>>12&0xF], int(c&0xFF), 1))
		add(legacyCache(3, "Unified", int(d>>18)<<19, l2Ways[d>>12&0xF], int(d&0xFF), allCPU))
	}
	return out
}
