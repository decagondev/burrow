package proc_test

import (
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const cowVA = 0x400000

// cowMem is a process memory with two written pages at cowVA.
func cowMem(t *testing.T, nu *proctest.Fake) *proc.Mem {
	t.Helper()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.MapAnon(cowVA, 2*proc.PageSize, proc.ProtWrite); err != nil {
		t.Fatal(err)
	}
	m.CopyOut(cowVA, []byte("parent page 0"))
	m.CopyOut(cowVA+proc.PageSize, []byte("parent page 1"))
	return m
}

func str(t *testing.T, m *proc.Mem, va uint64, n int) string {
	t.Helper()
	b := make([]byte, n)
	if err := m.CopyIn(va, b); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func pa(t *testing.T, nu *proctest.Fake, m *proc.Mem, va uint64) uint64 {
	t.Helper()
	p, ok := nu.PA(m.Space(), va)
	if !ok {
		t.Fatalf("%#x not mapped", va)
	}
	return p
}

func writable(nu *proctest.Fake, m *proc.Mem, va uint64) bool {
	p, _ := nu.Prot(m.Space(), va)
	return p&proc.ProtWrite != 0
}

func TestCowForkSharesThenCopiesOnWrite(t *testing.T) {
	nu := proctest.New()
	m := cowMem(t, nu)
	before := nu.FramesInUse()
	c, err := m.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if nu.FramesInUse() != before {
		t.Fatalf("fork took %d frames, want none", nu.FramesInUse()-before)
	}
	if pa(t, nu, m, cowVA) != pa(t, nu, c, cowVA) || writable(nu, m, cowVA) || writable(nu, c, cowVA) {
		t.Fatal("after fork the page should be one frame, read-only in both")
	}
	if err := c.CopyOut(cowVA, []byte("child ")); err != nil { // the kernel writing (read(2) into a buffer)
		t.Fatal(err)
	}
	if str(t, m, cowVA, 13) != "parent page 0" || str(t, c, cowVA, 13) != "child  page 0" {
		t.Fatalf("parent %q, child %q", str(t, m, cowVA, 13), str(t, c, cowVA, 13))
	}
	if pa(t, nu, m, cowVA) == pa(t, nu, c, cowVA) || !writable(nu, c, cowVA) || nu.FramesInUse() != before+1 {
		t.Fatal("the child's write should have copied exactly one page")
	}
	if pa(t, nu, m, cowVA+proc.PageSize) != pa(t, nu, c, cowVA+proc.PageSize) {
		t.Fatal("the page nobody wrote should still be shared")
	}
	// the parent is now the frame's last owner: a write fault takes it back, no copy
	old := pa(t, nu, m, cowVA)
	if f := m.FaultIn(cowVA+8, true); f != proc.FaultResume {
		t.Fatalf("write fault = %v, want resume", f)
	}
	if pa(t, nu, m, cowVA) != old || !writable(nu, m, cowVA) || nu.FramesInUse() != before+1 {
		t.Fatal("the last owner's write fault should reuse its frame")
	}
	if f := m.FaultIn(cowVA+proc.PageSize, true); f != proc.FaultResume || str(t, c, cowVA+proc.PageSize, 13) != "parent page 1" {
		t.Fatal("a write fault on a shared page should copy it for the writer")
	}
}

func TestCowThreeOwnersAnyExitOrder(t *testing.T) {
	nu := proctest.New()
	base := nu.FramesInUse()
	m := cowMem(t, nu)
	c1, _ := m.Clone()
	c2, _ := c1.Clone()
	if nu.FramesInUse() != base+2 {
		t.Fatalf("%d frames in use, want 2", nu.FramesInUse()-base)
	}
	c1.CopyOut(cowVA, []byte("c1"))
	m.Close()
	if str(t, c2, cowVA, 13) != "parent page 0" || str(t, c1, cowVA, 2) != "c1" {
		t.Fatal("after the parent exits its children keep their bytes")
	}
	c1.Close()
	if str(t, c2, cowVA+proc.PageSize, 13) != "parent page 1" {
		t.Fatal("the last child lost a page")
	}
	c2.Close()
	if nu.FramesInUse() != base {
		t.Fatalf("%d frames leaked", nu.FramesInUse()-base)
	}
}

func TestCowZeroKeepsTheSiblingsPage(t *testing.T) {
	nu := proctest.New()
	m := cowMem(t, nu)
	c, _ := m.Clone()
	m.Zero(cowVA, proc.PageSize) // madvise(MADV_DONTNEED) on a page outside any area clears it
	if str(t, m, cowVA, 6) != "\x00\x00\x00\x00\x00\x00" || str(t, c, cowVA, 13) != "parent page 0" {
		t.Fatalf("parent %q, child %q", str(t, m, cowVA, 6), str(t, c, cowVA, 13))
	}
}

func TestCowReadOnlyPageStillFaults(t *testing.T) {
	nu := proctest.New()
	m, _ := proc.NewMem(nu)
	m.MapAnon(cowVA, proc.PageSize, 0) // read-only: reading is always allowed
	c, _ := m.Clone()
	if f := c.FaultIn(cowVA, true); f != proc.FaultSignal {
		t.Fatalf("write to a read-only page after fork = %v, want SIGSEGV", f)
	}
	if err := c.CopyOut(cowVA, []byte("x")); err == nil {
		t.Fatal("the kernel wrote a read-only page")
	}
}

// Through the dispatcher, as the nucleus reports it: a write to a present,
// read-only page (error code present|write|user = 7) after fork resumes,
// and only the writer's copy changes. A write to a page that is read-only
// for real is still SIGSEGV.
func TestCowWriteFaultThroughTheDispatcher(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	buf := uint64(r.call(p, 9, 0, 4096, 3, 0x22, ^uint64(0), 0))
	r.str(p, buf, "before fork")
	kid := r.call(p, 57)
	if kid <= 0 {
		t.Fatalf("fork = %d", kid)
	}
	shared := pa(t, r.nu, p.Mem(), buf)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: proc.FaultBase | 14, Args: [6]uint64{buf, 0x400200, 7}})
	if v := r.await(p.TID()); v != 0 {
		t.Fatalf("write fault on a shared page: reply %d, want a resume", v)
	}
	if pa(t, r.nu, p.Mem(), buf) == shared || !writable(r.nu, p.Mem(), buf) {
		t.Error("the writer should have its own writable copy now")
	}
	ro := uint64(r.call(p, 9, 0, 4096, 1, 0x22, ^uint64(0), 0)) // PROT_READ
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: proc.FaultBase | 14, Args: [6]uint64{ro, 0x400200, 7}})
	if st, why := wait(t, p); st != 139 || why == "" {
		t.Errorf("write to a read-only page: status %d %q, want SIGSEGV", st, why)
	}
}

