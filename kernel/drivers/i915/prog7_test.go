package i915

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/drm"
)

// named is an execbuffer as crocus makes one: its buffers wherever the
// driver puts them, the commands in the first, and the list it came from.
func (p *prog) named(flags uint64, length int, objects ...execObject) (execbuffer, uint64) {
	list := array(p, objects...)
	return execbuffer{Objects: list, Count: uint32(len(objects)), Length: uint32(length),
		Flags: execRender | execByIndex | execFirst | flags}, list
}

// told is where the program is told that buffer i is.
func (p *prog) told(list uint64, i int) uint64 {
	return le.Uint64(p.mem[list+uint64(i)*objectBytes+objectAtAt:])
}

func (p *prog) done(c *drm.Client, h uint32) {
	p.t.Helper()
	must(p, c, reqWait, gemWait{Handle: h, Timeout: -1})
}

// TestRelocate: the driver finds places, writes them into the commands and
// tells the program, which then has nothing more to ask.
func TestRelocate(t *testing.T) {
	_, g, d, p := card7(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 2)
	p.fill(c, batch, g.gen.store(0, 77)) // the address is not known yet
	relocs := array(p, relocation{Target: 1, Delta: 4096, At: 8, Read: 0x10, Write: 0x10})
	q, list := p.named(0, 24, execObject{Handle: batch, Relocations: 1, RelocationsAt: relocs}, execObject{Handle: data})
	must(p, c, reqExecbuffer, q)
	p.done(c, data)
	word := func(h uint32, off int64) uint32 {
		o := c.Object(h)
		defer o.Unref()
		b := make([]byte, 4)
		o.Mem.ReadAt(b, off)
		return le.Uint32(b)
	}
	if v := word(data, 4096); v != 77 {
		t.Errorf("the batch wrote %d", v)
	}
	at := p.told(list, 1)
	if at < lowestPlace || at%pageBytes != 0 || p.told(list, 0) == at {
		t.Errorf("told %#x and %#x", p.told(list, 0), at)
	}
	if s := le.Uint64(p.mem[relocs+supposedAt:]); s != at {
		t.Errorf("the relocation says %#x, want %#x", s, at)
	}
	if v := word(batch, 8); uint64(v) != at+4096 {
		t.Errorf("the command says %#x", v)
	}

	// Again, with what it was told: nothing may be written, even where the
	// commands are not as the relocation says.
	p.fill(c, batch, g.gen.store(at, 88))
	relocs = array(p, relocation{Target: 1, Delta: 4096, At: 8, Supposed: at, Write: 0x10})
	q, _ = p.named(execNoReloc, 24, execObject{Handle: batch, At: p.told(list, 0), Relocations: 1, RelocationsAt: relocs}, execObject{Handle: data, At: at})
	must(p, c, reqExecbuffer, q)
	p.done(c, data)
	if v := word(data, 0); v != 88 {
		t.Errorf("the second time: %d", v)
	}

	// One that is not where the program thinks has all looked at again.
	relocs = array(p, relocation{Target: 1, At: 8, Supposed: 0x1234000, Write: 0x10})
	p.fill(c, batch, g.gen.store(0x1234000, 99))
	q, list = p.named(execNoReloc, 24, execObject{Handle: batch, Relocations: 1, RelocationsAt: relocs}, execObject{Handle: data, At: 0x1234000})
	must(p, c, reqExecbuffer, q)
	p.done(c, data)
	if v := word(data, 0); v != 99 || p.told(list, 1) != at {
		t.Errorf("the third time: %d, at %#x", v, p.told(list, 1))
	}
	c.Close()
}

