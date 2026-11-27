package proc

// restart.go - restart_syscall(2) (W34-S01: git's census showed it). Linux
// asks a program to call it when a call interrupted by a signal that ran no
// handler is to resume (ERESTART_RESTARTBLOCK: poll, nanosleep). Burrow
// resumes or fails such a call in kernel/proc itself (signal.go's
// neverRestarted) and never asks for this, so the restart block is always
// empty, and Linux's answer for an empty one is EINTR. It must never
// re-run a call. Since W35-S02 it also holds the restart rules a call that
// a signal interrupted follows (interrupted, restartFor), traced or not.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import "syscall"

const sysRestartSyscall = 219

// restart_syscall(): no restart is pending.
func sysRestartSyscallFn(*Process, [6]uint64) (int64, bool) { return ok(-int64(syscall.EINTR)) }

func init() { table[sysRestartSyscall] = sysRestartSyscallFn }

// interrupted marks r, the registers after call nr ended with res, as
// Linux shows a call a signal interrupted: RAX -ERESTARTSYS, or
// -ERESTARTNOHAND for the calls never restarted after a handler.
func interrupted(r *Regs, res int64, nr uint64) {
	switch {
	case res != -int64(syscall.EINTR) || nr == sysRtSigreturn:
	case neverRestarted[nr]:
		r.RAX = negErrno(errRestartNoHand)
	default:
		r.RAX = negErrno(errRestartSys)
	}
}

// restartFor applies Linux's restart rules to r, the registers of call nr
// (-1: none) that interrupted marked, now that sig (0: none) is delivered
// with act: the call runs again (RIP back on the SYSCALL, RAX its number)
// unless a handler runs that does not restart it, which sees -EINTR.
func restartFor(r *Regs, nr int64, sig int, act sigaction) {
	if nr < 0 {
		return
	}
	handler := sig != 0 && act.handler != sigDFL && act.handler != sigIGN
	again := false
	switch int64(r.RAX) {
	case -errRestartSys:
		again = !handler || act.flags&saRestart != 0
	case -errRestartNoHand:
		again = !handler
	default:
		return
	}
	if again {
		r.RIP -= 2
		r.RAX = uint64(nr)
	} else {
		r.RAX = negErrno(int64(syscall.EINTR))
	}
}

// negErrno is -e as a register holds it.
func negErrno(e int64) uint64 { return uint64(-e) }
