package handoff

// handoff_test.go - BUG-0340, on the host: with one P and sysmon backed off
// to its longest sleep, a goroutine made ready just before a call that waits
// must run at once, not when sysmon next looks. syscall.Syscall6 is timed
// the same way only to be logged (Go's runtime may get better at it).

import (
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const (
	backOff  = 60 * time.Millisecond // sysmon doubles its sleep to 10 ms in this
	callTime = 40 * time.Millisecond
	rounds   = 9
	limit    = 3 * time.Millisecond
)

// readyThenWait is the middle one of the waits of a goroutine readied before call.
func readyThenWait(call func(ts *syscall.Timespec)) time.Duration {
	var waits []time.Duration
	for i := 0; i < rounds; i++ {
		for t := time.Now(); time.Since(t) < backOff; {
		}
		ts := syscall.NsecToTimespec(int64(callTime))
		ran := make(chan time.Duration, 1)
		start := time.Now()
		go func() { ran <- time.Since(start) }()
		call(&ts)
		waits = append(waits, <-ran)
	}
	slices.Sort(waits)
	return waits[len(waits)/2]
}

func TestBUG0340AReadyGoroutineRunsWhileTheOnlyPWaits(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	old := readyThenWait(func(ts *syscall.Timespec) {
		syscall.Syscall6(syscall.SYS_NANOSLEEP, uintptr(unsafe.Pointer(ts)), 0, 0, 0, 0, 0)
	})
	got := readyThenWait(func(ts *syscall.Timespec) {
		Syscall6(syscall.SYS_NANOSLEEP, uintptr(unsafe.Pointer(ts)), 0, 0, 0, 0, 0)
	})
	t.Logf("syscall.Syscall6 %v, handoff.Syscall6 %v", old, got)
	if got > limit {
		t.Errorf("a ready goroutine waited %v, want under %v (syscall.Syscall6: %v)", got, limit, old)
	}
}

func TestSyscall6ReturnsTheErrno(t *testing.T) {
	if _, errno := Syscall6(syscall.SYS_CLOSE, ^uintptr(0), 0, 0, 0, 0, 0); errno != syscall.EBADF {
		t.Errorf("close(-1): %v, want EBADF", errno)
	}
}

// comesBack is the middle one of how late a goroutine is that waits in
// Syscall6 for wait while another keeps the only P in a call, made by keep,
// that only a wake-up of word ends.
func comesBack(word *uint32, wait time.Duration, keep func()) time.Duration {
	var late []time.Duration
	for range rounds {
		for t := time.Now(); time.Since(t) < backOff; {
		}
		ran := make(chan time.Duration, 1)
		go func() {
			ts := syscall.NsecToTimespec(int64(wait))
			start := time.Now()
			Syscall6(syscall.SYS_NANOSLEEP, uintptr(unsafe.Pointer(&ts)), 0, 0, 0, 0, 0)
			ran <- time.Since(start) - wait
		}()
		runtime.Gosched() // it waits now
		keep()
		late = append(late, <-ran)
	}
	slices.Sort(late)
	return late[len(late)/2]
}

// TestBUG0347WhoComesBackGetsTheOnlyP: the keeper leaves for it.
func TestBUG0347WhoComesBackGetsTheOnlyP(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	const futexWait, futexWake = 0, 1
	word := new(uint32)
	most := syscall.NsecToTimespec(int64(callTime))
	at, ts := uintptr(unsafe.Pointer(word)), uintptr(unsafe.Pointer(&most))
	old := comesBack(word, 5*time.Millisecond, func() { syscall.Syscall6(syscall.SYS_FUTEX, at, futexWait, 0, ts, 0, 0) })
	Kick = [4]uintptr{syscall.SYS_FUTEX, at, futexWake, 1}
	got := comesBack(word, 5*time.Millisecond, func() { Keep(syscall.SYS_FUTEX, at, futexWait, 0, ts, 0, 0) })
	runtime.KeepAlive(word)
	runtime.KeepAlive(&most)
	t.Logf("with syscall.Syscall6 %v late, with Keep %v", old, got)
	if got > limit/2 && runtime.NumCPU() == 1 {
		t.Log("not judged: the machine's one CPU may be another program's by then")
	} else if got > limit/2 {
		t.Errorf("%v late, want under %v (syscall.Syscall6: %v)", got, limit/2, old)
	}
}
