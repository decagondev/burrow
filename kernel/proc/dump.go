package proc

// dump.go - what every process and thread is doing (W20-S01), for a hang:
// the console prints it when SysRq is pressed, and the smoke tests press it
// before they give up on a boot. Per process: pid, parent, group, state,
// path; per thread: the system call it is in and for how long, its mask
// and pending signals, how many calls it has made and the last one's
// result (W29-S03); then the stacks of the Go kernel's goroutines in
// this package (the handlers, the waits). Reads what it can without the
// locks a stuck thread may hold: try-locks, and atomics for the syscall in
// flight. Never changes anything. Docs: docs/04-plan/waves/WAVE-20-smp.md.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
	"sort"
	"time"
)

// enter and leave record the system call a thread is in.
func (t *Thread) enter(nr uint64) {
	t.inSince.Store(time.Now().UnixNano())
	t.inNr.Store(int64(nr))
	t.calls.Add(1)
}

func (t *Thread) leave(res int64) {
	nr := t.inNr.Load()
	t.recent[t.recentN.Add(1)%recentCalls].Store(nr<<48 | res&(1<<48-1))
	t.lastNr.Store(nr)
	t.lastRes.Store(res)
	t.inNr.Store(-1)
}

// Dump writes the state of every process to w.
func (s *System) Dump(w io.Writer) {
	locked := s.mu.TryLock()
	procs := make([]*Process, 0, len(s.byPID))
	for _, p := range s.byPID {
		procs = append(procs, p)
	}
	if locked {
		s.mu.Unlock()
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].PID < procs[j].PID })
	fmt.Fprintf(w, "[dump] %d processes (system lock %s)\n", len(procs), held(!locked))
	for _, p := range procs {
		p.dump(w)
	}
	s.locks.dump(w)
	fmt.Fprintf(w, "[dump] goroutines in kernel/proc:\n")
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	for _, g := range bytes.Split(buf, []byte("\n\n")) {
		if bytes.Contains(g, []byte("burrow/kernel/proc.")) {
			for _, line := range bytes.Split(g, []byte("\n")) {
				fmt.Fprintf(w, "[dump]   %s\n", line)
			}
		}
	}
	fmt.Fprintf(w, "[dump] end\n")
}

func held(b bool) string {
	if b {
		return "held"
	}
	return "free"
}

func (p *Process) dump(w io.Writer) {
	locked := p.mu.TryLock()
	threads := make([]*Thread, 0, len(p.threads))
	for _, t := range p.threads {
		threads = append(threads, t)
	}
	state := "live"
	switch {
	case p.zombie:
		state = "zombie"
	case p.exited:
		state = "exiting"
	}
	pending := p.pending
	if locked {
		p.mu.Unlock()
	}
	fmt.Fprintf(w, "[dump] pid %d ppid %d pgid %d %s %s: %d threads, pending %#x, lock %s, fds of %d shared by %d more\n",
		p.PID, p.PPID, p.PGID, state, p.Path, len(threads), pending, held(!locked), p.fds.owner, p.fds.sharers.Load())
	sort.Slice(threads, func(i, j int) bool { return threads[i].TID < threads[j].TID })
	for _, t := range threads {
		if nr := t.inNr.Load(); nr >= 0 {
			since := time.Duration(time.Now().UnixNano() - t.inSince.Load())
			fmt.Fprintf(w, "[dump]   tid %d in syscall %d for %v; mask %#x pending %#x; %s\n",
				t.TID, nr, since.Round(time.Millisecond), t.sigMask, t.pending, t.lastCall())
			if va := t.futexAt.Load(); nr == 202 && va != 0 {
				fmt.Fprintf(w, "[dump]     futex at %#x: %s\n", va, p.futexState(va, t.futexIs.Load()))
			}
		} else {
			fmt.Fprintf(w, "[dump]   tid %d in user space (or between requests); mask %#x pending %#x; %s\n",
				t.TID, t.sigMask, t.pending, t.lastCall())
		}
	}
}

// lastCall says how many calls t has made and what the last one answered
// (W29-S03: a thread that spins on one call shows a growing count).
func (t *Thread) lastCall() string {
	return fmt.Sprintf("%d calls, last %d = %d; before:%s", t.calls.Load(), t.lastNr.Load(), t.lastRes.Load(), t.recentCallsText())
}

// recentCalls is how many answered calls a thread remembers for the dump.
const recentCalls = 16

// recentCallsText lists them oldest first as nr=result (W29-S03: what a
// spinning thread loops on). A thread still calling may overwrite one as
// it is read: a dump is a glimpse, never exact.
func (t *Thread) recentCallsText() string {
	var b bytes.Buffer
	n := t.recentN.Load()
	for i := uint64(1); i <= recentCalls; i++ {
		if n+i <= recentCalls {
			continue // not made yet
		}
		v := t.recent[(n+i)%recentCalls].Load()
		fmt.Fprintf(&b, " %d=%d", v>>48, v<<16>>16)
	}
	return b.String()
}

// dump lists the record locks held (W52-S06): a lock that outlives its
// owner keeps every other process out of the file.
func (lt *lockTable) dump(w io.Writer) {
	locked := lt.mu.TryLock()
	for k, ls := range lt.byFile {
		for _, l := range ls {
			fmt.Fprintf(w, "[dump] record lock %x:%d %v owner %v pid %d [%d, %d) write %v\n", k.dev, k.ino, k.obj, l.owner, l.pid, l.start, l.end, l.write)
		}
	}
	if locked {
		lt.mu.Unlock()
	}
}

// futexState says what a FUTEX_WAIT sleeper's word holds now against the
// value it slept on, and how many sleep on it: a word that has changed
// under a sleeper still queued is a wake-up that was lost.
func (p *Process) futexState(va uint64, slept uint32) string {
	var b [4]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return "unreadable"
	}
	now := binary.LittleEndian.Uint32(b[:])
	s := p.sys
	queued := "?"
	private, shared := keyOf(p.mem, va, true), keyOf(p.mem, va, false)
	if s.futexMu.TryLock() {
		n := len(s.futexes[private])
		if shared != private {
			n += len(s.futexes[shared])
		}
		s.futexMu.Unlock()
		queued = fmt.Sprint(n)
	}
	return fmt.Sprintf("slept on %#x, holds %#x, %s queued there", slept, now, queued)
}
