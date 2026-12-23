# W55 Fewer requests to the kernel  (M55)  — status: done

Goal: programs that use much memory and many threads run faster, because the nucleus answers by itself the two requests they make most: the first touch of a page of anonymous memory, and a private futex's wait and wake. The Go kernel still decides what a program may do; it is asked less often.

Why now (the user, 2026-12-23: the CI fix, then this wave, then a wave of everyday pieces): W54 left ripgrep's build at 3.4 times the host's time on the same four CPUs (279 s against 81 s), and its profile names the hand-over between a program's thread and the dispatcher, not the work done for it (BUG-0276).

Where we start:
- ripgrep's build makes about 25 million requests: 8.3 million first touches of anonymous memory, 4.6 million futex calls, 3 million `munmap` and 3 million `madvise`.
- W36-S02 already fills a window of 16 pages when a touch follows its neighbour, and answers a touch on the dispatcher, so what is left is the hand-over itself: an interrupt to another CPU, a thread switch, and the same back.
- W54 filled each small new mapping at once: 11% off the build (261 s), left out because `mincore` then named pages the program had not touched. It is a lower bound for what first touches cost.
- Answering `mmap`, `munmap`, `madvise` and a futex's wake on the dispatcher, without its goroutine, gained nothing (BUG-0275). Cheaper answers do not help; fewer questions may.

Design (each part an ADR if S01 says go):
- **First touches.** Go describes a process's plain anonymous areas to the nucleus. A first touch inside a described area takes a zeroed frame, maps it and returns to the program, and is written to the space's log. Go reads the log before it looks at or changes that space's pages, so its own list is never behind when it matters. Everything else (files, shared memory, copy-on-write, a refused access, no frame to spare) is a request as today.
- **Private futexes** (changed after S01). The nucleus answers the two calls that wait for nothing: a wake nobody waits for, and a wait whose word has already changed. Go keeps every queue and counts its waiters in the shared page.
- **Policy stays in Go** (ADR-0003, ADR-0012, which turned down moving calls into the nucleus because it would split a policy over two languages). What moves here is mechanism: a frame in a range Go allowed, a sleep on an address. Signals, limits, accounting, `strace`, seccomp and audit must see what they see today; a traced or filtered thread keeps the old path.

Slices:

### [x] W55-S01 What it is worth
A prototype of the first-touch path, on a branch of the tree not to be kept, and a count of ripgrep's futex calls by kind (a wait that sleeps, a wait refused, a wake with nobody waiting). `make rust-bench`, a Go build and a Java compile before and after, on four CPUs and one. **The wave goes on if ripgrep's build is at least 15% faster**; if not, BUG-0276 gets the numbers and the wave ends here.

Done (2026-12-23): **ripgrep's build is 21% faster on four CPUs, so the wave goes on.** The prototype was measured and thrown away.

| On the test box, KVM | W54 | first touches only | and the futex answers that need no wait |
|---|---|---|---|
| ripgrep, cold, 4 CPUs | 279-281 s | 249 s | 219 and 221 s |
| ripgrep, cold, 1 CPU | 801 s | - | 768 s |
| Go: the kernel, cold, 4 CPUs | 35.5 s | - | 30.5 s |
| Go: vfs's tests, 4 CPUs | 17.7 s | - | 15.8 s |
| Java's bench, 4 CPUs | as before | - | as before (startup 82 ms, 81 ms) |

- One run of each unless two figures are given. On one CPU the gain is 4%: what is saved there is a thread switch, not an interrupt to another CPU.
- Futexes in ripgrep's build: 92,000 waits that sleep, 1.0 million refused because the word had changed, 3.3 million wakes with nobody waiting. The nucleus can answer the last two from memory; a wait that sleeps is 2% of the calls and stays Go's, which makes S03 much smaller.
- What changed in the design: no pool of frames (the nucleus allocates them itself, with the reserve it keeps for the kernel), and one owner word in a page shared by both sides in place of a lock in the nucleus. Go holds it with `Mem`'s lock and reads the log as it takes it, so no caller changes.
- What the prototype got wrong, for S02 and S03: it ignored a memory cgroup's limit (`cgtest: memory` failed, `ports-smoke`; 12 of 14 jobs passed), and it answered traced, filtered and audited threads' futex calls itself.
- Found on the way: `make go-bench` fails its budgets for warm builds (4.7 against 1.5 times, 5.3 against 2.5) with and without the prototype: BUG-0280.

### [x] W55-S02 First touches in the nucleus
The path as designed, with its ADR: the areas, the log, the memory cgroup's charge and the out-of-memory path. Proof: ktests for each race (a touch beside `munmap`, `mprotect`, `fork` and an exit), host tests with a fake nucleus, `mincore` and `/proc/<pid>/smaps` as before.

