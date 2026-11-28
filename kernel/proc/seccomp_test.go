package proc_test

// seccomp_test.go - seccomp through the dispatcher (W38-S02, PIT-157):
// a filter answers every call, whether the dispatcher would have answered
// it itself (quick.go) or in a goroutine, and a call it allows still runs.

import (
	"encoding/binary"
	"testing"

	"burrow/kernel/proc"
)

const nrSeccomp, nrPrctl, nrGetppid, nrExit, nrExitGroup = 317, 157, 110, 60, 231

// installFilter puts prog (classic BPF, 8 bytes an instruction) on p's thread.
func (r *rig) installFilter(pp *proc.Process, prog [][4]uint32) int64 {
	code := make([]byte, 8*len(prog))
	for i, in := range prog {
		binary.LittleEndian.PutUint16(code[8*i:], uint16(in[0]))
		code[8*i+2], code[8*i+3] = byte(in[1]), byte(in[2])
		binary.LittleEndian.PutUint32(code[8*i+4:], in[3])
	}
	r.put(pp, scratch+1024, code)
	var fprog [16]byte
	binary.LittleEndian.PutUint16(fprog[:], uint16(len(prog)))
	binary.LittleEndian.PutUint64(fprog[8:], scratch+1024)
	r.put(pp, scratch+512, fprog[:])
	return r.call(pp, nrSeccomp, 1, 0, scratch+512)
}

func TestSeccompAnswersEveryCall(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	// exit and exit_group pass; everything else is ERRNO 99
	prog := [][4]uint32{
		{0x20, 0, 0, 0},               // ld nr
		{0x15, 2, 0, nrExit},          // jeq exit -> allow
		{0x15, 1, 0, nrExitGroup},     // jeq exit_group -> allow
		{0x06, 0, 0, 0x00050000 | 99}, // ret ERRNO|99
		{0x06, 0, 0, 0x7fff0000},      // ret ALLOW
	}
	if e := r.installFilter(p, prog); e != 0 {
		t.Fatalf("seccomp(SET_MODE_FILTER) = %d", e)
	}
	for nr := uint64(0); nr < 460; nr++ {
		if nr == nrExit || nr == nrExitGroup {
			continue
		}
		if got := r.call(p, nr); got != -99 {
			t.Errorf("call %d: %d, want -99", nr, got)
		}
	}
}

func TestSeccompAllowsAndRefuses(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	ppid := r.call(p, nrGetppid)
	// getppid with a0 == 7 refused; any other getppid allowed
	prog := [][4]uint32{
		{0x20, 0, 0, 0},
		{0x15, 0, 3, nrGetppid},
		{0x20, 0, 0, 16}, // ld a0
		{0x15, 0, 1, 7},
		{0x06, 0, 0, 0x00050000 | 13},
		{0x06, 0, 0, 0x7fff0000},
	}
	if e := r.installFilter(p, prog); e != 0 {
		t.Fatalf("install = %d", e)
	}
	if got := r.call(p, nrGetppid); got != ppid {
		t.Errorf("getppid() = %d, want %d", got, ppid)
	}
	if got := r.call(p, nrGetppid, 7); got != -13 {
		t.Errorf("getppid(7) = %d, want -13", got)
	}
	if got := r.call(p, nrPrctl, 21); got != 2 { // PR_GET_SECCOMP
		t.Errorf("PR_GET_SECCOMP = %d", got)
	}
	if got := r.installFilter(p, [][4]uint32{{0x20, 0, 0, 2}, {0x06, 0, 0, 0x7fff0000}}); got != -22 {
		t.Errorf("an unaligned load: %d, want EINVAL", got)
	}
}