// TestChecked: harmless commands may load registers, others run without
// privilege, and the program cannot change them after they were read.
func TestChecked(t *testing.T) {
	_, g, d, p := card7(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 1)
	run := func(length int, cmds ...[]uint32) uint32 {
		t.Helper()
		p.fill(c, batch, cmds...)
		q, _ := p.named(0, length, execObject{Handle: batch}, execObject{Handle: data, Flags: objectWrite})
		must(p, c, reqExecbuffer, q)
		p.done(c, data)
		return p.read(c, data)
	}
	run(8) // both have their places now
	g.placeMu.Lock()
	o := c.Object(data)
	at := uint32(boOf(o).places[0].va)
	o.Unref()
	g.placeMu.Unlock()
	keep := func(v uint32) [][]uint32 {
		return [][]uint32{loadReg(0x2600, v), {miStoreReg7, 0x2600, at}}
	}
	if v := run(32, keep(5)...); v != 5 {
		t.Errorf("checked, the register had %d", v)
	}
	if v := run(0, append([][]uint32{g.gen.store(uint64(at), 1)}, keep(6)...)...); v != 1 {
		t.Errorf("of a length nobody said, the register had %d", v)
	}
	stray := append([][]uint32{g.gen.store(uint64(at), 2)}, keep(7)...)
	if v := run(56, append(stray, loadReg(0x2358+0x1000, 0))...); v != 2 {
		t.Errorf("with a register that is not in the list: %d", v)
	}
	if v := run(56, append(stray, []uint32{miUserIRQ, miNoop})...); v != 2 {
		t.Errorf("with a command that is never allowed: %d", v)
	}
	// no end, and words that are no command
	for _, words := range [][]uint32{{miNoop, miNoop, miNoop, miNoop}, {0x40000000, 0, 0, 0}} {
		p.fill(c, batch, words)
		q, _ := p.named(0, 16, execObject{Handle: batch})
		refused(p, c, reqExecbuffer, q, syscall.EINVAL)
	}
	c.Close()
	g.settled(t)
}

// TestNamedRefused: what Linux says to what is wrong.
func TestNamedRefused(t *testing.T) {
	_, _, d, p := card7(t)
	c := d.OpenRender()
	batch := p.buffer(c, 1)
	p.fill(c, batch)
	reloc := func(r relocation) execObject {
		return execObject{Handle: batch, Relocations: 1, RelocationsAt: array(p, r)}
	}
	for i, x := range []struct {
		o    execObject
		want error
	}{
		{execObject{Handle: 77}, syscall.ENOENT},
		{execObject{Handle: batch, Flags: objectPinned, At: lowestPlace}, syscall.EINVAL},
		{execObject{Handle: batch, Flags: objectGlobal}, syscall.EINVAL},
		{execObject{Handle: batch, Alignment: 3 * pageBytes}, syscall.EINVAL},
		{execObject{Handle: batch, Relocations: 1, RelocationsAt: 1 << 40}, syscall.EFAULT},
		{execObject{Handle: batch, Relocations: maxRelocations + 1}, syscall.EINVAL},
		{reloc(relocation{Target: 1}), syscall.ENOENT},
		{reloc(relocation{At: 2}), syscall.EINVAL},
		{reloc(relocation{At: pageBytes}), syscall.EINVAL},
		{reloc(relocation{At: ^uint64(0) - 3}), syscall.EINVAL},
		{reloc(relocation{Write: 6}), syscall.EINVAL},
		{reloc(relocation{Read: domainCPU}), syscall.EINVAL},
	} {
		q, _ := p.named(0, 8, x.o)
		if err := ask(p, c, reqExecbuffer, &q); err != x.want {
			t.Errorf("%d: %v, want %v", i, err, x.want)
		}
	}
	q, _ := p.named(0, 8, execObject{Handle: batch}, execObject{Handle: batch})
	refused(p, c, reqExecbuffer, q, syscall.EINVAL)
	refused(p, c, reqSpaceCreate, spaceControl{}, syscall.ENODEV)
	refused(p, c, reqContextGet, contextParam{Param: paramSpace}, syscall.ENODEV)
	refused(p, c, reqContextSet, contextParam{Param: paramSpace, Value: 1}, syscall.ENODEV)
	refused(p, c, reqUserMemory, gemUserMemory{At: pinnedAt, Size: 4096, Flags: userReadOnly}, syscall.ENODEV)
	if v := must(p, c, reqContextGet, contextParam{Param: paramSpaceBytes}).Value; v != 2<<30 {
		t.Errorf("%#x bytes of addresses", v)
	}
	for n, want := range map[int32]uint32{askOwnAddresses: 1, 37: 0, askIsolation: 0, askSubslices: 2, askUnits: 20, askTicks: 12_500_000, askChecker: 10} {
		at := p.put(make([]byte, 4))
		must(p, c, reqGetparam, getparam{Param: n, Value: at})
		if got := le.Uint32(p.mem[at:]); got != want {
			t.Errorf("param %d: %d, want %d", n, got, want)
		}
	}
	c.Close()
}

