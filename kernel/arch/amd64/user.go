//go:build burrow

package amd64

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"burrow/kernel/handoff"
	"burrow/kernel/proc"
)

// Nucleus calls for user processes (NUCLEUS_ABI.md 0x1010-0x1024).
const (
	nrASCreate      = 0x1010
	nrASMap         = 0x1011
	nrASUnmap       = 0x1012
	nrPageAlloc     = 0x1014
	nrPageFree      = 0x1015
	nrMemInfo       = 0x1006
	nrSetRealtime   = 0x1007
	nrASDestroy     = 0x1016
	nrASProtect     = 0x1017
	nrASMapBatch    = 0x1018
	nrASBarrier     = 0x1037 // W44-S03
	nrUthreadCPU    = 0x1038 // W44-S04
	nrASQuickFill   = 0x103A // W55-S02
	nrUThreadCreate = 0x1020
	nrSyscallWait   = 0x1021
	nrSyscallReply  = 0x1022
	nrUThreadKill   = 0x1023
	nrUThreadSetFS  = 0x1024
	nrUThreadRegs   = 0x1025
	nrUThreadFrom   = 0x1026
	nrUThreadSpace  = 0x1027
	nrUThreadIntr   = 0x1028

	nrSyscallReplyWait = 0x102D // W25-S03
	nrSyscallKick      = 0x103B // BUG-0347
)

// Nucleus is the real proc.Nucleus.
type Nucleus struct{}

var _ proc.Nucleus = Nucleus{}

// raw makes nucleus call nr. Callers pass buffers as
// uintptr(unsafe.Pointer(&x[0])), so uintptrescapes moves x to the heap and
// keeps it there for the call (BUG-0034): a stack array could move when the
// goroutine's stack grew, and the nucleus would write the old copy.
//
//go:uintptrescapes
func raw(nr uintptr, a ...uintptr) (uintptr, error) {
	var args [6]uintptr
	copy(args[:], a)
	r, _, errno := syscall.RawSyscall6(nr, args[0], args[1], args[2], args[3], args[4], args[5])
	if errno != 0 {
		return 0, errno
	}
	return r, nil
}

// blocking is for calls that wait: the P goes elsewhere at once (BUG-0340); its
// buffers stay on the heap for the call, as raw's (BUG-0034).
//
//go:uintptrescapes
func blocking(nr uintptr, a ...uintptr) (uintptr, error) {
	var args [6]uintptr
	copy(args[:], a)
	r, errno := handoff.Syscall6(nr, args[0], args[1], args[2], args[3], args[4], args[5])
	if errno != 0 {
		return 0, errno
	}
	return r, nil
}

func (Nucleus) NewSpace() (uint64, error) {
	r, err := raw(nrASCreate)
	return uint64(r), err
}

func (Nucleus) DestroySpace(as uint64) error { _, err := raw(nrASDestroy, uintptr(as)); return err }

func (Nucleus) Map(as, va, pa, n uint64, prot proc.Prot) error {
	_, err := raw(nrASMap, uintptr(as), uintptr(va), uintptr(pa), uintptr(n), uintptr(prot))
	return err
}

func (Nucleus) Unmap(as, va, n uint64) error {
	_, err := raw(nrASUnmap, uintptr(as), uintptr(va), uintptr(n))
	return err
}

// Barrier returns once every CPU running space as (0: every CPU) has
// taken an interrupt, a full barrier (W44-S03, nu_as_barrier; membarrier).
func (Nucleus) Barrier(as uint64) error {
	_, err := raw(nrASBarrier, uintptr(as))
	return err
}

// CPUOf is the CPU thread tid last ran on: for a thread waiting on Go, the
// one whose gate it entered (W44-S04, nu_uthread_cpu; getcpu).
func (Nucleus) CPUOf(tid uint64) (int, error) {
	r, err := raw(nrUthreadCPU, uintptr(tid))
	return int(r), err
}

// Protect maps every mapped page of [va, va+n) again with prot (W18-S06).
func (Nucleus) Protect(as, va, n uint64, prot proc.Prot) error {
	_, err := raw(nrASProtect, uintptr(as), uintptr(va), uintptr(n), uintptr(prot))
	return err
}

// MapBatch maps the entries' pages (at most proc.MapBatchMax) in one call.
func (Nucleus) MapBatch(as uint64, e []proc.MapEntry) error {
	if len(e) == 0 {
		return nil
	}
	_, err := raw(nrASMapBatch, uintptr(as), uintptr(unsafe.Pointer(&e[0])), uintptr(len(e)))
	runtime.KeepAlive(e)
	return err
}

// QuickFill has the nucleus fill first touches in as from the share in the
// frames share and log (W55-S02, nu_as_quickfill; proc/quickshare.go).
func (Nucleus) QuickFill(as, share, log uint64) error {
	_, err := raw(nrASQuickFill, uintptr(as), uintptr(share), uintptr(log))
	return err
}

func (Nucleus) PageAlloc() (uint64, error) {
	r, err := raw(nrPageAlloc, 1)
	return uint64(r), err
}

// PageAllocBelow is PageAlloc for a frame that ends at or below limit
// (a multiple of 4 KiB; BUG-0243).
func (Nucleus) PageAllocBelow(limit uint64) (uint64, error) {
	r, err := raw(nrPageAlloc, 1, uintptr(limit))
	return uint64(r), err
}

func (Nucleus) PageFree(pa uint64) { raw(nrPageFree, uintptr(pa), 1) }

func (Nucleus) MemInfo() (totalBytes, freeBytes uint64) {
	var m [2]uint64
	raw(nrMemInfo, uintptr(unsafe.Pointer(&m[0])))
	return m[0], m[1]
}

