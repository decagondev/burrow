# W36 Bare metal and speed  (M36)  — status: in progress
Goal: the speed a real PC showed missing comes back, and the E73s get their network. A first touch of fresh memory costs near what Linux's costs (BUG-0104: about 55 us a page against about 1), so Node's buffers, Python's objects and compilers stop paying a round trip per page; Python's process pool gains on four processes where it lost (BUG-0105); a Realtek RTL8111 driver gives the E73s (and most desktop boards) `eth0`. Demo: the DATATOM demos of 2026-11-25 run again on a real PC, Node's AES-GCM within twice the host's and the pool faster on four processes than on one, over the E73's own network card.

Where we start (after W35): every ring-3 page fault is a request the nucleus queues for the Go kernel (`uthread_fault`, `UREQ_FAULT | 14`); the dispatcher hands it to a goroutine (`System.handle`), which takes the process's `Mem` lock, asks the nucleus for a zeroed frame (`nu_page_alloc`, `frame_alloc_zeroed`), maps it (`nu_as_map`) and answers (`nu_syscall_reply`). Program files fault around in 64 KiB windows (W18-S02, W33-S02); anonymous memory maps one page a fault. A plain call's round trip is 7.2 us under KVM (W35-S07's `getppid`), so most of a fault's cost is not the round trip itself; nothing yet says where it goes. `/dev/lattrace` (W25-S01) stamps a system call's steps, not a fault's. The bare-metal network cards Burrow drives are Intel's (the 82540EM and the 82574L, W17, W28); the E73s' and the AMD PCs' boards carry Realtek's RTL8111, which QEMU does not model.

Design (decided 2026-11-26: W36 is bare metal and speed, BUG-0104, BUG-0105 and a Realtek driver; the slices are proposed):
- **Measure first.** A fault bench (`user/faultbench`, on the host's Linux and on Burrow) and `/dev/lattrace` stamps of a fault's steps say where a fault's time goes before anything changes; every later slice re-runs it.
- **Cheaper anonymous faults in Go before moving them into the nucleus.** The candidates, in order: answer a first touch on the dispatcher without a goroutine (as `quick.go` answers non-blocking calls), map a run of zeroed frames per fault (fault-around for anonymous areas, one `nu_as_map_batch`), and keep frames zeroed ahead of need. Only if that leaves a fault far from Linux's does the nucleus learn to fill demand-zero pages itself from frames Go gives it.
- **Copy-on-write and fork** are BUG-0105's half: a pool's workers start by fork, and each page they write is a copy-on-write break, the same round trip.
- **The Realtek driver is tested without its hardware.** QEMU has no RTL8111 model (only the older RTL8139), so `drivers/r8169` is host-tested against a fake device in the style of `virtio/virtiotest`, and the E73 is its on-target test; the user runs it there.

### [x] W36-S01 A page fault's cost, measured (BUG-0104)
`user/faultbench` (on the host's Linux and on Burrow): fresh anonymous pages touched for writing and for reading, a reused buffer beside them, copy-on-write breaks after a fork, each as microseconds a page and MiB/s; `/dev/lattrace` traces faults (`UREQ_FAULT | 14`) as it traces calls, so faultbench prints a first touch's steps and the Go kernel's calls per fault; `make fault-bench` (not in `make test`) runs it on go.img beside the host's run, with budgets per ACCEL from what it measures (`tests/smoke/fault-budgets.py`); the steps recorded in BUG-0104.
Done: `user/faultbench.c` (16 fresh 1 MiB buffers a batch, the median of seven; a forked child writes 8 MiB again; then 2048 first touches traced) runs on WSL's Linux and on go.img (the initrd's count is 64 files); `nucleus/uthread.c`'s `uthread_fault` stamps a fault as `nu_user_syscall` stamps a call (`lat_gate`), so writing 4294901774 (`UREQ_FAULT | 14`) to `/dev/lattrace` traces page faults; `make fault-bench` runs the host first, then go.img, and `tests/smoke/fault-budgets.py <accel> <cpus>` checks budgets at about twice the measurements, per ACCEL and CPU count, and prints each beside the host's. Under KVM on four CPUs a first write costs 14.5-16.7 us (the host 2.5), a first read 16.4-17.1 (1.0), a copy-on-write break 15.3-15.6 (3.5); fresh fills run at 241 MiB/s (1300). A first write's steps: 2.3-2.7 us to the dispatcher, 8.3-9.3 in Go with 3.6-3.8 `futex` calls (the goroutine's hand-off), 4.0-4.1 to the thread running again. On one CPU a fault takes 33 us, 27.5 of them in Go with no `futex` calls: running the request's goroutine costs more than handing it off. So S02 starts with a first touch answered on the dispatcher, without a goroutine. Under TCG: 315 us on four CPUs, 181 on one.

### [ ] W36-S02 Cheaper first touches (BUG-0104)
What S01's steps point at, from the candidates above: a first touch answered without a goroutine, anonymous fault-around, frames zeroed ahead. `make fault-bench`'s budgets tightened; Node's `crypto_bench.js` and `json_bench.js` from the DATATOM demos under KVM beside the host.

### [ ] W36-S03 Copy-on-write breaks and the process pool (BUG-0105)
Copy-on-write breaks and fork made as cheap as S02's first touches; Python's pool timed apart from its work (start, first run with the cache warm, `fork` against `forkserver`), `make python-bench`'s pool on four CPUs; `make mem-bench`'s forks.

### [ ] W36-S04 A Realtek RTL8111 driver
`drivers/r8169` (the RTL8111/8168 family: descriptor rings in DMA pages, MSI, the PHY's link, its MAC from the card's registers) as `netdev.RegisterNext`'s next `ethN`, host-tested against a fake device; the hardware report names it; a stick image for the E73 to try (the user runs it).

### [ ] W36-S05 M36
The DATATOM demos again on a real PC (the user runs them; their numbers recorded beside 2026-11-25's), the benches re-run and their budgets tightened, ARCHITECTURE.md, REAL_HARDWARE.md for the Realtek card, RISKS, the DEVLOG wave entry.

Exit: **M36 demo — bare metal and speed.** A first touch near Linux's cost, the pool faster on four processes than on one, the E73 on its own network; the suite green on four CPUs and on one; DEVLOG wave entry.

Not in this wave: HD Audio's silent codec on the E73 (`hdaudio: no codec`), the USB port that gives completion code 4, FAT write speed on a stick, Doom's keyboard grab in X (BUG-0083), Intel I210/I219 cards, Wi-Fi, huge pages.

Risks and pitfalls (to become PIT-NN in BUGS_AND_MITIGATIONS.md):
- **Fault-around for anonymous memory costs memory.** A sparse touch (a thread's 8 MiB stack, a runtime's reserved heap) would back pages nobody uses; the window must stay small, or follow what the area has touched.
- **The dispatcher must not block.** A first touch answered on the dispatcher may take `Mem`'s lock only if nothing holds it across a blocking call (a file read, a copy-on-write break of a big area), or it must decline as `quick.go` does.
- **Frames zeroed ahead are memory taken.** A pool of zeroed frames must give way to the page cache's and the out-of-memory killer's rules (W33-S04), and be counted in `/proc/meminfo`.
- **A driver with no emulator.** The Realtek driver's first real run is on the user's E73; its fake device must follow the datasheet's register behaviour closely enough that the first boot is not the first test.
