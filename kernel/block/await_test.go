package block

import (
	"testing"
	"time"
)

// BUG-0082: the boot waits for a disk that comes late, and gives up after
// the time it was given when the disk never comes.
func TestBug0082AwaitLateDisk(t *testing.T) {
	calls := 0
	waited, ok := Await(func() bool { calls++; return calls == 4 }, time.Second, time.Millisecond)
	if !ok || calls != 4 || waited > 500*time.Millisecond {
		t.Fatalf("ok %v after %d calls, %v", ok, calls, waited)
	}
	start := time.Now()
	if _, ok := Await(func() bool { return false }, 30*time.Millisecond, 5*time.Millisecond); ok {
		t.Fatal("a disk that never came was found")
	}
	if d := time.Since(start); d < 30*time.Millisecond || d > time.Second {
		t.Fatalf("gave up after %v", d)
	}
	if _, ok := Await(func() bool { return true }, 0, time.Hour); !ok {
		t.Fatal("a disk already there was waited for")
	}
}
