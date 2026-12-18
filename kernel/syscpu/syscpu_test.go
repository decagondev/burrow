package syscpu

// syscpu_test.go - W44-S04: CPUID's cache leaves decoded for Intel and AMD
// as Linux's cacheinfo reports them, and the files' text.

import (
	"testing"
)

// leaf4 encodes one cache the way CPUID leaf 4 / 0x8000001D does.
func leaf4(typ, level, shared, line, parts, ways, sets uint32) [3]uint32 {
	return [3]uint32{typ | level<<5 | (shared-1)<<14, (line - 1) | (parts-1)<<12 | (ways-1)<<22, sets - 1}
}

// fakeCPU answers a vendor, its highest leaves and a cache list.
func fakeCPU(vendor string, maxStd, maxExt uint32, topoExt bool, leaf uint32, caches [][3]uint32) CPUIDFunc {
	v := []byte(vendor)
	reg := func(i int) uint32 { return uint32(v[i]) | uint32(v[i+1])<<8 | uint32(v[i+2])<<16 | uint32(v[i+3])<<24 }
	return func(l, sub uint32) (a, b, c, d uint32) {
		switch {
		case l == 0:
			return maxStd, reg(0), reg(8), reg(4)
		case l == 0x80000000:
			return maxExt, 0, 0, 0
		case l == leafExtFeat && topoExt:
			return 0, 0, 1 << topoExtBit, 0
		case l == leaf && int(sub) < len(caches):
			r := caches[sub]
			return r[0], r[1], r[2], 0
		}
		return 0, 0, 0, 0
	}
}

var broadwell = [][3]uint32{
	leaf4(1, 1, 2, 64, 1, 8, 64),     // 32K data, two hyperthreads
	leaf4(2, 1, 2, 64, 1, 8, 64),     // 32K instruction
	leaf4(3, 2, 2, 64, 1, 8, 512),    // 256K
	leaf4(3, 3, 16, 64, 1, 16, 8192), // 8192K, the package
}

func TestCachesIntel(t *testing.T) {
	got := Caches(fakeCPU("GenuineIntel", 0xD, 0x80000008, false, leafStd, broadwell))
	want := []struct {
		level   int
		typ     string
		sizeK   int
		sharing int
	}{{1, "Data", 32, 2}, {1, "Instruction", 32, 2}, {2, "Unified", 256, 2}, {3, "Unified", 8192, 16}}
	if len(got) != len(want) {
		t.Fatalf("got %d caches, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Level != w.level || g.Type != w.typ || g.SizeBytes() != w.sizeK*1024 || g.SharedBy != w.sharing || g.LineBytes != 64 {
			t.Errorf("index%d = %+v (%d bytes), want level %d %s %dK shared by %d", i, g, g.SizeBytes(), w.level, w.typ, w.sizeK, w.sharing)
		}
	}
}

func TestCachesAMD(t *testing.T) {
	zen := [][3]uint32{leaf4(1, 1, 2, 64, 1, 8, 64), leaf4(3, 2, 2, 64, 1, 8, 1024)}
	if got := Caches(fakeCPU("AuthenticAMD", 0xD, 0x8000001F, true, leafAMD, zen)); len(got) != 2 || got[1].SizeBytes() != 512<<10 {
		t.Errorf("AMD with TOPOEXT: %+v, want two caches, L2 512K", got)
	}
	if got := Caches(fakeCPU("AuthenticAMD", 0xD, 0x8000001F, false, leafAMD, zen)); got != nil {
		t.Errorf("AMD without TOPOEXT: %+v, want none (its leaf 4 is reserved)", got)
	}
	if got := Caches(fakeCPU("GenuineIntel", 2, 0x80000008, false, leafStd, broadwell)); got != nil {
		t.Errorf("a CPU without leaf 4: %+v, want none", got)
	}
}

func TestListAndMap(t *testing.T) {
	for _, c := range []struct {
		n, first, last int
		list, mask     string
	}{
		{1, 0, 0, "0", "1"}, {4, 0, 3, "0-3", "f"}, {4, 2, 3, "2-3", "c"}, {8, 0, 7, "0-7", "ff"},
		{6, 0, 5, "0-5", "3f"}, {40, 0, 39, "0-39", "ff,ffffffff"}, {64, 32, 33, "32-33", "00000003,00000000"},
	} {
		if l, m := List(c.first, c.last), Map(c.n, c.first, c.last); l != c.list || m != c.mask {
			t.Errorf("n %d [%d,%d]: list %q mask %q, want %q %q", c.n, c.first, c.last, l, m, c.list, c.mask)
		}
	}
}

