package i915

// testhang.go - gputest's bad work: what is no command and what never ends
// (reset.go).

import (
	"fmt"
	"syscall"
	"time"
)

// testBadCommand has the engine read something that is no command: it says
// so at once, and nobody waits for the watch; Haswell only stops.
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
	if e.g.gen.tellsErrors() && took > e.g.hangAfter/2 {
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
	copy32(good.batch.mem, append(good.store(testWord), miBatchEnd, miNoop))
	copy32(bad.batch.mem, append(e.g.gen.jump(bad.at.batch), miNoop))
	start, resets := time.Now(), e.g.resets.Load()
	loop, err := bad.c.Run(bad.at.batch)
	if err != nil {
		return "", err
	}
	next, err := good.c.Run(good.at.batch) // waits behind it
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
	if _, err := bad.c.Run(bad.at.batch); err != syscall.EIO {
		return "", fmt.Errorf("its context may still run (%v)", err)
	}
	if e.g.resets.Load() != resets+1 {
		return "", fmt.Errorf("%d resets", e.g.resets.Load()-resets)
	}
	return fmt.Sprintf("stopped after %v by a reset, the work behind it done", took.Round(10*time.Millisecond)), nil
}