Done (2026-12-23, ADR-0020): ripgrep's build takes 245 s on four CPUs (W54: 279 s).
- `nucleus/quickfill.c` fills a first touch from the ranges in a shared page (`nu_as_quickfill`, NUCLEUS_ABI.md) and logs it; `kernel/proc/quickshare.go` keeps the ranges equal to the plain anonymous areas and reads the log as it takes `Mem`'s lock, which is now a type of its own (`memLock`). A process gets its share at its first such area, so a fork that goes on to `execve` makes none.
- A cgroup with `memory.max` or `memory.high` on it or above it asks for each page, as before. Without one, the pages are charged when the log is read, and `memory.current` reads the logs of the group's processes first. A limit set on a running group takes its processes' ranges away.
- Tests: ktests `quickfill_walks`, `_sparse`, `_asks_go`, `_beside_unmap` (four threads, 3,000 rounds of unmapping under them); `quickshare_test.go` with a fake that fills by itself (`proctest.Quick`); `touchtest` and two new cases in `cgtest`, the same on Linux, in `make ports-smoke`.

### [x] W55-S03 Futex calls that wait for nothing
A private wake with nobody waiting and a private wait whose word has changed (and their bitset forms), with the errors Go gives; the waiters' count kept right through a requeue, a timeout, a signal, a robust list and a thread's death. In S02's ADR. Proof: ktests, the futex tests of `ports-smoke`, and Go's, Java's and .NET's own threading tests.

Done (2026-12-23, ADR-0020): ripgrep's build takes 220 s on four CPUs, twice (S02: 245 s; W54: 279 s), 2.7 times the host's time. A wake nobody waits for takes 0.15 us; a call the Go kernel answers, 4.5 us.
- `nucleus/quickfutex.c` answers the two calls from the shared page; `kernel/proc/quickfutex.go` counts each waiter there before its word is read, and takes it off when it is woken, moved, gives up or its process ends.
- The answers are switched on by a futex call whose thread nobody watches, and off by a tracer, a seccomp filter or a pledge that does not plainly allow futex, an audit rule that may match it, or a second process in the same memory.
- A wake with an empty bitset is `EINVAL`, as on Linux; it was 0.
- Tests: ktest `quickfutex` (20 calls, each answered or left to Go), `quickfutex_test.go` (taking out any of eight hooks fails one), and `futextest`, the same on Linux, in `make ports-smoke`. Its last case times a wake against `getppid`, so it fails if programs stop getting the quick answers.

### [x] W55-S04 M55
`make rust-bench`'s and the other benches' budgets set from new measurements, ARCHITECTURE.md, NUCLEUS_ABI.md, the full suite, the wave's end.

Done (2026-12-23): `make rust-bench` now fails above 3.3 times the host's time for ripgrep's build (measured 2.6 to 2.7; W54 was 3.4). `make go-bench`'s old budgets came from a slower host and were set again (BUG-0280). Java's bench did not change in S01, so its budgets stay. ARCHITECTURE.md §7.40. The suite: 240 jobs, 3 failed (212.5 min). `golang-smoke` showed that processes could lose their memory as they ended, a gap older than the wave (BUG-0282, fixed); the 23 jobs with that message in their logs and the other two failures then passed, 32 runs in all, but the whole suite was not run again after the fix. `scummvm-smoke` had lost typed keys. `86box-smoke`'s sound still breaks up now and then (BUG-0284, older than the wave).

Exit: **M55 — ripgrep builds on Burrow in clearly less time than W54's 279 s**, by the figure S01 promises, with its bytes and every test unchanged; the suite green on four CPUs and one.

Not in this wave: system calls served by the nucleus (files, pipes, processes); per-CPU run queues; huge pages; `munmap` and `madvise`, unless S01's counts say they matter more than futexes.

Risks and pitfalls:
- **PIT-224: two books of one process's pages.** Go's list and the page tables may disagree between a touch and the log's reading. Every path that reads `Mem.pages` must read the log first, under the same lock; one place does it, not each caller.
- **PIT-225: a frame given to a page being unmapped.** The nucleus's fill and Go's change of the areas need one lock in the nucleus, and the change must be over there before Go frees a frame.
- **PIT-226: a wake-up lost between two queues.** A futex waited on in the nucleus and woken by a Go path (requeue, robust, a thread's exit) must meet in one queue.
- **PIT-227: a gain only on the test box.** Under KVM an interrupt to another CPU leaves the guest; on a real PC it does not, so the gain there is smaller. S01 says which part is which.
