package hda

// The codec's first moments after a reset (BUG-0349).

import (
	"testing"
	"time"

	"burrow/kernel/drivers/pci"
)

type fakeConfig struct {
	word   uint32
	writes []uint32
}

func (c *fakeConfig) Read32(_, _, _, _ uint8) uint32 { return c.word }
func (c *fakeConfig) Write32(_, _, _, off uint8, v uint32) {
	if off != regCGCTL {
		panic("another register")
	}
	c.word = v
	c.writes = append(c.writes, v)
}

func TestBUG0349ClockHeldDuringTheReset(t *testing.T) {
	const before = 0x7B09FF // the test box's Cannon Lake
	f := newFakeHDA(nil)
	c := &fakeConfig{word: before}
	holdClock(c, pci.Device{Vendor: intelVendor}, f)()
	if len(c.writes) != 0 {
		t.Fatal("touched on a controller without links")
	}
	f.reg[regLLCH] = 0xC00
	f.reg[0xC00] = 3<<capIDShift | 0x800
	f.reg[0x800] = capLinks << capIDShift
	release := holdClock(c, pci.Device{Vendor: intelVendor}, f)
	if c.word != before&^miscBDCGE {
		t.Fatalf("the clock may stop: %#x", c.word)
	}
	if release(); c.word != before {
		t.Fatalf("left at %#x, was %#x", c.word, before)
	}
	holdClock(c, pci.Device{Vendor: 0x1022}, f)()
	if len(c.writes) != 2 {
		t.Fatal("touched on another maker's controller")
	}
}

func TestBUG0349CodecIsGivenTime(t *testing.T) {
	f := newFakeHDA(map[int]*fakeNode{0: {params: map[uint32]uint32{0: 0x10EC0298}}})
	f.wakes = 3 * time.Millisecond // the real one missed commands 1 ms after the reset
	c, err := NewController(f, f.page)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := c.Verb(0, 0, verbGetParam); err != nil || v != 0x10EC0298 {
		t.Fatalf("%#x, %v", v, err)
	}
}
