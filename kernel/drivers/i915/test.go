package i915

// test.go - what the console's gputest does: the chip's promises tried on
// the chip itself, each engine in turn. A number written to memory comes,
// with its interrupt; work that never ends is stopped and the next goes on;
// a write outside a context's addresses changes nothing. Never runs by
// itself.

import (
	"fmt"
	"io"
	"syscall"
	"time"

	"burrow/kernel/drm"
)

const (
	testWord = 0x42555257
	testFill = 0xA5A5A5A5
	testWait = 2 * time.Second
)

// bench is a context with a page of commands and one of data.
type bench struct {
	g           *GPU
	s           Space
	c           *Context
	batch, data page
	at          testPlaces
}

// testPlaces are where a bench has its pages, and where nobody has any.
type testPlaces struct{ batch, data, stray uint64 }

func (e *Engine) newBench() (*bench, error) {
	b := &bench{g: e.g, at: e.g.gen.testPlaces(e.g.benches.Add(1))}
	var err error
	if b.s, err = e.g.NewSpace(); err != nil {
		return nil, err
	}
	for _, p := range []*page{&b.batch, &b.data} {
		if *p, err = e.g.pages.take(); err != nil {
			return nil, err
		}
	}
	if err = b.s.Map(b.at.batch, []uint64{b.batch.pa}, false); err == nil {
		err = b.s.Map(b.at.data, []uint64{b.data.pa}, true)
	}
	if err != nil {
		return nil, err
	}
	b.c, err = e.NewContext(b.s)
	return b, err
}

func (b *bench) close() {
	b.c.Close()
	b.s.Unmap(b.at.batch, 1)
	b.s.Unmap(b.at.data, 1)
	b.s.Close()
	b.g.pages.give(b.batch)
	b.g.pages.give(b.data)
}

// run has the context carry out cmds and waits for its end.
func (b *bench) run(wait time.Duration, cmds ...[]uint32) error {
	at := 0
	for _, c := range append(cmds, []uint32{miBatchEnd, miNoop}) {
		for _, v := range c {
			storeWord(b.batch.mem[at:], v)
			at += 4
		}
	}
	f, err := b.c.Run(b.at.batch)
	if err != nil {
		return err
	}
	return ended(f, wait)
}

func ended(f *drm.Fence, wait time.Duration) error {
	select {
	case <-f.Done():
		return f.Err()
	case <-time.After(wait):
		return syscall.ETIMEDOUT
	}
}

// Test tries everything and reports to w; false if something failed.
func (g *GPU) Test(w io.Writer) bool {
	said, err := g.testClock()
	good := err == nil
	if good {
		fmt.Fprintf(w, "gputest: clock: %s\n", said)
	} else {
		fmt.Fprintf(w, "gputest: clock: FAIL: %v\n", err)
	}
	for _, e := range g.engines {
		for _, t := range []struct {
			name string
			try  func() (string, error)
		}{{"number", e.testNumber}, {"many", e.testMany}, {"stray write", e.testStray}, {"bad command", e.testBadCommand}, {"endless loop", e.testLoop}} {
			said, err := t.try()
			if err != nil {
				good = false
				fmt.Fprintf(w, "gputest: %s engine: %s: FAIL: %v\n", e.class.name, t.name, err)
				continue
			}
			fmt.Fprintf(w, "gputest: %s engine: %s: %s\n", e.class.name, t.name, said)
		}
	}
	return good
}

// number checks that a context works.
func (b *bench) number(v uint32) error {
	if err := b.run(testWait, b.store(v)); err != nil {
		return err
	}
	if got := loadWord(b.data.mem); got != v {
		return fmt.Errorf("memory has %#x, not %#x", got, v)
	}
	return nil
}

func (e *Engine) testNumber() (string, error) {
	b, err := e.newBench()
	if err != nil {
		return "", err
	}
	defer b.close()
	missed, start := e.g.missed.Load(), time.Now()
	if err := b.number(testWord); err != nil {
		return "", err
	}
	took := time.Since(start)
	if e.g.missed.Load() != missed {
		return "", fmt.Errorf("its interrupt did not come")
	}
	return fmt.Sprintf("%#x came by interrupt in %v", uint32(testWord), took.Round(time.Microsecond)), nil
}

// testMany has two contexts take turns, often enough for their rings to
// come round.
func (e *Engine) testMany() (string, error) {
	const turns, both = 400, 2
	var bs [both]*bench
	for i := range bs {
		b, err := e.newBench()
		if err != nil {
			return "", err
		}
		defer b.close()
		bs[i] = b
		copy32(b.batch.mem, append(b.store(uint32(i+1)), miBatchEnd, miNoop))
	}
	missed, start := e.g.missed.Load(), time.Now()
	var last [both]*drm.Fence
	for range turns {
		for i, b := range bs {
			f, err := b.c.Run(b.at.batch)
			if err != nil {
				return "", err
			}
			last[i] = f
		}
	}
	for i, f := range last {
		if err := ended(f, testWait); err != nil {
			return "", err
		}
		if got := loadWord(bs[i].data.mem); got != uint32(i+1) {
			return "", fmt.Errorf("context %d's memory has %#x", i, got)
		}
	}
	if n := e.g.missed.Load() - missed; n != 0 {
		return "", fmt.Errorf("%d interrupts did not come", n)
	}
	return fmt.Sprintf("%d pieces of work of two contexts in %v", turns*both, time.Since(start).Round(10*time.Microsecond)), nil
}

func copy32(to []byte, words []uint32) {
	for i, v := range words {
		storeWord(to[i*4:], v)
	}
}

// testStray writes where the context has nothing: once through its own
// addresses, once to a global one, which only the kernel may use.
func (e *Engine) testStray() (string, error) {
	victim, err := e.g.table.make(1)
	if err != nil {
		return "", err
	}
	defer e.g.table.drop(victim)
	victim.put(0, testFill)
	global := e.g.gen.store(uint64(victim.at), testWord)
	global[0] |= globalAddr
	var said string
	for _, t := range []struct {
		name string
		cmd  []uint32
	}{{"its own addresses", e.g.gen.store(e.g.gen.testPlaces(0).stray, testWord)}, {"a global one", global}} {
		b, err := e.newBench()
		if err != nil {
			return "", err
		}
		defer b.close()
		resets := e.g.resets.Load()
		err = b.run(e.g.hangAfter+testWait, t.cmd)
		how := "is dropped"
		if err != nil {
			how = fmt.Sprintf("ends the context (%v)", err)
		}
		if n := e.g.resets.Load() - resets; n > 0 {
			how += " after a reset"
		}
		if got := victim.get(0); got != testFill {
			return "", fmt.Errorf("a write to %s changed the kernel's memory to %#x", t.name, got)
		}
		if said != "" {
			said += "; "
		}
		said += t.name + ": it " + how
	}
	if z := loadWord(e.g.table.zeros.mem); z != 0 {
		return "", fmt.Errorf("the page of zeros has %#x", z)
	}
	return said, e.again()
}

// store is a command that writes v to the bench's page.
func (b *bench) store(v uint32) []uint32 { return b.g.gen.store(b.at.data, v) }
