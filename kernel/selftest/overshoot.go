package selftest

// overshoot.go - a timing check measured again once when it comes out too
// long (BUG-0106, after BUG-0099's sleep check): inside a guest, wall time
// includes the host's pauses of the guest's CPU, which a loaded host makes
// now and then; a slow path is slow every time, so it fails twice. A
// result under the lower bound is never measured again: early is a bug.

import (
	"fmt"
	"time"
)

// Within runs measure, and once more if the result was over hi; it fails
// on an error, on a result under lo, or on two results over hi. again says
// whether the second run was needed.
func Within(measure func() (time.Duration, error), lo, hi time.Duration) (took time.Duration, again bool, err error) {
	if took, err = measure(); err != nil {
		return took, false, err
	}
	if took > hi {
		again = true
		if took, err = measure(); err != nil {
			return took, true, err
		}
		if took > hi {
			return took, true, fmt.Errorf("took %v twice over, want %v..%v", took, lo, hi)
		}
	}
	if took < lo {
		return took, again, fmt.Errorf("took %v, want %v..%v", took, lo, hi)
	}
	return took, again, nil
}
