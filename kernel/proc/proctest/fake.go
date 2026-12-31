// Package proctest is a fake nucleus for host tests of package proc: frames
// live in Go memory, address spaces are maps, and a test plays the user
// thread by injecting requests and reading the replies.
package proctest

import (
	"fmt"
	"sync"
	"syscall"
	"time"

	"burrow/kernel/proc"
)

// Fake implements proc.Nucleus.
type Fake struct {
	mu         sync.Mutex
	frames     map[uint64][]byte
	nextPA     uint64
	limit      int                           // frames PageAlloc may hand out at once; 0 = no limit
	spaces     map[uint64]map[uint64]mapping // as -> va -> mapping
	nextAS     uint64
	threads    map[uint64]*Thread
	nextTID    uint64
	reqs       chan proc.Request
	batchCalls int                         // Protect and MapBatch calls (W18-S06)
	unmapCalls int                         // Unmap calls (BUG-0275)
	killCalls  map[uint64]int              // Kill calls per thread, ESRCH ones too (BUG-0023)
	holdKill   func(tid uint64)            // HoldKill's hook (BUG-0282)
	holdRegs   func(tid uint64)            // HoldRegs's hook (BUG-0343)
	times      map[uint64][2]time.Duration // SetTimes: user and system per thread (W23-S02)
	barriers   []uint64                    // Barrier calls' spaces (W44-S03, barrier.go)
	cpu        int                         // what CPUOf answers (W44-S04, barrier.go)
}

type mapping struct {
	pa   uint64
	prot proc.Prot
}

// Thread is what a started user thread looks like to the test.
type Thread struct {
	AS, RIP, RSP, FS uint64
	Killed           bool
	Replies          chan int64                 // one value per nu_syscall_reply
	Regs             proc.Regs                  // what nu_uthread_regs reads and writes
	Interrupts       int                        // nu_uthread_interrupt calls
	busy             bool                       // a request is outstanding (Inject .. Reply)
	stopAfter        bool                       // interrupted while busy: stop after the reply
	stopping         bool                       // in an interrupt stop that has no answer yet
	lastNr           uint64                     // the outstanding request's number
	XState           [proc.XStateBytes]byte     // what nu_uthread_xstate reads and writes (W35-S02)
	DebugRegs        [proc.DebugRegCount]uint64 // what nu_uthread_debugregs keeps (W35-S06)
}

// Busy: tid has a request Go has not answered (W35-S03: an interrupt
// stop's answer sends no reply a test could wait for).
func (f *Fake) Busy(tid uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.threads[tid]
	return t != nil && t.busy
}

// Snapshot is a copy of a thread's state, safe to read while the
// dispatcher works (the Replies channel is shared, not copied).
func (f *Fake) Snapshot(tid uint64) Thread {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.threads[tid]
	if t == nil {
		return Thread{}
	}
	return Thread{AS: t.AS, RIP: t.RIP, RSP: t.RSP, FS: t.FS, Killed: t.Killed,
		Replies: t.Replies, Regs: t.Regs, Interrupts: t.Interrupts}
}

func New() *Fake {
	return &Fake{
		frames: map[uint64][]byte{}, nextPA: 0x100000, spaces: map[uint64]map[uint64]mapping{},
		threads: map[uint64]*Thread{}, nextTID: 100, reqs: make(chan proc.Request, 64),
		killCalls: map[uint64]int{},
	}
}

func (f *Fake) NewSpace() (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextAS++
	f.spaces[f.nextAS] = map[uint64]mapping{}
	return f.nextAS, nil
}

func (f *Fake) DestroySpace(as uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.threads {
		if t.AS == as && !t.Killed {
			return syscall.EBUSY
		}
	}
	if _, ok := f.spaces[as]; !ok {
		return syscall.EBADF
	}
	delete(f.spaces, as)
	return nil
}

