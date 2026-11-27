// cowaround_test.go - W36-S03: copy-on-write breaks in windows follow only
// sequential writes, copy what others still own, reuse what they gave up,
// and leave the other owner's pages as they were.
package proc_test

import (
	"fmt"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const cowPages = 64

// forked is a process memory of cowPages written pages and its fork.
func forked(t *testing.T) (*proctest.Fake, *proc.Mem, *proc.Mem) {
	nu := proctest.New()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.MapAnon(cowVA, cowPages*proc.PageSize, proc.ProtWrite); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cowPages; i++ {
		m.CopyOut(cowVA+uint64(i)*proc.PageSize, []byte(fmt.Sprintf("page %02d", i)))
	}
	c, err := m.Clone()
	if err != nil {
		t.Fatal(err)
	}
	return nu, m, c
}

func writableCount(nu *proctest.Fake, m *proc.Mem) int {
	n := 0
	for i := 0; i < cowPages; i++ {
		if writable(nu, m, cowVA+uint64(i)*proc.PageSize) {
			n++
		}
	}
	return n
}

func write(t *testing.T, m *proc.Mem, page int) {
	t.Helper()
	if f := m.FaultIn(cowVA+uint64(page)*proc.PageSize, true); f != proc.FaultResume {
		t.Fatalf("write fault on page %d = %v, want resume", page, f)
	}
}

// A lone write breaks one page; the next one up breaks a window, each a
// copy of the shared page, and the parent keeps its own.
func TestCowAroundUpward(t *testing.T) {
	nu, m, c := forked(t)
	frames := nu.FramesInUse()
	write(t, c, 0)
	if n := writableCount(nu, c); n != 1 || nu.FramesInUse() != frames+1 {
		t.Fatalf("a lone write: %d writable, %d new frames; want 1 and 1", n, nu.FramesInUse()-frames)
	}
	write(t, c, 1)
	if n := writableCount(nu, c); n != 1+16 || nu.FramesInUse() != frames+17 {
		t.Fatalf("a sequential write: %d writable, %d new frames; want 17 and 17", n, nu.FramesInUse()-frames)
	}
	for i := 0; i < 20; i++ {
		va := cowVA + uint64(i)*proc.PageSize
		want := fmt.Sprintf("page %02d", i)
		if got := str(t, c, va, 7); got != want {
			t.Errorf("child page %d reads %q after the window, want %q", i, got, want)
		}
	}
	c.CopyOut(cowVA+5*proc.PageSize, []byte("CHILD"))
	if got := str(t, m, cowVA+5*proc.PageSize, 7); got != "page 05" || writableCount(nu, m) != 0 {
		t.Errorf("the parent's page 5 reads %q, %d writable; want its own, still shared", got, writableCount(nu, m))
	}
	// The parent writes the same pages: their other owner is gone, no copy.
	frames = nu.FramesInUse()
	write(t, m, 0)
	write(t, m, 1)
	if nu.FramesInUse() != frames || writableCount(nu, m) != 17 {
		t.Errorf("the last owner's window: %d new frames, %d writable; want 0 and 17", nu.FramesInUse()-frames, writableCount(nu, m))
	}
}

// A stack's writes run down: the page above owned opens a window downward.
func TestCowAroundDownward(t *testing.T) {
	nu, _, c := forked(t)
	write(t, c, cowPages-1)
	write(t, c, cowPages-2)
	if n := writableCount(nu, c); n != 1+16 {
		t.Fatalf("a downward write: %d writable, want 17", n)
	}
	if !writable(nu, c, cowVA+uint64(cowPages-17)*proc.PageSize) || writable(nu, c, cowVA+uint64(cowPages-18)*proc.PageSize) {
		t.Error("the downward window is not the 16 pages below the owned one")
	}
}

// Sparse writes copy only what they write; short of frames, the faulting
// page is still broken and nothing leaks.
func TestCowAroundSparseAndShort(t *testing.T) {
	nu, _, c := forked(t)
	for i := 0; i < cowPages; i += 2 {
		write(t, c, i)
	}
	if n := writableCount(nu, c); n != cowPages/2 {
		t.Fatalf("every other page written: %d writable, want %d", n, cowPages/2)
	}
	nu2, _, c2 := forked(t)
	write(t, c2, 0)
	nu2.LimitFrames(nu2.FramesInUse() + 3)
	write(t, c2, 1)
	if n := writableCount(nu2, c2); n != 4 {
		t.Errorf("short of frames: %d writable, want 4", n)
	}
	nu2.LimitFrames(nu2.FramesInUse())
	if f := c2.FaultIn(cowVA+4*proc.PageSize, true); f != proc.FaultNoMem {
		t.Errorf("no frame for the faulting page = %v, want FaultNoMem", f)
	}
	if str(t, c2, cowVA+4*proc.PageSize, 7) != "page 04" {
		t.Error("a failed window lost the page's contents")
	}
	nu2.LimitFrames(0)
}
