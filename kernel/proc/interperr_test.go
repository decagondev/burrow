package proc_test

// interperr_test.go - BUG-0068: an execve of a dynamic program whose
// interpreter (musl's loader) is missing says ENOENT, as Linux does, not
// ENOEXEC; a shell that saw ENOEXEC ran the ELF file as a script.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0068).

import (
	"syscall"
	"testing"
	"testing/fstest"
)

// dynamicProgram is program() with a PT_INTERP naming interp.
func dynamicProgram(interp string) []byte {
	const interpOff = 0x300
	f := buildELF(2, 0x400200, []seg{{vaddr: 0x400000, off: 0, memsz: 0x1000, flags: pfR | pfX, data: make([]byte, 0x200)}}, 3)
	ph := f[64+56:] // the PT_INTERP after the one PT_LOAD
	le.PutUint32(ph[4:], pfR)
	le.PutUint64(ph[8:], interpOff)
	le.PutUint64(ph[32:], uint64(len(interp)+1))
	le.PutUint64(ph[40:], uint64(len(interp)+1))
	copy(f[interpOff:], interp)
	return f
}

func TestBug0068MissingInterpreterIsENOENT(t *testing.T) {
	r := newRigWith(t, fstest.MapFS{"bin/dyn": {Data: dynamicProgram("/lib/ld-musl-x86_64.so.1"), Mode: 0o755}})
	p := r.spawn()
	if e := r.call(p, 59, r.str(p, scratch, "/bin/dyn"), 0, 0); e != -int64(syscall.ENOENT) {
		t.Errorf("execve of a program whose loader is missing = %d, want ENOENT", e)
	}
	if e := r.call(p, 59, r.str(p, scratch, "/bin/prog"), 0, 0); e != 0 {
		t.Errorf("execve of a static program after it = %d", e)
	}
}