func TestTree(t *testing.T) {
	caches := Caches(fakeCPU("GenuineIntel", 0xD, 0x80000008, false, leafStd, broadwell))
	_, files := Tree(4, caches)
	for name, want := range map[string]string{
		"devices/system/cpu/possible":                          "0-3\n",
		"devices/system/cpu/online":                            "0-3\n",
		"devices/system/cpu/offline":                           "\n",
		"devices/system/cpu/cpu0/cache/index0/size":            "32K\n",
		"devices/system/cpu/cpu0/cache/index0/type":            "Data\n",
		"devices/system/cpu/cpu3/cache/index2/level":           "2\n",
		"devices/system/cpu/cpu3/cache/index2/shared_cpu_list": "2-3\n",
		"devices/system/cpu/cpu3/cache/index2/shared_cpu_map":  "c\n",
		"devices/system/cpu/cpu3/cache/index3/shared_cpu_list": "0-3\n",
		"devices/system/cpu/cpu1/cache/index3/size":            "8192K\n",
		"devices/system/cpu/cpu1/cache/index3/id":              "0\n",
		"devices/system/node/online":                           "0\n",
		"devices/system/node/node0/cpulist":                    "0-3\n",
		"devices/system/node/node0/cpumap":                     "f\n",
		"devices/system/cpu/cpu3/topology/core_cpus_list":      "2-3\n", // W52-S02: L1's sharers
		"devices/system/cpu/cpu3/topology/core_cpus":           "c\n",
		"devices/system/cpu/cpu3/topology/core_id":             "1\n",
		"devices/system/cpu/cpu1/topology/package_cpus_list":   "0-3\n",
		"devices/system/cpu/cpu1/topology/physical_package_id": "0\n",
	} {
		if got, ok := files[name]; !ok || got != want {
			t.Errorf("%s = %q (present %v), want %q", name, got, ok, want)
		}
	}
	if _, ok := files["devices/system/cpu/cpu4/cache/index0/size"]; ok {
		t.Error("cpu4 has files with four CPUs online")
	}
	if _, files2 := Tree(2, nil); files2["devices/system/cpu/cpu1/topology/core_cpus_list"] != "1\n" {
		t.Errorf("without caches, cpu1's core is %q, want itself", files2["devices/system/cpu/cpu1/topology/core_cpus_list"])
	}
	if _, files1 := Tree(1, nil); files1["devices/system/cpu/online"] != "0\n" || files1["devices/system/node/node0/cpumap"] != "1\n" {
		t.Errorf("one CPU without caches: online %q cpumap %q", files1["devices/system/cpu/online"], files1["devices/system/node/node0/cpumap"])
	}
}

// An AMD CPU whose 0x8000001D is empty (QEMU's KVM with -cpu host) gives
// its caches through 0x80000005 and 0x80000006, as Linux's amd_cpuid4.
func TestCachesAMDLegacy(t *testing.T) {
	base := fakeCPU("AuthenticAMD", 0xD, 0x8000001F, true, leafAMD, nil)
	cpuid := func(l, sub uint32) (a, b, c, d uint32) {
		switch l {
		case leafL1:
			return 0, 0, 32<<24 | 8<<16 | 1<<8 | 64, 32<<24 | 8<<16 | 1<<8 | 64
		case leafL2:
			return 0, 0, 512<<16 | 6<<12 | 1<<8 | 64, 32<<18 | 0xA<<12 | 64
		}
		return base(l, sub)
	}
	got := Caches(cpuid)
	want := []Cache{
		{1, "Data", 64, 1, 8, 64, 1}, {1, "Instruction", 64, 1, 8, 64, 1},
		{2, "Unified", 64, 1, 8, 1024, 1}, {3, "Unified", 64, 1, 32, 8192, allCPU},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("index%d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if got[3].SizeBytes() != 16<<20 {
		t.Errorf("L3 = %d bytes, want 16 MiB", got[3].SizeBytes())
	}
}
