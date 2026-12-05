package proc

// getcpu.go - getcpu(2) (W44-S04): the CPU the calling thread entered the
// kernel on and its node, always 0 (one memory node, mempolicy.go). The
// nucleus keeps each thread's last CPU (nu_uthread_cpu, CPUer); a thread
// waiting on Go last ran there. Programs mostly ask the vDSO (RDTSCP's
// TSC_AUX, user/vdso/vdso.c); this is musl's fallback and what a program
// that calls the system call itself gets. The third argument, a cache, is
// ignored as on Linux since 2.6.24. Never answers a CPU that is not online.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S04).

import (
	"encoding/binary"
	"syscall"
)

// CPUer is what a Nucleus may also offer (W44-S04, nu_uthread_cpu): the
// CPU a thread last ran on.
type CPUer interface {
	CPUOf(tid uint64) (int, error)
}

// getcpu(cpu, node, tcache).
func sysGetcpuFn(t *Thread, a [6]uint64) (int64, bool) {
	cpu := 0
	if c, isC := t.p.sys.nu.(CPUer); isC {
		if n, err := c.CPUOf(t.nt); err == nil && n >= 0 && n < numCPU() {
			cpu = n
		}
	}
	for i, v := range []int{cpu, 0} {
		if a[i] == 0 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(v))
		if err := t.p.Mem().CopyOut(a[i], b[:]); err != nil {
			return ok(-int64(syscall.EFAULT))
		}
	}
	return ok(0)
}

func init() { ttable[309] = sysGetcpuFn }
