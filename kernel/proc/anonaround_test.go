// anonaround_test.go - W36-S02: fault-around for anonymous memory follows
// only sequential use, stays inside its area and before backed pages, and
// needs a frame only for the faulting page.
package proc_test

import (
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const (
	aroundVA    = 0x600000
	aroundPages = 16 // anonAroundPages
)

func aroundMem(t *testing.T, pages int) (*proctest.Fake, *proc.Mem) {
	nu := proctest.New()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	m.Reserve(aroundVA, uint64(pages)*proc.PageSize, proc.ProtWrite, false)
	return nu, m
}

// backed counts the pages of [va, va+n pages) that have a frame mapped.
func backed(nu *proctest.Fake, m *proc.Mem, va uint64, n int) int {
	got := 0
	for i := 0; i < n; i++ {
		if _, ok := nu.Prot(m.Space(), va+uint64(i)*proc.PageSize); ok {
			got++
		}
	}
	return got
}

func fault(t *testing.T, m *proc.Mem, va uint64) {
	t.Helper()
	if f := m.FaultIn(va, true); f != proc.FaultResume {
		t.Fatalf("fault at %#x = %v, want resume", va, f)
	}
}

// A first touch alone fills one page; the next one up fills a window.
func TestAnonAroundUpward(t *testing.T) {
	nu, m := aroundMem(t, 64)
	fault(t, m, aroundVA)
	if n := backed(nu, m, aroundVA, 64); n != 1 {
		t.Fatalf("a lone first touch backed %d pages, want 1", n)
	}
	fault(t, m, aroundVA+proc.PageSize)
	if n := backed(nu, m, aroundVA, 64); n != 1+aroundPages {
		t.Fatalf("a sequential touch backed %d pages in all, want %d", n, 1+aroundPages)
	}
	if !m.QuickFill(aroundVA+(1+aroundPages)*proc.PageSize, true) || backed(nu, m, aroundVA, 64) != 1+2*aroundPages {
		t.Error("the dispatcher's quick fill should open the next window")
	}
}

// A stack grows down: the page above backed opens a window downward.
func TestAnonAroundDownward(t *testing.T) {
	nu, m := aroundMem(t, 64)
	top := uint64(aroundVA + 63*proc.PageSize)
	fault(t, m, top)
	fault(t, m, top-proc.PageSize)
	if n := backed(nu, m, top-aroundPages*proc.PageSize, aroundPages); n != aroundPages {
		t.Fatalf("a downward touch backed %d of the window's %d pages", n, aroundPages)
	}
	if n := backed(nu, m, aroundVA, 64); n != 1+aroundPages {
		t.Errorf("backed %d pages in all, want %d", n, 1+aroundPages)
	}
}

// Sparse touches never fill neighbours; a window stops at a backed page
// and at its area's end, and a written page is never replaced.
func TestAnonAroundBounds(t *testing.T) {
	nu, m := aroundMem(t, 8)
	for i := 0; i < 8; i += 2 {
		fault(t, m, aroundVA+uint64(i)*proc.PageSize)
	}
	if n := backed(nu, m, aroundVA, 8); n != 4 {
		t.Fatalf("every other page touched backed %d, want 4", n)
	}
	m.CopyOut(aroundVA+2*proc.PageSize, []byte("kept"))
	fault(t, m, aroundVA+proc.PageSize) // below backed: [1, 2) only, 2 is backed
	if n := backed(nu, m, aroundVA, 8); n != 5 {
		t.Errorf("a window ran over a backed page: %d backed, want 5", n)
	}
	got := make([]byte, 4)
	m.CopyIn(aroundVA+2*proc.PageSize, got)
	if string(got) != "kept" {
		t.Errorf("a backed page reads %q after the window, want kept", got)
	}
	fault(t, m, aroundVA+7*proc.PageSize) // the area's last page
	if _, ok := nu.Prot(m.Space(), aroundVA+8*proc.PageSize); ok {
		t.Error("a window ran past its area")
	}
}

// Short of frames, the faulting page still gets one, and a failure frees
// what it took.
func TestAnonAroundShortOfFrames(t *testing.T) {
	nu, m := aroundMem(t, 64)
	fault(t, m, aroundVA)
	nu.LimitFrames(nu.FramesInUse() + 3)
	fault(t, m, aroundVA+proc.PageSize)
	if n := backed(nu, m, aroundVA, 64); n != 4 {
		t.Fatalf("short of frames: %d backed, want 4", n)
	}
	nu.LimitFrames(nu.FramesInUse())
	if f := m.FaultIn(aroundVA+4*proc.PageSize, true); f != proc.FaultNoMem {
		t.Errorf("no frame for the faulting page = %v, want FaultNoMem", f)
	}
	nu.LimitFrames(0)
}
