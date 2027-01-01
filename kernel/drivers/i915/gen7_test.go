package i915

import (
	"bytes"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestEverything7 is gputest on the fake Haswell, on both engines.
func TestEverything7(t *testing.T) {
	g := newChip7(t).start(Options{})
	var out bytes.Buffer
	for range 2 {
		if !g.Test(&out) {
			t.Error("failed")
		}
	}
	t.Log(out.String())
	if got := strings.Count(out.String(), "\n"); got != 2*11 {
		t.Errorf("%d lines", got)
	}
}

func TestInterruptLost7(t *testing.T) {
	f := newChip7(t)
	g := f.start(Options{})
	b, err := g.engines[0].newBench()
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	f.mu.Lock()
	f.lost = 1
	f.mu.Unlock()
	if err := b.number(7); err != nil {
		t.Fatal(err)
	}
	if g.missed.Load() != 1 || g.resets.Load() != 0 {
		t.Errorf("missed %d, resets %d", g.missed.Load(), g.resets.Load())
	}
}

func TestDead7(t *testing.T) {
	f := newChip7(t)
	g := f.start(Options{})
	b, err := g.engines[0].newBench()
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.undead = true
	f.mu.Unlock()
	if err := b.run(time.Second, b.g.gen.jump(b.at.batch)); err != syscall.EIO {
		t.Errorf("the loop: %v", err)
	}
	b.close() // does not wait for ever
}

// TestKeeps: a context finds its own state again after another's turn, and
// after an engine was reset under a third.
func TestKeeps(t *testing.T) {
	g := newChip7(t).start(Options{})
	e := g.engines[0]
	var bs [3]*bench
	for i := range bs {
		var err error
		if bs[i], err = e.newBench(); err != nil {
			t.Fatal(err)
		}
		defer bs[i].close()
	}
	set := func(b *bench, v uint32) { // as a checked batch may
		if f, err := b.c.add(loadReg(0x2600, v)); err != nil || ended(f, testWait) != nil {
			t.Fatal("no end")
		}
	}
	has := func(b *bench, want uint32) {
		f, err := b.c.add([]uint32{miStoreReg7 | globalAddr, 0x2600, g.engines[0].way.(*ring7).scratch.at})
		if err != nil || ended(f, testWait) != nil {
			t.Fatal("no end")
		}
		g.regs.(*fifo).Regs.(*fake7).mu.Lock()
		defer g.regs.(*fifo).Regs.(*fake7).mu.Unlock()
		if got := g.regs.(*fifo).Regs.(*fake7).rings[baseRender].numbers; got != want {
			t.Errorf("the state is %d, want %d", got, want)
		}
	}
	set(bs[0], 11)
	set(bs[1], 22)
	has(bs[0], 11)
	has(bs[1], 22)
	if err := bs[2].run(testWait, g.gen.jump(bs[2].at.batch)); err != syscall.EIO {
		t.Errorf("the loop: %v", err)
	}
	has(bs[0], 11)
	has(bs[1], 22)
}

func TestShape7(t *testing.T) {
	for _, c := range []struct {
		gt       int
		fuse     uint32
		subs, eu int
	}{{1, 0, 1, 10}, {2, 0, 2, 20}, {3, 0, 4, 40}, {1, 2 << unitsShift, 1, 6}, {2, 1 << unitsShift, 2, 16}} {
		f := newChip7(t)
		f.regs[regUnits], f.regs[regAwakeGT] = c.fuse, 1
		s := (&gen7{}).shape(f, Model{GT: c.gt})
		if s.subslices() != c.subs || s.Total() != c.eu {
			t.Errorf("GT%d: %v", c.gt, s)
		}
		if b := s.topology(); len(b) != 16+1+s.most.slices+s.most.slices*s.most.subslices*((s.most.units+7)/8) {
			t.Errorf("GT%d: %d bytes of topology", c.gt, len(b))
		}
	}
	for ctl, want := range map[uint32]int{0: 0, 0x100: 256 << 10, 0x200: 512 << 10} {
		if got := (&gen7{}).tableEntries(ctl); got != want {
			t.Errorf("%#x: %d entries, want %d", ctl, got, want)
		}
	}
}