// TestCrowded: two programs need more addresses than there are. What nobody
// uses makes room, what is at work is waited for, and a buffer that went
// comes back elsewhere with its relocations right.
func TestCrowded(t *testing.T) {
	_, g, d, p := card7(t)
	const few = 6 * pageBytes
	g.common.next = g.size() - few
	hog := &place{r: g.common, o: &drm.Object{}, va: lowestPlace, n: g.size() - few - lowestPlace}
	busy := drm.NewFence("another", "another", 1, 1)
	hog.o.Resv.Add(busy, true)
	g.common.placed = []*place{hog}
	hog.o.Priv = &bo{places: []*place{hog}}

	a, b := d.OpenRender(), d.OpenRender()
	try := func(c *drm.Client, v uint32, pages int) error {
		batch, data := p.buffer(c, 1), p.buffer(c, pages)
		p.fill(c, batch, g.gen.store(0, v))
		relocs := array(p, relocation{Target: 1, At: 8, Write: 2})
		q, _ := p.named(0, 24, execObject{Handle: batch, Relocations: 1, RelocationsAt: relocs}, execObject{Handle: data})
		if err := ask(p, c, reqExecbuffer, &q); err != nil {
			return err
		}
		p.done(c, data)
		if got := p.read(c, data); got != v {
			t.Errorf("%d, want %d", got, v)
		}
		return nil
	}
	for v := range uint32(10) {
		if err := try([]*drm.Client{a, b}[v%2], v+1, 3); err != nil {
			t.Fatal(err)
		}
	}
	time.AfterFunc(20*time.Millisecond, func() { busy.Signal(nil) })
	start := time.Now()
	if err := try(a, 50, 8); err != nil || time.Since(start) < 15*time.Millisecond {
		t.Errorf("%v after %v: it must wait for the other's work", err, time.Since(start))
	}
	a.Close()
	b.Close()
}

// TestBroken7: work that never ends costs its own context only.
func TestBroken7(t *testing.T) {
	_, g, d, p := card7(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 1)
	p.fill(c, batch)
	q, list := p.named(0, 0, execObject{Handle: batch}, execObject{Handle: data, Flags: objectWrite})
	must(p, c, reqExecbuffer, q)
	p.done(c, data)
	at, dataAt := p.told(list, 0), p.told(list, 1)
	lost := must(p, c, reqContextCreate, contextCreate{}).ID
	must(p, c, reqContextSet, contextParam{ID: lost, Param: paramRecoverable})
	p.fill(c, batch, g.gen.jump(at))
	q.Context = uint64(lost)
	must(p, c, reqExecbuffer, q)
	p.done(c, data)
	refused(p, c, reqExecbuffer, q, syscall.EIO)
	p.fill(c, batch, g.gen.store(dataAt, 6))
	q.Context = 0
	must(p, c, reqExecbuffer, q)
	p.done(c, data)
	if v := p.read(c, data); v != 6 {
		t.Errorf("after the reset: %d", v)
	}
	c.Close()
	g.settled(t)
}