func (f *Fake) Map(as, va, pa, n uint64, prot proc.Prot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.spaces[as]
	if !ok {
		return syscall.EBADF
	}
	if va%proc.PageSize != 0 || n%proc.PageSize != 0 || va+n > proc.UserTop {
		return syscall.EINVAL
	}
	for off := uint64(0); off < n; off += proc.PageSize {
		if _, dup := s[va+off]; dup {
			return syscall.EEXIST
		}
		s[va+off] = mapping{pa + off, prot}
	}
	return nil
}

// Protect implements proc.BatchMapper: mapped pages of the range get prot.
func (f *Fake) Protect(as, va, n uint64, prot proc.Prot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batchCalls++
	s, ok := f.spaces[as]
	if !ok {
		return syscall.EBADF
	}
	for off := uint64(0); off < n; off += proc.PageSize {
		if m, mapped := s[va+off]; mapped {
			m.prot = prot
			s[va+off] = m
		}
	}
	return nil
}

// MapBatch implements proc.BatchMapper: Map for each entry.
func (f *Fake) MapBatch(as uint64, e []proc.MapEntry) error {
	f.mu.Lock()
	f.batchCalls++
	f.mu.Unlock()
	if len(e) > proc.MapBatchMax {
		return syscall.EINVAL
	}
	for _, x := range e {
		if err := f.Map(as, x.VA, x.PA, proc.PageSize, proc.Prot(x.Prot)); err != nil {
			return err
		}
	}
	return nil
}

// BatchCalls is how many Protect and MapBatch calls were made (tests).
func (f *Fake) BatchCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.batchCalls
}

// UnmapCalls is how many Unmap calls were made (tests).
func (f *Fake) UnmapCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unmapCalls
}

func (f *Fake) Unmap(as, va, n uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unmapCalls++
	s := f.spaces[as]
	for off := uint64(0); off < n; off += proc.PageSize {
		if _, ok := s[va+off]; !ok {
			return syscall.EFAULT
		}
		delete(s, va+off)
	}
	return nil
}

// LimitFrames makes PageAlloc fail with ENOMEM once n frames are in use
// (0 removes the limit), as nu_page_alloc does at the kernel's reserve.
func (f *Fake) LimitFrames(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limit = n
}

func (f *Fake) PageAlloc() (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.limit > 0 && len(f.frames) >= f.limit {
		return 0, syscall.ENOMEM
	}
	pa := f.nextPA
	f.nextPA += proc.PageSize
	f.frames[pa] = make([]byte, proc.PageSize)
	return pa, nil
}

func (f *Fake) PageFree(pa uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.frames[pa]; !ok {
		panic(fmt.Sprintf("proctest: double free of frame %#x", pa))
	}
	delete(f.frames, pa)
}

// MemInfo: 1 GiB of RAM (or the LimitFrames limit), less the frames in use.
func (f *Fake) MemInfo() (totalBytes, freeBytes uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := uint64(1 << 30)
	if f.limit > 0 {
		total = uint64(f.limit) * proc.PageSize
	}
	return total, total - uint64(len(f.frames))*proc.PageSize
}

func (f *Fake) Frame(pa uint64) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frames[pa]
}

// FramesInUse counts allocated frames (0 after every process is gone).
func (f *Fake) FramesInUse() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.frames)
}

// PA is the physical address va maps to in as (ok false if it is not mapped).
func (f *Fake) PA(as, va uint64) (uint64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.spaces[as][va&^(proc.PageSize-1)]
	return m.pa, ok
}

// Prot is how va is mapped in as (ok false if it is not).
func (f *Fake) Prot(as, va uint64) (proc.Prot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.spaces[as][va&^(proc.PageSize-1)]
	return m.prot, ok
}

func (f *Fake) StartThread(as, rip, rsp, fs uint64) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextTID++
	t := &Thread{AS: as, RIP: rip, RSP: rsp, FS: fs, Replies: make(chan int64, 16), Regs: proc.FreshRegs(rip, rsp)}
	t.Regs.FSBase = fs
	f.threads[f.nextTID] = t
	return f.nextTID, nil
}

