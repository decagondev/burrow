package proc

// restart.go - restart_syscall(2) (W34-S01: git's census showed it). Linux
// asks a program to call it when a call interrupted by a signal that ran no
// handler is to resume (ERESTART_RESTARTBLOCK: poll, nanosleep). Burrow
// resumes or fails such a call in kernel/proc itself (signal.go's
// neverRestarted) and never asks for this, so the restart block is always
// empty, and Linux's answer for an empty one is EINTR. It must never
// re-run a call. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import "syscall"

const sysRestartSyscall = 219

// restart_syscall(): no restart is pending.
func sysRestartSyscallFn(*Process, [6]uint64) (int64, bool) { return ok(-int64(syscall.EINTR)) }

func init() { table[sysRestartSyscall] = sysRestartSyscallFn }
