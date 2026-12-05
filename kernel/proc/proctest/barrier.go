package proctest

// barrier.go - the Fake's nu_as_barrier (W44-S03, proc.Barrierer): each
// call is recorded with its space, for membarrier's host tests.
// Test builds only; never part of the kernel.

import "syscall"

// Barrier implements proc.Barrierer: as 0 is every CPU, else a live space.
func (f *Fake) Barrier(as uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.spaces[as]; as != 0 && !ok {
		return syscall.EBADF
	}
	f.barriers = append(f.barriers, as)
	return nil
}

// Barriers is every space Barrier was called with, in order.
func (f *Fake) Barriers() []uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uint64(nil), f.barriers...)
}