// SetRealtime makes t the wall time the nucleus answers CLOCK_REALTIME with
// (the Go runtime's time.Now included).
func SetRealtime(t time.Time) { raw(nrSetRealtime, uintptr(t.UnixNano())) }

func (Nucleus) Frame(pa uint64) []byte { return PhysBytes(pa, proc.PageSize) }

func (Nucleus) StartThread(as, rip, rsp, fs uint64) (uint64, error) {
	r, err := raw(nrUThreadCreate, uintptr(as), uintptr(rip), uintptr(rsp), uintptr(fs))
	return uint64(r), err
}

func (Nucleus) Kill(tid uint64) error { _, err := blocking(nrUThreadKill, uintptr(tid)); return err }

func (Nucleus) SetFS(tid, fs uint64) error {
	_, err := raw(nrUThreadSetFS, uintptr(tid), uintptr(fs))
	return err
}

func (Nucleus) Reply(tid uint64, result int64) error {
	_, err := raw(nrSyscallReply, uintptr(tid), uintptr(result))
	return err
}

// emptyYield is the cycles (some 2 us) within which a yield returns when no
// other goroutine is ready; one that takes longer ran somebody.
const emptyYield = 6000

// crowded: other goroutines had work when the dispatcher last yielded.
var crowded atomic.Bool

// waitForRequests is the dispatcher's wait (BUG-0340). It lets whoever is
// ready run first (BUG-0014). If nobody was, the P stays with this thread:
// giving it away means waking another thread, some 3 us more on a system
// call that takes 12 us with one CPU. If somebody was, there may be more
// behind them, and the P goes to them.
//
//go:uintptrescapes
func waitForRequests(nr uintptr, a ...uintptr) (uintptr, error) {
	start := rdtsc()
	runtime.Gosched()
	busy := rdtsc()-start > emptyYield
	crowded.Store(busy)
	if busy {
		return blocking(nr, a...)
	}
	var args [6]uintptr
	copy(args[:], a)
	if !onlyP {
		r, _, errno := syscall.Syscall6(nr, args[0], args[1], args[2], args[3], args[4], args[5])
		if errno != 0 {
			return 0, errno
		}
		return r, nil
	}
	r, errno := handoff.Keep(nr, args[0], args[1], args[2], args[3], args[4], args[5])
	switch {
	case errno != 0:
		return 0, errno
	case r == 0: // BUG-0347: somebody needs the P
		return blocking(nrSyscallWait, a[len(a)-2:]...)
	}
	return r, nil
}

// onlyP: whoever keeps a P in the nucleus keeps it from everyone.
var onlyP = runtime.GOMAXPROCS(0) == 1

func init() { handoff.Kick[0] = nrSyscallKick }

// Wait copies requests straight into reqs (proc.Request is the nucleus's
// 64-byte layout: tid, nr, args[6]).
func (Nucleus) Wait(reqs []proc.Request) (int, error) {
	r, err := waitForRequests(nrSyscallWait, uintptr(unsafe.Pointer(&reqs[0])), uintptr(len(reqs)))
	return int(r), err
}

// ReplyWait answers tid, then waits as Wait does (nu_syscall_reply_wait, W25-S03).
func (n Nucleus) ReplyWait(tid uint64, result int64, reqs []proc.Request) (int, error) {
	if crowded.Load() { // the answer first: whoever else is ready may take long
		if err := n.Reply(tid, result); err != nil {
			return 0, err
		}
		return n.Wait(reqs)
	}
	r, err := waitForRequests(nrSyscallReplyWait, uintptr(tid), uintptr(result), uintptr(unsafe.Pointer(&reqs[0])), uintptr(len(reqs)))
	return int(r), err
}

func (Nucleus) Regs(tid uint64, r *proc.Regs, write bool) error {
	w := uintptr(0)
	if write {
		w = 1
	}
	_, err := raw(nrUThreadRegs, uintptr(tid), uintptr(unsafe.Pointer(r)), w)
	return err
}

func (Nucleus) StartThreadFrom(as uint64, r *proc.Regs) (uint64, error) {
	t, err := raw(nrUThreadFrom, uintptr(as), uintptr(unsafe.Pointer(r)))
	return uint64(t), err
}

func (Nucleus) SetSpace(tid, as uint64) error {
	_, err := raw(nrUThreadSpace, uintptr(tid), uintptr(as))
	return err
}

func (Nucleus) Interrupt(tid uint64) error { _, err := raw(nrUThreadIntr, uintptr(tid)); return err }

// nrUThreadDebugRegs is nu_uthread_debugregs (W35-S06).
const nrUThreadDebugRegs = 0x1032

var _ proc.DebugRegser = Nucleus{}

// DebugRegs reads or writes a held thread's DR0-DR3 and DR7.
func (Nucleus) DebugRegs(tid uint64, b *[proc.DebugRegCount]uint64, write bool) error {
	w := uintptr(0)
	if write {
		w = 1
	}
	_, err := raw(nrUThreadDebugRegs, uintptr(tid), uintptr(unsafe.Pointer(&b[0])), w)
	return err
}

// nrUThreadXState is nu_uthread_xstate (W35-S02).
const nrUThreadXState = 0x1031

var _ proc.XStater = Nucleus{}

// XState reads or writes a held thread's XSAVE header and AVX part
// (proc.XStateBytes) for ptrace's NT_X86_XSTATE; mask is XCR0.
func (Nucleus) XState(tid uint64, b *[proc.XStateBytes]byte, write bool) (uint64, error) {
	w := uintptr(0)
	if write {
		w = 1
	}
	m, err := raw(nrUThreadXState, uintptr(tid), uintptr(unsafe.Pointer(&b[0])), w)
	return uint64(m), err
}
