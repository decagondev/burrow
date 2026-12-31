// Package handoff makes a system call that waits and gives this thread's P
// away first (BUG-0340). syscall.Syscall keeps the P, for sysmon to take
// back when it notices, and sysmon looks as seldom as every 10 ms and takes
// it only when it sees the same call twice: with one P (one CPU) every
// other goroutine that could run waits for that. entersyscallblock is what
// the runtime itself uses before it sleeps on a futex: the P goes to
// another thread at once if there is work, else it is free for whoever
// comes back first.
//
// Never use it for a call that returns at once: it costs a lock and
// sometimes waking a thread. Never allocate or grow the stack between the
// two runtime calls (nosplit). Docs: BUGS_AND_MITIGATIONS.md BUG-0340,
// BUG-0014; ADR-0005.
package handoff

import (
	"syscall"
	_ "unsafe" // go:linkname
)

//go:linkname entersyscallblock runtime.entersyscallblock
func entersyscallblock()

//go:linkname exitsyscall runtime.exitsyscall
func exitsyscall()

// Syscall6 is syscall.Syscall6 for a call that waits. The caller keeps the
// memory behind any pointer among a alive and off the stack.
//
//go:nosplit
func Syscall6(nr, a1, a2, a3, a4, a5, a6 uintptr) (uintptr, syscall.Errno) {
	entersyscallblock()
	r, _, errno := syscall.RawSyscall6(nr, a1, a2, a3, a4, a5, a6)
	exitsyscall()
	return r, errno
}
