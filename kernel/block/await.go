package block

// await.go - waiting for a disk that is still on its way (BUG-0082): a USB
// boot stick may attach seconds after the drivers start (its ports were
// just moved to the xHCI, and it was the firmware's a moment ago), so the
// boot waits for it, as Linux's rootwait does, instead of mounting no root.
// RULE: never waits longer than asked; cond runs on the caller's goroutine.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0082).

import "time"

// Await calls cond every step until it is true or total has passed; it
// returns how long it waited and whether cond came true.
func Await(cond func() bool, total, step time.Duration) (time.Duration, bool) {
	start := time.Now()
	for {
		if cond() {
			return time.Since(start), true
		}
		if time.Since(start) >= total {
			return time.Since(start), false
		}
		time.Sleep(step)
	}
}
