package i915

// testclock.go - gputest's look at the clock: fast under work, slow and
// asleep after it (power.go).

import (
	"errors"
	"fmt"
	"time"

	"burrow/kernel/drm"
)

const (
	clockLoad  = 300 * time.Millisecond
	clockAfter = 400 * time.Millisecond
	clockSleep = 3 * time.Second
)

func (g *GPU) testClock() (string, error) {
	c := g.clock
	if c.highest == 0 {
		return "the chip names no speeds", nil
	}
	time.Sleep(clockAfter) // whatever it did before
	b, err := g.engines[0].newBench()
	if err != nil {
		return "", err
	}
	defer b.close()
	fast, asked, n := 0, 0, 0
	for end := time.Now().Add(clockLoad); time.Now().Before(end); n++ {
		if err := b.spin(); err != nil {
			return "", err
		}
		is, ask := c.actual()
		fast, asked = max(fast, is), max(asked, ask)
	}
	time.Sleep(clockAfter)
	c.mu.Lock()
	slow, awake := c.now, c.awake
	c.mu.Unlock()
	rest, slept := g.sleeps()
	said := fmt.Sprintf("%d MHz at work (%d asked for), %d asked for after; %s", megahertz(fast), megahertz(asked), megahertz(slow), rest)
	switch {
	case asked != c.highest:
		return "", errors.New("not at its fastest under work: " + said)
	case slow != c.lowest || awake && c.rests:
		return "", errors.New("not at rest after it: " + said)
	case c.rests && !slept:
		return "", errors.New("it may sleep and does not: " + said)
	}
	return said, nil
}

// sleeps waits for the chip to sleep, which it decides itself after looking
// at a few tenths of a second.
func (g *GPU) sleeps() (string, bool) {
	start, before := time.Now(), g.regs.R32(regRestTime)
	for time.Since(start) < clockSleep {
		time.Sleep(lookEvery)
		if g.regs.R32(regRestTime) != before {
			return fmt.Sprintf("asleep %v later", time.Since(start).Round(lookEvery)), true
		}
	}
	return "never asleep", false
}

// spin is some milliseconds of work that only waits for itself.
func (b *bench) spin() error {
	const stores = pageBytes/4/4 - 2
	var cmds []uint32
	for range stores {
		cmds = append(cmds, storeWord32(testDataVA, 1)...)
	}
	copy32(b.batch.mem, append(cmds, miBatchEnd, miNoop))
	var last *drm.Fence
	var err error
	for range 200 {
		if last, err = b.c.Run(testBatchVA); err != nil {
			return err
		}
	}
	return ended(last, testWait)
}
