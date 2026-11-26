package proc

import (
	"syscall"
	"testing"
)

// An empty restart block is EINTR, as on Linux (W34-S01).
func TestRestartSyscallIsEINTR(t *testing.T) {
	fn := table[sysRestartSyscall]
	if fn == nil {
		t.Fatal("restart_syscall is not served")
	}
	if res, _ := fn(nil, [6]uint64{}); res != -int64(syscall.EINTR) {
		t.Fatalf("restart_syscall = %d, want -EINTR", res)
	}
}
