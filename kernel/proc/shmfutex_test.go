package proc_test

// shmfutex_test.go - futexes on shared memory (W29-S02): a word on a
// MAP_SHARED page is one queue for every process that maps it, so a wake in
// the parent reaches a wait in its child (musl's process-shared semaphores,
// CPython's multiprocessing locks); with FUTEX_PRIVATE_FLAG it stays the
// caller's.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestFutexOnSharedMemoryCrossesProcesses(t *testing.T) {
	for _, c := range []struct {
		private uint64
		woken   bool
	}{{0, true}, {128, false}} {
		r := newRig(t)
		p := r.spawn()
		addr := r.call(p, 9, 0, 4096, 3, 0x21, ^uint64(0), 0) // mmap(MAP_SHARED|MAP_ANONYMOUS, RW)
		if addr < 0 {
			t.Fatalf("mmap = %d", addr)
		}
		r.put(p, uint64(addr), make([]byte, 4))
		r.call(p, 57) // fork
		kid := r.newestThread(p.TID())
		timeout := uint64(0)
		if !c.woken {
			r.putTimespec(p, scratch, 100*time.Millisecond) // the child's stack page is its own copy
			timeout = scratch
		}
		r.nu.Inject(proc.Request{TID: kid, Nr: 202, Args: [6]uint64{uint64(addr), c.private, 0, timeout}})
		time.Sleep(20 * time.Millisecond)
		woke := r.call(p, 202, uint64(addr), 1|c.private, 1)
		got := r.await(kid)
		switch {
		case c.woken && (woke != 1 || got != 0):
			t.Errorf("shared: the parent woke %d, the child's wait = %d; want 1 and 0", woke, got)
		case !c.woken && (woke != 0 || got != -int64(syscall.ETIMEDOUT)):
			t.Errorf("private: the parent woke %d, the child's wait = %d; want 0 and ETIMEDOUT", woke, got)
		}
	}
}

// BUG-0039: a mapping keeps its object. sem_open writes a semaphore, maps
// it and closes the descriptor; the fork method unlinks the name at once.
// The first touch of the mapping must still find what was written.
func TestBug0039MappingKeepsAnUnlinkedObject(t *testing.T) {
	r, p := permRig(t)
	fd := r.call(p, nrOpen, r.str(p, scratch, "/dev/shm/sem.mp"), 0x40|0x80|2, 0o600)
	r.put(p, scratch+512, []byte("sem!"))
	r.call(p, 1, uint64(fd), scratch+512, 4)
	addr := r.call(p, 9, 0, 4096, 3, 0x01, uint64(fd), 0) // mmap(MAP_SHARED, RW)
	if addr < 0 {
		t.Fatalf("mmap = %d", addr)
	}
	r.call(p, 3, uint64(fd))
	r.call(p, nrUnlink, r.str(p, scratch, "/dev/shm/sem.mp"))
	if got := string(read(p, uint64(addr), 4)); got != "sem!" {
		t.Errorf("the mapping reads %q after close and unlink, want %q", got, "sem!")
	}
}
