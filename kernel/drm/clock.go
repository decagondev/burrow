package drm

// clock.go - the clock events and timeouts are told in: a program's
// CLOCK_MONOTONIC.

import (
	"time"
	_ "unsafe" // for go:linkname
)

//go:linkname nanotime runtime.nanotime
func nanotime() int64

// Now is that clock.
func Now() time.Duration { return time.Duration(nanotime()) }
