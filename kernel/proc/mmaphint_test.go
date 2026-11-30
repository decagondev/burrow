// mmaphint_test.go - W40-S08: mmap's address hints as Linux takes them (a
// free hint is used, a busy one is not, MAP_FIXED_NOREPLACE refuses it,
// MAP_32BIT stays below 2 GiB), and the next free range skips the whole of
// a mapping made at a hint, not only its first page.
package proc_test

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const (
	map32Bit          = 0x40
	mapFixedNoReplace = 0x100000
	mmapBase          = 0x1000_0000_0000
	mib               = 1 << 20
)

func hintMem(t *testing.T) *proc.Mem {
	m, err := proc.NewMem(proctest.New())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Amiberry's reservation: a hint at 2 GiB is taken when free, an unaligned
// one rounds up, a busy one goes elsewhere, a page below 64 KiB is never one.
func TestMmapHintTaken(t *testing.T) {
	m := hintMem(t)
	if va, e := proc.PickAddr(m, 0x8000_0000, 256*mib, 0); e != 0 || va != 0x8000_0000 {
		t.Fatalf("a free hint: got %#x, %d", va, e)
	}
	m.Reserve(0x8000_0000, 256*mib, 0, true)
	if va, _ := proc.PickAddr(m, 0x8000_0000+mib, mib, 0); va == 0x8000_0000+mib {
		t.Error("a hint inside a mapping was taken")
	}
	if va, _ := proc.PickAddr(m, 0x7000_0001, mib, 0); va != 0x7000_1000 {
		t.Errorf("an unaligned hint: got %#x, want 0x70001000", va)
	}
	if va, _ := proc.PickAddr(m, 0x1000, mib, 0); va == 0x1000 {
		t.Error("a hint below mmap_min_addr was taken")
	}
}

// MAP_FIXED_NOREPLACE is the address or EEXIST, never somewhere else.
func TestMmapFixedNoReplace(t *testing.T) {
	m := hintMem(t)
	m.Reserve(0x4000_0000, mib, proc.ProtWrite, false)
	if _, e := proc.PickAddr(m, 0x4000_0000, mib, mapFixedNoReplace); e != -int64(syscall.EEXIST) {
		t.Errorf("a busy MAP_FIXED_NOREPLACE: got %d, want EEXIST", e)
	}
	if va, e := proc.PickAddr(m, 0x5000_0000, mib, mapFixedNoReplace); e != 0 || va != 0x5000_0000 {
		t.Errorf("a free MAP_FIXED_NOREPLACE: got %#x, %d", va, e)
	}
}

// MAP_32BIT without a usable hint finds room in [1 GiB, 2 GiB), past what is
// there; a hint that would end above 2 GiB is not used.
func TestMap32Bit(t *testing.T) {
	m := hintMem(t)
	m.Reserve(0x4000_0000, 3*mib, proc.ProtWrite, false)
	va, e := proc.PickAddr(m, 0, mib, map32Bit)
	if e != 0 || va != 0x4030_0000 {
		t.Errorf("MAP_32BIT: got %#x, %d, want 0x40300000", va, e)
	}
	if va, _ := proc.PickAddr(m, 0x7ff0_0000, 2*mib, map32Bit); va+2*mib > 0x8000_0000 {
		t.Errorf("MAP_32BIT took a hint ending above 2 GiB: %#x", va)
	}
	m.Reserve(0x4000_0000, 1<<30, 0, true)
	if _, e := proc.PickAddr(m, 0, mib, map32Bit); e != -int64(syscall.ENOMEM) {
		t.Errorf("a full MAP_32BIT window: got %d, want ENOMEM", e)
	}
}

// A mapping at a hint just above the next free address: the next mapping
// without a hint must not overlap any of it.
func TestMmapNextSkipsWholeMapping(t *testing.T) {
	m := hintMem(t)
	m.Reserve(mmapBase+4*mib, 8*mib, proc.ProtWrite, false)
	va, e := proc.PickAddr(m, 0, 16*mib, 0)
	if e != 0 || (va < mmapBase+12*mib && va+16*mib > mmapBase+4*mib) {
		t.Errorf("the next mapping at %#x overlaps the one at a hint", va)
	}
}