func (f *Fake) StartThreadFrom(as uint64, r *proc.Regs) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.spaces[as]; !ok {
		return 0, syscall.EBADF
	}
	f.nextTID++
	tid := f.nextTID
	t := &Thread{AS: as, RIP: r.RIP, RSP: r.RSP, FS: r.FSBase, Replies: make(chan int64, 16), Regs: *r}
	t.Regs.Flags = 0
	f.threads[tid] = t
	if r.Flags&proc.RegsStartHeld != 0 { // as the nucleus: it asks first (W35-S03)
		go f.Inject(proc.Request{TID: tid, Nr: proc.InterruptNr, Args: [6]uint64{r.RIP}})
	}
	return tid, nil
}

// HoldRegs has every Regs call fn last, which may block: a clone or a fork
// that has read its caller's registers and gets no further.
func (f *Fake) HoldRegs(fn func(tid uint64)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdRegs = fn
}

func (f *Fake) Regs(tid uint64, r *proc.Regs, write bool) error {
	f.mu.Lock()
	hold := f.holdRegs
	f.mu.Unlock()
	if hold != nil {
		defer hold(tid)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.threads[tid]
	if !ok || t.Killed {
		return syscall.EBUSY
	}
	if write {
		if r.RIP >= proc.UserTop || r.RSP >= proc.UserTop {
			return syscall.EINVAL
		}
		t.Regs, t.RIP, t.RSP, t.FS = *r, r.RIP, r.RSP, r.FSBase
	} else {
		*r = t.Regs
	}
	return nil
}

func (f *Fake) SetSpace(tid, as uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.threads[tid]
	if !ok {
		return syscall.EBUSY
	}
	if _, ok := f.spaces[as]; !ok {
		return syscall.EBADF
	}
	t.AS = as
	return nil
}

// SetTimes is what ThreadTimes answers for tid from now on (W23-S02).
func (f *Fake) SetTimes(tid uint64, user, sys time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.times == nil {
		f.times = map[uint64][2]time.Duration{}
	}
	f.times[tid] = [2]time.Duration{user, sys}
}

// ThreadTimes: what SetTimes said (zero by default); ESRCH once killed.
func (f *Fake) ThreadTimes(tid uint64) (user, sys time.Duration, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.threads[tid]; !ok || t.Killed {
		return 0, 0, syscall.ESRCH
	}
	v := f.times[tid]
	return v[0], v[1], nil
}

// CPUTimes: one CPU, a second of each.
func (f *Fake) CPUTimes() []proc.CPUTime {
	return []proc.CPUTime{{User: time.Second, Sys: time.Second, Idle: time.Second, Switches: 10}}
}

// VdsoFrames is what Vdso reports (W25-S02); the zero value is no vDSO,
// so programs get none unless a test sets it.
var VdsoFrames proc.Vdso

func (f *Fake) Vdso() (proc.Vdso, error) { return VdsoFrames, nil }

// Interrupt behaves like the nucleus: a thread computing in ring 3 stops at
// once and posts an interrupt request; a thread waiting for an answer
// stops right after that answer.
func (f *Fake) Interrupt(tid uint64) error {
	t := f.Thread(tid)
	if t == nil {
		return syscall.ESRCH
	}
	f.mu.Lock()
	t.Interrupts++
	if t.busy {
		t.stopAfter = true
		f.mu.Unlock()
		return nil
	}
	rip := t.Regs.RIP
	f.mu.Unlock()
	f.Inject(proc.Request{TID: tid, Nr: proc.InterruptNr, Args: [6]uint64{rip}})
	return nil
}

// SetRegs is the test playing the CPU: the thread's registers as they are
// when it next enters the kernel.
func (f *Fake) SetRegs(tid uint64, r proc.Regs) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.threads[tid]
	t.Regs, t.RIP, t.RSP = r, r.RIP, r.RSP
}

// Thread returns a started thread (nil if none).
func (f *Fake) Thread(tid uint64) *Thread {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.threads[tid]
}

