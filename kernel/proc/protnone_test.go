// protnone_test.go - W38-S05: PROT_NONE on a touched page takes its
// mapping away (any access faults), keeps its frame, and a later mprotect,
// munmap, MADV_DONTNEED or fork never asks the nucleus to unmap what is
// not mapped.
package proc_test

import (
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const noneVA = 0x700000

func noneMem(t *testing.T) (*proctest.Fake, *proc.Mem) {
	t.Helper()
	nu := proctest.New()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Reserve(noneVA, 2*proc.PageSize, proc.ProtWrite, false); err != nil {
		t.Fatal(err)
	}
	if f := m.FaultIn(noneVA, true); f != proc.FaultResume {
		t.Fatalf("first touch: %v", f)
	}
	if err := m.CopyOut(noneVA, []byte{7}); err != nil {
		t.Fatal(err)
	}
	if err := m.Protect(noneVA, 2*proc.PageSize, 0, true); err != nil {
		t.Fatalf("PROT_NONE: %v", err)
	}
	if _, mapped := nu.Prot(m.Space(), noneVA); mapped {
		t.Fatal("a PROT_NONE page is still mapped")
	}
	return nu, m
}

func TestProtNoneRoundTrip(t *testing.T) {
	nu, m := noneMem(t)
	if f := m.FaultIn(noneVA, false); f != proc.FaultSignal {
		t.Fatalf("read of a PROT_NONE page: %v, want FaultSignal", f)
	}
	var b [1]byte
	if err := m.CopyIn(noneVA, b[:]); err == nil {
		t.Fatal("the kernel read a PROT_NONE page")
	}
	if err := m.Protect(noneVA, 2*proc.PageSize, 0, true); err != nil {
		t.Fatalf("PROT_NONE twice: %v", err)
	}
	if err := m.Protect(noneVA, 2*proc.PageSize, 0, false); err != nil {
		t.Fatalf("back to PROT_READ: %v", err)
	}
	if _, mapped := nu.Prot(m.Space(), noneVA); !mapped {
		t.Fatal("PROT_READ did not map the page again")
	}
	if err := m.CopyIn(noneVA, b[:]); err != nil || b[0] != 7 {
		t.Fatalf("contents after PROT_READ: %v %d, want 7", err, b[0])
	}
}

func TestProtNoneUnmapAndZero(t *testing.T) {
	_, m := noneMem(t)
	m.Zero(noneVA, proc.PageSize)
	if err := m.Unmap(noneVA, 2*proc.PageSize); err != nil {
		t.Fatalf("munmap of a PROT_NONE page: %v", err)
	}
}

func TestProtNoneFork(t *testing.T) {
	nu, m := noneMem(t)
	c, err := m.Clone()
	if err != nil {
		t.Fatalf("fork with a PROT_NONE page: %v", err)
	}
	if _, mapped := nu.Prot(c.Space(), noneVA); mapped {
		t.Fatal("the child's PROT_NONE page is mapped")
	}
	if err := c.Protect(noneVA, proc.PageSize, 0, false); err != nil {
		t.Fatalf("the child's PROT_READ: %v", err)
	}
	var b [1]byte
	if err := c.CopyIn(noneVA, b[:]); err != nil || b[0] != 7 {
		t.Fatalf("the child's contents: %v %d, want 7", err, b[0])
	}
}
