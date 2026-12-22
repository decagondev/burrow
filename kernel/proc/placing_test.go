// placing_test.go - BUG-0264: two threads calling mmap at once with the
// same hint both got it: the address was found free under one lock and
// reserved under another, so they shared one block and overwrote each
// other (mpv's eight Lua threads each start a LuaJIT, whose code memory is
// asked for at the same hint, near its library). An address is chosen and
// reserved in one step now; and brk does not grow over a mapping.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0264).
package proc_test

import (
	"sync"
	"testing"

	"burrow/kernel/proc"
)

func TestBUG0264MmapGivesEachThreadItsOwn(t *testing.T) {
	const threads, rounds, size = 8, 400, 64 << 10
	m := hintMem(t)
	mmap := proc.MmapAnon(m)
	for round := uint64(0); round < rounds; round++ {
		hint := 0x7000_0000 + round*threads*size
		got := make([]uint64, threads)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range got {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				got[i] = uint64(mmap(hint, size))
			}()
		}
		close(start)
		wg.Wait()
		seen := map[uint64]bool{}
		for _, va := range got {
			if int64(va) < 0 || seen[va] {
				t.Fatalf("round %d: the threads got %#x", round, got)
			}
			seen[va] = true
		}
	}
}

func TestBUG0264BrkStopsAtAMapping(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	brk := uint64(r.call(p, 12, 0))
	const protRW, private = 3, 0x22
	at := (brk+0xfff)&^0xfff + 8*proc.PageSize
	if va := r.call(p, 9, at, proc.PageSize, protRW, private, ^uint64(0), 0); uint64(va) != at {
		t.Fatalf("mmap at the hint %#x = %#x", at, va)
	}
	if got := uint64(r.call(p, 12, at+proc.PageSize)); got != brk {
		t.Errorf("brk over a mapping = %#x, want the old break %#x", got, brk)
	}
	if got := uint64(r.call(p, 12, at)); got != at {
		t.Errorf("brk up to a mapping = %#x, want %#x", got, at)
	}
}
