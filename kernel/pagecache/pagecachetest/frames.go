// Package pagecachetest is a frame allocator for host tests of the page
// cache's users (W33-S01): frames are Go slices, every one accounted for,
// and the free memory it reports can be set. Never used by the kernel.
package pagecachetest

import (
	"errors"
	"sync"
)

const pageBytes = 4096

// Frames is a fake of the nucleus's frame allocator.
type Frames struct {
	mu       sync.Mutex
	frames   map[uint64][]byte
	next     uint64
	Limit    int    // frames it will give at once (0: any)
	FreeMem  uint64 // what MemInfo says is free
	TotalMem uint64 // what MemInfo says there is
}

// New is a fake with 2 GiB of which 1 GiB is free.
func New() *Frames {
	return &Frames{frames: map[uint64][]byte{}, FreeMem: 1 << 30, TotalMem: 2 << 30}
}

// PageAlloc gives a zeroed frame.
func (f *Frames) PageAlloc() (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Limit > 0 && len(f.frames) >= f.Limit {
		return 0, errors.New("pagecachetest: no frames left")
	}
	f.next += pageBytes
	f.frames[f.next] = make([]byte, pageBytes)
	return f.next, nil
}

// PageFree gives pa back; freeing a frame twice panics.
func (f *Frames) PageFree(pa uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.frames[pa]; !ok {
		panic("pagecachetest: free of a frame not allocated")
	}
	delete(f.frames, pa)
}

// Frame is pa's bytes.
func (f *Frames) Frame(pa uint64) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frames[pa]
}

// MemInfo is TotalMem and FreeMem.
func (f *Frames) MemInfo() (uint64, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.TotalMem, f.FreeMem
}

// Live is how many frames are allocated.
func (f *Frames) Live() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.frames)
}
