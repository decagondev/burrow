package block_test

// stats_test.go - W47-S01: a registered disk counts its commands as
// Linux's block layer does, and keeps the interfaces it had.

import (
	"testing"

	"burrow/kernel/block"
)

type fixedDisk struct{ block.Device }

type pulled struct{ *block.RAM }

func (pulled) Removable() bool   { return true }
func (pulled) ModelName() string { return "STICK" }

func TestStatsCount(t *testing.T) {
	block.Register("vdz", block.NewRAM(make([]byte, 64*512), 512))
	defer block.Unregister("vdz")
	d, _ := block.Get("vdz")
	w, ok := d.(block.Writer)
	if !ok {
		t.Fatal("a registered RAM disk is not a Writer")
	}
	buf := make([]byte, 4096)
	for range 3 {
		if err := d.ReadSectors(0, buf); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.WriteSectors(8, buf[:1024]); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	s, ok := block.StatsOf(d)
	if !ok {
		t.Fatal("StatsOf: not counted")
	}
	if s.ReadIOs != 3 || s.ReadSectors != 24 || s.WriteIOs != 1 || s.WriteSectors != 2 || s.FlushIOs != 1 || s.InFlight != 0 {
		t.Errorf("stats = %+v", s)
	}
	if f := s.Fields(); len(f) != 17 || f[0] != 3 || f[2] != 24 || f[4] != 1 || f[6] != 2 || f[15] != 1 {
		t.Errorf("Fields = %v", f)
	}
}

func TestStatsKeepInterfaces(t *testing.T) {
	block.Register("vdy", fixedDisk{block.NewRAM(make([]byte, 512), 512)})
	d, _ := block.Get("vdy")
	if _, ok := d.(block.Writer); ok {
		t.Error("a read-only disk became a Writer")
	}
	if r, ok := d.(block.Removable); !ok || r.Removable() {
		t.Error("a fixed disk says it is removable")
	}
	block.Register("sdz", pulled{block.NewRAM(make([]byte, 512), 512)})
	d, _ = block.Get("sdz")
	if r, ok := d.(block.Removable); !ok || !r.Removable() {
		t.Error("a stick lost Removable")
	}
	if m, ok := d.(block.Modeled); !ok || m.ModelName() != "STICK" {
		t.Error("a stick lost its model")
	}
	block.Unregister("vdy")
	block.Unregister("sdz")
}
