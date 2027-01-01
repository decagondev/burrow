package drm

// registry.go - the graphics devices drivers found at start-up; the kernel
// makes the cards of them once the console and /dev exist.

import "sync"

var (
	foundMu sync.Mutex
	found   []Driver
)

// Add hands the kernel a driver for a device that is there.
func Add(d Driver) { foundMu.Lock(); found = append(found, d); foundMu.Unlock() }

// Found are they, in the order they came.
func Found() []Driver { foundMu.Lock(); defer foundMu.Unlock(); return append([]Driver(nil), found...) }
