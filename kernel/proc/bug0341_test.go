package proc_test

// bug0341_test.go - BUG-0341: getrusage's memory in use is the number of
// pages, not a walk over all of them, and is still right with a device's
// pages mapped, after a fork and after an unmap.

import (
	"testing"

	"burrow/kernel/proc"
)

func TestBUG0341ResidentIsUsagesAnswer(t *testing.T) {
	m, _ := newMem(t)
	check := func(what string, m *proc.Mem, pages uint64) {
		t.Helper()
		if quick, walked := m.Resident(); quick != walked || quick != pages*proc.PageSize {
			t.Errorf("%s: %d bytes, page by page %d, want %d", what, quick, walked, pages*proc.PageSize)
		}
	}
	check("empty", m, 0)
	if err := m.MapAnon(0x10000, 5*proc.PageSize, proc.ProtWrite); err != nil {
		t.Fatal(err)
	}
	check("five pages", m, 5)
	if err := m.MapDevice(0x40000, 0xE0000000, 3*proc.PageSize, proc.ProtWrite); err != nil {
		t.Fatal(err)
	}
	check("and a device's three", m, 5)
	c, err := m.Clone()
	if err != nil {
		t.Fatal(err)
	}
	check("the child", c, 5)
	if err := m.Unmap(0x10000, 2*proc.PageSize); err != nil {
		t.Fatal(err)
	}
	check("two unmapped", m, 3)
}