func (f *Fake) Kill(tid uint64) error {
	f.mu.Lock()
	hold := f.holdKill
	f.mu.Unlock()
	if hold != nil {
		hold(tid)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.killCalls[tid]++
	t, ok := f.threads[tid]
	if !ok || t.Killed {
		return syscall.ESRCH
	}
	t.Killed = true
	return nil
}

// HoldKill has every Kill call fn first, which may block as the nucleus
// does until the thread is gone.
func (f *Fake) HoldKill(fn func(tid uint64)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdKill = fn
}

// KillCalls is how many times Kill was asked for tid (BUG-0023: once).
func (f *Fake) KillCalls(tid uint64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.killCalls[tid]
}

// Live counts threads that are not killed.
func (f *Fake) Live() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, t := range f.threads {
		if !t.Killed {
			n++
		}
	}
	return n
}

func (f *Fake) SetFS(tid, fs uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.threads[tid]
	if !ok {
		return syscall.ESRCH
	}
	t.FS = fs
	return nil
}

func (f *Fake) Reply(tid uint64, result int64) error {
	t := f.Thread(tid)
	if t == nil {
		return syscall.ESRCH
	}
	f.mu.Lock()
	t.busy = false
	if t.Regs.RAX != uint64(result) {
		t.Regs.RAX = uint64(result) // the answer is RAX (for syscalls)
	}
	stop := t.stopAfter
	t.stopAfter = false
	t.stopping = stop // before the test hears the answer
	rip := t.Regs.RIP
	wasStop := t.lastNr == proc.InterruptNr
	f.mu.Unlock()
	if !wasStop { // the answer to an interrupt stop is no reply a test waits for
		t.Replies <- result
	}
	if stop {
		f.Inject(proc.Request{TID: tid, Nr: proc.InterruptNr, Args: [6]uint64{rip}})
	}
	return nil
}

// Inject is a user thread making a system call (or taking a fault).
func (f *Fake) Inject(r proc.Request) {
	if t := f.Thread(r.TID); t != nil {
		f.settle(t, r.Nr)
		f.mu.Lock()
		t.busy, t.lastNr, t.stopping = true, r.Nr, r.Nr == proc.InterruptNr
		f.mu.Unlock()
	}
	f.reqs <- r
}

// settle waits until the stop t is in has its answer: on the nucleus a
// thread makes no call before that, and here the stop's answer would pass
// for the call's. A thread that stays stopped is let through after a while.
func (f *Fake) settle(t *Thread, nr uint64) {
	for i := 0; i < 100 && nr != proc.InterruptNr; i++ {
		f.mu.Lock()
		stopping := t.stopping
		f.mu.Unlock()
		if !stopping {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// ReplyWait is Reply then Wait, as the nucleus does it in one call.
func (f *Fake) ReplyWait(tid uint64, result int64, reqs []proc.Request) (int, error) {
	f.Reply(tid, result)
	return f.Wait(reqs)
}

func (f *Fake) Wait(reqs []proc.Request) (int, error) {
	reqs[0] = <-f.reqs
	n := 1
	for n < len(reqs) {
		select {
		case r := <-f.reqs:
			reqs[n] = r
			n++
		default:
			return n, nil
		}
	}
	return n, nil
}

// XState keeps each thread's XSAVE header and AVX part in Go memory, as a
// CPU with AVX would (W35-S02); mask is x87, SSE and AVX.
// DebugRegs keeps a thread's DR0-DR3 and DR7 as the nucleus would (W35-S06),
// refusing a kernel address and an enabled I/O breakpoint; nothing traps.
func (f *Fake) DebugRegs(tid uint64, b *[proc.DebugRegCount]uint64, write bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.threads[tid]
	if !ok || t.Killed {
		return syscall.EBUSY
	}
	if !write {
		*b = t.DebugRegs
		return nil
	}
	for i := 0; i < 4; i++ {
		if b[i] >= 1<<47 || b[4]>>(2*i)&3 != 0 && b[4]>>(16+4*i)&3 == 2 {
			return syscall.EINVAL
		}
	}
	t.DebugRegs = *b
	return nil
}

func (f *Fake) XState(tid uint64, b *[proc.XStateBytes]byte, write bool) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.threads[tid]
	if !ok || t.Killed {
		return 0, syscall.EBUSY
	}
	if write {
		t.XState = *b
	} else {
		*b = t.XState
	}
	return 7, nil
}
