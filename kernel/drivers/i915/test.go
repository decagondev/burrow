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
	testBatchVA = 0x10_0000
	testDataVA  = 0x1234_5600_0000 // high, so that all four levels are used
	testStrayVA = 0x7777_0000_0000
	testWord    = 0x42555257
	testFill    = 0xA5A5A5A5
	testWait    = 2 * time.Second
)

// bench is a context with a page of commands and one of data.
type bench struct {
	g           *GPU
	s           *Space
	c           *Context
	batch, data page
}

func (e *Engine) newBench() (*bench, error) {
	b := &bench{g: e.g}
	var err error
	if b.s, err = e.g.NewSpace(); err != nil {
		return nil, err
	}
	for _, p := range []*page{&b.batch, &b.data} {
		if *p, err = e.g.pages.take(); err != nil {
			return nil, err
		}
	}
	if err = b.s.Map(testBatchVA, []uint64{b.batch.pa}, false); err == nil {
		err = b.s.Map(testDataVA, []uint64{b.data.pa}, true)
	}
	if err != nil {
		return nil, err
	}
	b.c, err = e.NewContext(b.s)
	return b, err
}

func (b *bench) close() {
	b.c.Close()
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
	f, err := b.c.Run(testBatchVA)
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
	good := true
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
	if err := b.run(testWait, storeWord32(testDataVA, v)); err != nil {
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
		copy32(b.batch.mem, append(storeWord32(testDataVA, uint32(i+1)), miBatchEnd, miNoop))
	}
	missed, start := e.g.missed.Load(), time.Now()
	var last [both]*drm.Fence
	for range turns {
		for i, b := range bs {
			f, err := b.c.Run(testBatchVA)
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
	global := storeWord32(uint64(victim.at), testWord)
	global[0] |= globalAddr
	var said string
	for _, t := range []struct {
		name string
		cmd  []uint32
	}{{"its own addresses", storeWord32(testStrayVA, testWord)}, {"a global one", global}} {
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

// testBadCommand has the engine read something that is no command: it says
// so at once, and nobody waits for the watch.
func (e *Engine) testBadCommand() (string, error) {
	const nonsense = 0xDEADBEEF
	b, err := e.newBench()
	if err != nil {
		return "", err
	}
	defer b.close()
	start := time.Now()
	if err := b.run(e.g.hangAfter+testWait, []uint32{nonsense, nonsense}); err != syscall.EIO {
		return "", fmt.Errorf("it ended with %v", err)
	}
	took := time.Since(start)
	if took > e.g.hangAfter/2 {
		return "", fmt.Errorf("it took %v", took)
	}
	return fmt.Sprintf("its context ended after %v", took.Round(10*time.Microsecond)), e.again()
}

// again checks that the engine still works for others.
func (e *Engine) again() error {
	b, err := e.newBench()
	if err != nil {
		return err
	}
	defer b.close()
	if err := b.number(testWord + 1); err != nil {
		return fmt.Errorf("the next context: %w", err)
	}
	return nil
}

func (e *Engine) testLoop() (string, error) {
	bad, err := e.newBench()
	if err != nil {
		return "", err
	}
	defer bad.close()
	good, err := e.newBench()
	if err != nil {
		return "", err
	}
	defer good.close()
	copy32(good.batch.mem, append(storeWord32(testDataVA, testWord), miBatchEnd, miNoop))
	copy32(bad.batch.mem, append(jumpTo(testBatchVA), miNoop))
	start, resets := time.Now(), e.g.resets.Load()
	loop, err := bad.c.Run(testBatchVA)
	if err != nil {
		return "", err
	}
	next, err := good.c.Run(testBatchVA) // waits behind it
	if err != nil {
		return "", err
	}
	if err := ended(loop, e.g.hangAfter+testWait); err != syscall.EIO {
		return "", fmt.Errorf("the loop ended with %v", err)
	}
	took := time.Since(start)
	if err := ended(next, testWait); err != nil {
		return "", fmt.Errorf("the work behind it: %w", err)
	}
	if got := loadWord(good.data.mem); got != testWord {
		return "", fmt.Errorf("the work behind it left %#x", got)
	}
	if _, err := bad.c.Run(testBatchVA); err != syscall.EIO {
		return "", fmt.Errorf("its context may still run (%v)", err)
	}
	if e.g.resets.Load() != resets+1 {
		return "", fmt.Errorf("%d resets", e.g.resets.Load()-resets)
	}
	return fmt.Sprintf("stopped after %v by a reset, the work behind it done", took.Round(10*time.Millisecond)), nil
}