// plainNucleus hides the fake's BatchMapper: fork then maps page by page.
type plainNucleus struct{ proc.Nucleus }

// W18-S06: fork uses the batched calls where the nucleus has them (a few
// calls, not three a page) and gives the same result either way.
func TestCowForkBatchedAndPageByPage(t *testing.T) {
	for _, batched := range []bool{true, false} {
		fake := proctest.New()
		var nu proc.Nucleus = fake
		if !batched {
			nu = plainNucleus{fake}
		}
		m, err := proc.NewMem(nu)
		if err != nil {
			t.Fatal(err)
		}
		const pages = 300
		m.MapAnon(cowVA, pages*proc.PageSize, proc.ProtWrite)
		m.CopyOut(cowVA+7*proc.PageSize, []byte("page seven"))
		calls := fake.BatchCalls()
		c, err := m.Clone()
		if err != nil {
			t.Fatal(err)
		}
		if made := fake.BatchCalls() - calls; batched && (made == 0 || made > 4) || !batched && made != 0 {
			t.Errorf("batched %v: %d batch calls for a %d-page fork", batched, made, pages)
		}
		if writable(fake, m, cowVA) || writable(fake, c, cowVA+299*proc.PageSize) || str(t, c, cowVA+7*proc.PageSize, 10) != "page seven" {
			t.Errorf("batched %v: the fork is not a read-only share", batched)
		}
		c.CopyOut(cowVA+7*proc.PageSize, []byte("CHILD"))
		if str(t, m, cowVA+7*proc.PageSize, 10) != "page seven" {
			t.Errorf("batched %v: the child's write reached the parent", batched)
		}
	}
}

// BUG-0027: two threads of one process fault on the same page on different
// CPUs; the second takes the lock after the first filled the page or broke
// its copy-on-write. Its fault must resume, not raise SIGSEGV.
func TestBUG0027SecondFaultOnAPageAlreadyHandledResumes(t *testing.T) {
	nu := proctest.New()
	m := cowMem(t, nu)
	c, err := m.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if f := c.FaultIn(cowVA, true); f != proc.FaultResume {
		t.Fatalf("first write fault = %v, want resume (copy)", f)
	}
	if f := c.FaultIn(cowVA, true); f != proc.FaultResume {
		t.Fatalf("second write fault after the copy = %v, want resume", f)
	}
	if f := c.FaultIn(cowVA+proc.PageSize, false); f != proc.FaultResume {
		t.Fatalf("not-present read fault on a backed page = %v, want resume", f)
	}
}

// BUG-0028: clone in the process shape onto a new stack (musl's posix_spawn,
// so system(): CLONE_VM|CLONE_VFORK|SIGCHLD) starts the child on that
// stack, where __clone left the function it runs; a plain fork keeps the
// caller's. Since W41-S09 the parent waits until the child exits.
func TestBUG0028VforkCloneStartsOnItsStack(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const stack = scratch + 0x800
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 56, Args: [6]uint64{0x100 | 0x4000 | 17, stack}}) // CLONE_VM|CLONE_VFORK|SIGCHLD
	kid := r.waitNewThread(p.TID())
	if got := r.nu.Snapshot(kid).RSP; got != stack {
		t.Errorf("child starts with RSP %#x, want the given stack %#x", got, uint64(stack))
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231}) // exit_group: the parent runs again
	if pid := r.await(p.TID()); pid <= 0 {
		t.Fatalf("clone = %d", pid)
	}
	parentRSP := r.nu.Snapshot(p.TID()).RSP
	r.call(p, 57)                                                        // fork
	if got := r.nu.Snapshot(r.newestThread(kid)).RSP; got != parentRSP { // the thread after the first child
		t.Errorf("fork's child RSP %#x, want the parent's %#x", got, parentRSP)
	}
}
