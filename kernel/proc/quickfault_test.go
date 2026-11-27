// quickfault_test.go - W36-S02: a first touch of anonymous memory answered
// on the dispatcher, and every fault it must leave to a goroutine.
package proc_test

import (
	"bytes"
	"testing"
	"time"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const quickVA = 0x500000

// A first write and a first read of a demand-zero area fill on the spot; a
// page already filled (BUG-0027) is a resume too.
func TestQuickFillAnonymous(t *testing.T) {
	nu := proctest.New()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	m.Reserve(quickVA, 4*proc.PageSize, proc.ProtWrite, false)
	if !m.QuickFill(quickVA, true) || !writable(nu, m, quickVA) {
		t.Fatal("a first write of an anonymous page should fill it")
	}
	if !m.QuickFill(quickVA+proc.PageSize, false) {
		t.Fatal("a first read of an anonymous page should fill it")
	}
	if !m.QuickFill(quickVA, true) {
		t.Error("a page filled meanwhile should resume")
	}
	got := make([]byte, 8)
	m.CopyIn(quickVA+proc.PageSize, got)
	if !bytes.Equal(got, make([]byte, 8)) {
		t.Errorf("a quick page reads %v, want zeros", got)
	}
}

// Declined, with nothing changed: a busy Mem lock (never waited for), an
// address in no area, a write to a read-only area, a file's area, PROT_NONE.
// A copy-on-write break is answered (W36-S03).
func TestQuickFillDeclines(t *testing.T) {
	nu := proctest.New()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	m.Reserve(quickVA, proc.PageSize, proc.ProtWrite, false)
	m.Reserve(quickVA+proc.PageSize, proc.PageSize, 0, false)
	m.ReserveFile(quickVA+2*proc.PageSize, proc.PageSize, 0, false, bytes.NewReader([]byte("file")), 0)
	m.Reserve(quickVA+3*proc.PageSize, proc.PageSize, 0, true)
	unlock := proc.LockMem(m)
	done := make(chan bool)
	go func() { done <- m.QuickFill(quickVA, true) }()
	select {
	case ok := <-done:
		if ok {
			t.Error("a busy lock should be declined")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("quickFill waited for a busy lock")
	}
	unlock()
	frames := nu.FramesInUse()
	for _, c := range []struct {
		va    uint64
		write bool
		what  string
	}{
		{quickVA + 8*proc.PageSize, false, "no area"},
		{quickVA + proc.PageSize, true, "a write to a read-only area"},
		{quickVA + 2*proc.PageSize, false, "a file's area"},
		{quickVA + 3*proc.PageSize, false, "PROT_NONE"},
	} {
		if m.QuickFill(c.va, c.write) {
			t.Errorf("%s: filled, want declined", c.what)
		}
	}
	if nu.FramesInUse() != frames {
		t.Error("a declined fault took a frame")
	}
	c := cowMem(t, nu)
	k, err := c.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if !k.QuickFill(cowVA, true) || !writable(nu, k, cowVA) || str(t, c, cowVA, 13) != "parent page 0" {
		t.Error("a copy-on-write break should be answered there (W36-S03), the parent's page kept")
	}
}

// Through the dispatcher: a not-present write fault (error code write|user
// = 6) on fresh mmap memory resumes, and the page is the writer's; one
// outside every area still ends in SIGSEGV from its goroutine.
func TestQuickFaultThroughTheDispatcher(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	buf := uint64(r.call(p, 9, 0, 4096, 3, 0x22, ^uint64(0), 0)) // mmap anonymous
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: proc.FaultBase | 14, Args: [6]uint64{buf, 0x400200, 6}})
	if v := r.await(p.TID()); v != 0 || !writable(r.nu, p.Mem(), buf) {
		t.Fatalf("first write fault: reply %d, writable %v; want a resume and a writable page", v, writable(r.nu, p.Mem(), buf))
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: proc.FaultBase | 14, Args: [6]uint64{buf + 0x100000, 0x400200, 6}})
	if st, why := wait(t, p); st != 139 || why == "" {
		t.Errorf("a fault outside every area: status %d %q, want SIGSEGV", st, why)
	}
}
