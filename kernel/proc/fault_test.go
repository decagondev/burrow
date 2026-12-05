// fault_test.go - W44-S01: a fault the kernel does not answer is reported
// with Linux's signal, si_code and si_addr and the sigcontext's err, trapno
// and cr2; a file page past the end is SIGBUS.
package proc_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const (
	faultVA    = 0x600000
	faultStack = 0x700000
	scErr      = 152 // in the sigcontext
	scTrapno   = 160
	scCR2      = 176
)

func faultMem(t *testing.T) *proc.Mem {
	t.Helper()
	m, err := proc.NewMem(proctest.New())
	if err != nil {
		t.Fatal(err)
	}
	m.Reserve(faultVA, proc.PageSize, 0, false)                   // read-only
	m.Reserve(faultVA+proc.PageSize, proc.PageSize, 0, true)      // PROT_NONE, a guard page
	m.Reserve(faultStack, 4*proc.PageSize, proc.ProtWrite, false) // the signal stack
	m.ReserveFile(faultVA+4*proc.PageSize, 2*proc.PageSize, 0, false, bytes.NewReader([]byte("ten bytes!")), 0)
	return m
}

// SEGV_ACCERR where an area or page is, SEGV_MAPERR where nothing is.
func TestSegvCode(t *testing.T) {
	m := faultMem(t)
	for _, c := range []struct {
		va   uint64
		want int32
	}{{0x10, 1}, {faultVA + 8, 2}, {faultVA + proc.PageSize + 8, 2}, {faultVA + 3*proc.PageSize, 1}, {proc.UserTop, 1}} {
		if got := proc.SegvCode(m, c.va); got != c.want {
			t.Errorf("segvCode(%#x) = %d, want %d", c.va, got, c.want)
		}
	}
}

// A file mapping's last partial page fills with zeros past the end; a page
// wholly past the end is SIGBUS, as Linux.
func TestFaultPastFileEnd(t *testing.T) {
	m := faultMem(t)
	if got := m.FaultIn(faultVA+4*proc.PageSize+100, false); got != proc.FaultResume {
		t.Errorf("the file's last page: %v, want resume", got)
	}
	if got := m.FaultIn(faultVA+5*proc.PageSize, false); got != proc.FaultBus {
		t.Errorf("a page past the file's end: %v, want SIGBUS", got)
	}
}

// Each fault's signal, siginfo and sigcontext, as Linux reports them.
func TestFaultFrames(t *testing.T) {
	const rip = 0x401234
	le := binary.LittleEndian
	for _, c := range []struct {
		name                  string
		vector, cr2, errCode  uint64
		bus                   bool
		sig                   int
		code                  int32
		addr, trapno, wantCR2 uint64
	}{
		{"null load", 14, 0x10, 4, false, 11, 1, 0x10, 14, 0x10},
		{"read-only store", 14, faultVA + 8, 7, false, 11, 2, faultVA + 8, 14, faultVA + 8},
		{"guard page", 14, faultVA + proc.PageSize, 6, false, 11, 2, faultVA + proc.PageSize, 14, faultVA + proc.PageSize},
		{"past the file", 14, faultVA + 5*proc.PageSize, 4, true, 7, 2, faultVA + 5*proc.PageSize, 14, faultVA + 5*proc.PageSize},
		{"#GP", 13, 0x55, 0, false, 11, 0x80, 0, 13, 0},
		{"ud2", 6, 0x55, 0, false, 4, 2, rip, 6, 0},
		{"divide", 0, 0x55, 0, false, 8, 1, rip, 0, 0},
	} {
		r := proc.Request{Nr: proc.FaultBase | c.vector, Args: [6]uint64{c.cr2, rip, c.errCode}}
		sig, si, sc, err := proc.FaultFrame(faultMem(t), r, c.bus, faultStack+4*proc.PageSize)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		code, addr := int32(le.Uint32(si[8:])), le.Uint64(si[16:])
		if sig != c.sig || int32(le.Uint32(si[0:])) != int32(c.sig) || code != c.code || addr != c.addr {
			t.Errorf("%s: signal %d code %d addr %#x, want %d %d %#x", c.name, sig, code, addr, c.sig, c.code, c.addr)
		}
		if e, tn, cr := le.Uint64(sc[scErr:]), le.Uint64(sc[scTrapno:]), le.Uint64(sc[scCR2:]); e != c.errCode || tn != c.trapno || cr != c.wantCR2 {
			t.Errorf("%s: err %#x trapno %d cr2 %#x, want %#x %d %#x", c.name, e, tn, cr, c.errCode, c.trapno, c.wantCR2)
		}
	}
}
