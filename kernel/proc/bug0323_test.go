package proc_test

// bug0323_test.go - BUG-0323 (W58-S08): memory and System V IPC. A shared
// mapping made for reading stays so, unmapped addresses are used again,
// mremap minds RLIMIT_AS, and SETVAL ends the SEM_UNDO of others.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

func TestBUG0323ReadOnlySharedMappingsStaySo(t *testing.T) {
	r, p := permRig(t)
	r.write(p, "/tmp/f", "data")
	fd := uint64(r.call(p, nrOpen, r.str(p, scratch, "/tmp/f"), 0))
	id := uint64(r.call(p, nrShmget, 0, 4096, 0o600|0o1000))
	for what, at := range map[string]int64{
		"a file open for reading": r.call(p, 9, 0, 4096, 1, 0x01, fd, 0),
		"a segment, SHM_RDONLY":   r.call(p, nrShmat, id, 0, 0o10000),
	} {
		if at < 0 {
			t.Fatalf("mapping %s = %d", what, at)
		}
		if e := r.call(p, 10, uint64(at), 4096, 3); e != -int64(syscall.EACCES) {
			t.Errorf("mprotect(PROT_WRITE) of %s = %d, want EACCES", what, e)
		}
	}
}

func TestBUG0323AddressesComeBack(t *testing.T) {
	r, p := permRig(t)
	const n = 1 << 45 // 32 TiB: four fill the address space
	for i := 0; i < 12; i++ {
		at := r.call(p, 9, 0, n, 0, 0x22, ^uint64(0), 0)
		if at < 0 {
			t.Fatalf("mmap %d of 32 TiB, the others unmapped = %d", i, at)
		}
		if e := r.call(p, 11, uint64(at), n); e != 0 {
			t.Fatalf("munmap = %d", e)
		}
	}
	if e := r.call(p, 9, 0, 1<<47, 0, 0x22, ^uint64(0), 0); e != -int64(syscall.ENOMEM) {
		t.Errorf("mmap of 128 TiB = %d, want ENOMEM", e)
	}
	if e := r.call(p, 11, 0x10000, ^uint64(0)-0x100); e != -int64(syscall.EINVAL) {
		t.Errorf("munmap around the end of memory = %d, want EINVAL", e)
	}
}

func TestBUG0323MremapFixedShrinks(t *testing.T) {
	r, p := permRig(t)
	const page = 4096
	at := uint64(r.call(p, 9, 0, 8*page, 3, 0x22, ^uint64(0), 0))
	from, to, after := at, at+4*page, at+5*page
	r.str(p, from, "moved")
	r.str(p, from+page, "tail") // moved with the rest it landed on after
	r.str(p, after, "stays")
	if e := r.call(p, 25, from, 3*page, page, 3, to); e != int64(to) {
		t.Fatalf("mremap = %d", e)
	}
	if got := string(read(p, to, 5)) + string(read(p, after, 5)); got != "movedstays" {
		t.Errorf("after a shrinking MREMAP_FIXED: %q, want what lay behind it untouched", got)
	}
}

func TestBUG0323SetvalEndsUndo(t *testing.T) {
	r, p := permRig(t)
	id := uint64(r.call(p, nrSemget, 0, 1, 0o600|0o1000))
	q := r.spawn()
	r.put(q, scratch, []byte{0, 0, 5, 0, 0, 0x10}) // +5, SEM_UNDO
	if e := r.call(q, nrSemop, id, scratch, 1); e != 0 {
		t.Fatalf("semop = %d", e)
	}
	if e := r.call(p, nrSemctl, id, 0, 16, 7); e != 0 { // SETVAL
		t.Fatalf("SETVAL = %d", e)
	}
	r.nu.Inject(proc.Request{TID: q.TID(), Nr: 231})
	q.Wait()
	if v := r.call(p, nrSemctl, id, 0, 12); v != 7 { // GETVAL
		t.Errorf("after the exit the value is %d, want SETVAL's 7", v)
	}
}
