package pci

import "testing"

// sizingConfig is one function's header whose BARs answer the sizing probe
// as hardware does: all ones written read back as the size mask, flags kept.
type sizingConfig struct {
	words map[uint8]uint32
	sizes map[uint8]uint64 // BAR offset -> size (a 64-bit BAR's at its low half)
	log   []string
}

func (c *sizingConfig) Read32(_, _, _, off uint8) uint32 { return c.words[off] }

func (c *sizingConfig) Write32(_, _, _, off uint8, v uint32) {
	if off == offCommand {
		c.log = append(c.log, "cmd")
	}
	if v != 0xFFFFFFFF {
		c.words[off] = v
		return
	}
	if size, ok := c.sizes[off]; ok {
		c.words[off] = uint32(^(size - 1)) | c.words[off]&0xF
	} else if size, ok := c.sizes[off-4]; ok { // the high half of a 64-bit BAR
		c.words[off] = uint32(^(size - 1) >> 32)
	} else {
		c.words[off] = 0
	}
}

// BUG-0075: an Intel 8 Series xHCI (8086:8c31) has a 64 KiB BAR whose
// firmware hand-off capability is at 0x8000, past the registers.
func TestBug0075MemSize(t *testing.T) {
	c := &sizingConfig{
		words: map[uint8]uint32{
			offCommand:   cmdMemory | cmdBusMaster,
			offBAR0:      0xF7F00000 | 4, // 64-bit memory
			offBAR0 + 4:  0,
			offBAR0 + 8:  0xE000 | 1, // an I/O BAR
			offBAR0 + 12: 0xF7E00000, // 32-bit memory
		},
		sizes: map[uint8]uint64{offBAR0: 0x10000, offBAR0 + 12: 0x4000},
	}
	d := Device{BAR: [6]uint32{0xF7F00004, 0, 0xE001, 0xF7E00000}}
	if n := MemSize(c, d, 0); n != 0x10000 {
		t.Errorf("64-bit BAR: %#x", n)
	}
	if n := MemSize(c, d, 3); n != 0x4000 {
		t.Errorf("32-bit BAR: %#x", n)
	}
	if n := MemSize(c, d, 2); n != 0 {
		t.Errorf("I/O BAR: %#x", n)
	}
	if c.words[offBAR0] != 0xF7F00004 || c.words[offBAR0+4] != 0 || c.words[offBAR0+12] != 0xF7E00000 {
		t.Errorf("BARs not restored: %#x %#x %#x", c.words[offBAR0], c.words[offBAR0+4], c.words[offBAR0+12])
	}
	if c.words[offCommand] != cmdMemory|cmdBusMaster || len(c.log) != 4 {
		t.Errorf("command %#x after %d writes", c.words[offCommand], len(c.log))
	}
}
