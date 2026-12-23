# W55 Fewer requests to the kernel  (M55)  — status: in progress

Goal: programs that use much memory and many threads run faster, because the nucleus answers by itself the two requests they make most: the first touch of a page of anonymous memory, and a private futex's wait and wake. The Go kernel still decides what a program may do; it is asked less often.

Why now (the user, 2026-12-23: the CI fix, then this wave, then a wave of everyday pieces): W54 left ripgrep's build at 3.4 times the host's time on the same four CPUs (279 s against 81 s), and its profile names the hand-over between a program's thread and the dispatcher, not the work done for it (BUG-0276).

Where we start:
- ripgrep's build makes about 25 million requests: 8.3 million first touches of anonymous memory, 4.6 million futex calls, 3 million `munmap` and 3 million `madvise`.
- W36-S02 already fills a window of 16 pages when a touch follows its neighbour, and answers a touch on the dispatcher, so what is left is the hand-over itself: an interrupt to another CPU, a thread switch, and the same back.
- W54 filled each small new mapping at once: 11% off the build (261 s), left out because `mincore` then named pages the program had not touched. It is a lower bound for what first touches cost.
- Answering `mmap`, `munmap`, `madvise` and a futex's wake on the dispatcher, without its goroutine, gained nothing (BUG-0275). Cheaper answers do not help; fewer questions may.

Design (each part an ADR if S01 says go):
- **First touches.** Go describes a process's plain anonymous areas to the nucleus and keeps a pool of zeroed frames filled. A first touch inside a described area takes a frame, maps it and returns to the program, and is written to the space's log. Go reads the log before it looks at or changes that space's pages, so its own list is never behind when it matters. Everything else (files, shared memory, copy-on-write, a refused access, an empty pool) is a request as today.
- **Private futexes.** The nucleus keeps the queues of private futexes, checks the word and puts the thread to sleep, and wakes it, with no request. Shared, PI and requeue calls stay Go's, on the same queues.
- **Policy stays in Go** (ADR-0003, ADR-0012, which turned down moving calls into the nucleus because it would split a policy over two languages). What moves here is mechanism: a frame in a range Go allowed, a sleep on an address. Signals, limits, accounting, `strace`, seccomp and audit must see what they see today; a traced or filtered thread keeps the old path.

Slices:

### [ ] W55-S01 What it is worth
A prototype of the first-touch path, on a branch of the tree not to be kept, and a count of ripgrep's futex calls by kind (a wait that sleeps, a wait refused, a wake with nobody waiting). `make rust-bench`, a Go build and a Java compile before and after, on four CPUs and one. **The wave goes on if ripgrep's build is at least 15% faster**; if not, BUG-0276 gets the numbers and the wave ends here.

### [ ] W55-S02 First touches in the nucleus
The path as designed, with its ADR: the areas, the pool, the log, the memory cgroup's charge and the out-of-memory path. Proof: ktests for each race (a touch beside `munmap`, `mprotect`, `fork` and an exit), host tests with a fake nucleus, `mincore` and `/proc/<pid>/smaps` as before.

### [ ] W55-S03 Private futexes in the nucleus
Wait, wake and their bitsets, timeouts, a signal's `EINTR`, a thread's death and robust lists, with their ADR. Proof: ktests, the futex tests of `ports-smoke`, and Go's, Java's and .NET's own threading tests.

### [ ] W55-S04 M55
`make rust-bench`'s and the other benches' budgets set from new measurements, ARCHITECTURE.md, NUCLEUS_ABI.md, the full suite, the wave's end.

Exit: **M55 — ripgrep builds on Burrow in clearly less time than W54's 279 s**, by the figure S01 promises, with its bytes and every test unchanged; the suite green on four CPUs and one.

Not in this wave: system calls served by the nucleus (files, pipes, processes); per-CPU run queues; huge pages; `munmap` and `madvise`, unless S01's counts say they matter more than futexes.

Risks and pitfalls:
- **PIT-224: two books of one process's pages.** Go's list and the page tables may disagree between a touch and the log's reading. Every path that reads `Mem.pages` must read the log first, under the same lock; one place does it, not each caller.
- **PIT-225: a frame given to a page being unmapped.** The nucleus's fill and Go's change of the areas need one lock in the nucleus, and the change must be over there before Go frees a frame.
- **PIT-226: a wake-up lost between two queues.** A futex waited on in the nucleus and woken by a Go path (requeue, robust, a thread's exit) must meet in one queue.
- **PIT-227: a gain only on the test box.** Under KVM an interrupt to another CPU leaves the guest; on a real PC it does not, so the gain there is smaller. S01 says which part is which.
