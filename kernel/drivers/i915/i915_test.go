package i915

import (
	"bytes"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestEverything is gputest on the fake chip: numbers, turns, stray writes,
// loops, on both engines.
func TestEverything(t *testing.T) {
	g := newChip(t).start(Options{})
	var out bytes.Buffer
	for range 2 { // it also sleeps after resets
		if !g.Test(&out) {
			t.Error("failed")
		}
	}
	t.Log(out.String())
	if got := strings.Count(out.String(), "\n"); got != 2*11 {
		t.Errorf("%d lines", got)
	}
}

func TestInterruptLost(t *testing.T) {
	f := newChip(t)
	g := f.start(Options{})
	b, err := g.engines[0].newBench()
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	f.mu.Lock()
	f.lost = 2 // the number's and the context's end
	f.mu.Unlock()
	if err := b.number(7); err != nil {
		t.Fatal(err)
	}
	if g.missed.Load() != 1 || g.resets.Load() != 0 {
		t.Errorf("missed %d, resets %d", g.missed.Load(), g.resets.Load())
	}
}

func TestDoesNotWake(t *testing.T) {
	f := newChip(t)
	f.deaf = true
	if _, err := New(f, Models[0x3E9B], f.page, testLog{t}, Options{TableEntries: 1 << 20}); err == nil {
		t.Error("a chip that sleeps on was started")
	}
}

// TestDead: a chip that does not come back from a reset fails everything.
func TestDead(t *testing.T) {
	f := newChip(t)
	g := f.start(Options{})
	b, err := g.engines[0].newBench()
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.undead = true
	f.mu.Unlock()
	if err := b.run(time.Second, jumpTo(b.at.batch)); err != syscall.EIO {
		t.Errorf("the loop: %v", err)
	}
	if _, err := b.c.Run(b.at.batch); err != syscall.EIO {
		t.Errorf("work after it: %v", err)
	}
	b.close() // does not wait for ever
}

func TestShape(t *testing.T) {
	f := newChip(t)
	f.regs[regEUDisable] = 0x000100 // one unit of the second subslice
	s := readShape(f)
	if s.subslices() != 3 || s.Total() != 23 || s.perSubslice() != 8 {
		t.Errorf("%v: %d a subslice", s, s.perSubslice())
	}
	if got := s.power(); got != 1<<31|0x88 {
		t.Errorf("power %#x", got)
	}
}

// TestImageLayout: the words the driver sets stand behind the registers
// Linux's offsets say.
func TestImageLayout(t *testing.T) {
	for i := range gen9Classes {
		c := &gen9Classes[i]
		words := map[int]uint32{}
		c.layout(func(w int, v uint32) { words[w] = v }, true)
		want := map[int]uint32{wordControl: 0x244, wordRingHead: 0x34, wordRingTail: 0x30, wordRingStart: 0x38, wordRingCtl: 0x3C,
			wordPerBatch: 0x1C0, wordIndirect: 0x1C4, wordIndirAt: 0x1C8, wordRootHigh: 0x274, wordRootLow: 0x270, wordMode: 0x9C, wordBatchOff: 0x158}
		if c.render {
			want[wordPower] = 0xC8
		}
		for w, reg := range want {
			if words[w-1] != c.base+reg {
				t.Errorf("%s: word %#x is for %#x, want %#x", c.name, w, words[w-1], c.base+reg)
			}
		}
		if words[1] != 0x11001000|27 || words[0x21] != 0x11001000|17 || words[0x51] != 0x11001000|87 {
			t.Errorf("%s: commands %#x %#x %#x", c.name, words[1], words[0x21], words[0x51])
		}
	}
}

func TestAttributes(t *testing.T) {
	// what Linux writes on a Gen9 chip
	if got := attributes(); got != 0x3B2B1B0B_00030907 {
		t.Errorf("%#x", got)
	}
}

func TestSpace(t *testing.T) {
	f := newChip(t)
	p := &pages{more: f.page}
	none, err := newNowhere(p)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newSpace(p, none)
	if err != nil {
		t.Fatal(err)
	}
	pa, mem, _ := f.page()
	const va = 0xFFFF_FFFF_F000
	if err := s.Map(va, []uint64{pa}, false); err != nil {
		t.Fatal(err)
	}
	mem[4] = 9
	if b := f.own(s.root(), va+4, false); b[0] != 9 {
		t.Error("the page is not there")
	}
	if b := f.own(s.root(), va+4, true); &b[0] == &mem[4] {
		t.Error("a page not to be written can be")
	}
	if s.Map(va, []uint64{pa, pa}, false) == nil || s.Map(8, nil, false) == nil || s.Unmap(1<<48, 1) == nil {
		t.Error("an address that does not exist was taken")
	}
	s.Unmap(va, 1)
	if b := f.own(s.root(), va+4, false); b == nil || b[0] != 0 {
		t.Error("still mapped")
	}
	before := len(p.free)
	s.Close()
	if got := len(p.free) - before; got != 4 {
		t.Errorf("%d tables given back, want 4", got)
	}
}

// TestMemoryKept: contexts that come and go use no more memory than one.
func TestMemoryKept(t *testing.T) {
	f := newChip(t)
	g := f.start(Options{})
	use := func() {
		b, err := g.engines[0].newBench()
		if err != nil {
			t.Fatal(err)
		}
		if err := b.number(1); err != nil {
			t.Fatal(err)
		}
		b.close()
	}
	use()
	f.mu.Lock()
	pages, low := len(f.mem), g.table.next
	f.mu.Unlock()
	for range 5 {
		use()
	}
	if len(f.mem) != pages || g.table.next != low {
		t.Errorf("%d pages then %d", pages, len(f.mem))
	}
}
