# ADR-0020: The nucleus answers what Go has already decided

- **Status:** Accepted
- **Date:** 2026-12-23
- **Wave:** W55 (S01 the measurement, S02 first touches, S03 futexes)

## Context
Every page fault and system call of a program is a request to the Go kernel
(ADR-0003): the thread blocks, the dispatcher wakes, often on another CPU,
answers, and the thread wakes again. ADR-0012 and W36 made the answers
cheap, and BUG-0276 found that the hand-over is what is left. Building
ripgrep makes 25 million requests; 8.3 million are first touches of
anonymous memory, 4.6 million are futex calls, and of those only 92,000
wait. In all these cases Go's answer follows from what it said before: the
memory was mapped, the area allows the access, nobody waits on the futex.

ADR-0012 turned down moving calls into the nucleus, because it splits a
policy over two languages and two locks. That still holds. What changed is
the measure: 21% of ripgrep's build on four CPUs, 14% of the Go kernel's.

## Options
1. **Move anonymous memory into the nucleus** (areas, limits, copy-on-write).
   Fastest, and a second memory manager in C; `mincore`, cgroups, core
   dumps and `/proc` would ask it.
2. **Map a new area's pages at once**, with no fault to answer. W54 tried it
   on small areas: 11%, but `mincore` and the resident size then name pages
   the program never touched.
3. **A pool of zeroed frames that Go fills**, as the wave was planned. It
   needs a second list and a refill in time; the nucleus owns the frame
   allocator anyway.
4. **Go shares its decisions**: which ranges it would fill with zeros, and
   the nucleus logs what it filled.

For the lock between the two sides: a nucleus lock taken by calls from Go
costs a call each time Go looks at a process's memory; a lock word in
shared memory costs an atomic instruction.

## Decision
Option 4, with a lock word.

- Two frames per address space are shared (`nu_as_quickfill`;
  NUCLEUS_ABI.md has the layout): ranges Go allows, an owner word, and a
  log of the pages filled.
- **Go holds the owner word exactly while it holds the process's memory
  lock**, and reads the log as it takes it (`kernel/proc/quickshare.go`).
  Go's list of pages is therefore complete whenever Go looks, and no other
  code knows the log exists.
- **The nucleus never waits for Go.** If it is Go's turn, the fault is a
  request as before. Go may wait for the nucleus: one window of pages, with
  interrupts off.
- **The nucleus never refuses anything.** It fills a page or it asks.
- **Where Go must be asked, it shares nothing**: a memory cgroup with
  `memory.max` or `memory.high` on it or above it, a process whose core is
  being written. Frames filled for a group without a limit are charged when
  the log is read, which reading `memory.current` does first.
- For futexes (S03) the same page counts the waiters; the nucleus answers
  only the calls that would return at once. Every queue stays Go's.
  A waiter is counted before its word is read, so a waker that changed the
  word sees the count or the waiter sees the new word.
- Where a futex call may be looked at (a tracer, a seccomp filter or pledge
  that does not plainly allow it, an audit rule, a second process in the
  same memory), Go switches those answers off.

## Consequences
- A first touch costs a fault and a zeroed frame, with no other thread
  involved, whenever the ranges cover it.
- Every change to a process's areas must go through `areaedit.go`, which
  cuts the ranges first. A second place that changed areas would let the
  nucleus fill memory that is gone. The ktest `quickfill_beside_unmap`, the
  Go tests in `quickshare_test.go` and `touchtest` (run on Linux too) look
  for that.
- A group's charge may be late by at most 256 pages a process until someone
  reads it. A limit set on a running group takes effect at once.
- A program in a group with a memory limit gains nothing.
- The window rule (W36-S02) is written twice, in `anonaround.go` and in
  `quickfill.c`. Whoever changes one changes both.
- A bug here can give one frame to two owners. Go panics if the log names a
  page it already has.
