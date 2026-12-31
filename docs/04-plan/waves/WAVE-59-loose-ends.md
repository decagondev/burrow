# W59 Loose ends  (M59)  — status: done (2026-12-31)

Goal: three things that everyday use runs into, and that waited because each touches a path everything goes through. A terminal that closes ends what ran in it, a machine keeps the network address its disk gives it, and a wait is not cut short by a signal that somebody else took.

Why now (the owner, 2026-12-30): W58's readers held every page of the manual against the code. What was small was mended at once; these were written down as bugs with "wants a slice". A short wave closes them and is a clean place to stop.

Where we start (read 2026-12-30):
- **Sessions.** `setsid`, process groups, stops and `SIGTTIN` are as on Linux, but a terminal does not know whose session it serves. `TIOCSCTTY` takes any terminal for any process, opening one gives none, a leader's end tells nobody, and closing a terminal's other end signals only the foreground group (BUG-0328).
- **`/etc/net.conf`.** The network starts before the disks are found, with the initrd's file. The root's is never read, and `dns` is only heard when a lease brings it (BUG-0314).
- **`EINTR`.** A call that a signal woke answers `EINTR` when, by the time it ends, another thread took the signal. Linux runs the call again (BUG-0283).

Design:
- **The terminal knows its session** (`kernel/tty`): its number, set by `TIOCSCTTY`, by the first open without `O_NOCTTY` by a leader that has none, and by the kernel's console for the program it starts. Which terminal a process has stays with the process, as Linux keeps it.
- **One place lets go** (`kernel/proc/session.go`): a leader's end, `TIOCNOTTY` by a leader and the closing of the other end all go through it, each with the signals Linux sends.
- **The root's `net.conf` counts only where it says something.** Roots made until now carry the initrd's file, whose address is QEMU's; one that is the same as the initrd's is passed over, so no kept root changes its address by itself.
- **A call runs again only when a signal woke it.** An `EINTR` that a seccomp filter answers, or `restart_syscall`'s, stays what it is.

### [x] W59-S01 A wait nobody meant to end (E70.F01, BUG-0283)
- **What:** `finishLeavingReply` sets a call back to its `SYSCALL` when its thread was woken and no signal is left, also when the process is stopped at that moment.
- **Proof:** a host test in which a second thread takes the signal, seen to fail; one with an `EINTR` of seccomp's, which stays; `TestStopSigchldAndWaitid` many times on a loaded machine.
- **Done:** 2026-12-30. `takeSignal` says whether the thread had been woken, and `finishUnsignalled` (`kernel/proc/restart.go`) runs the call again. `TestStopSigchldAndWaitid` ran 21,600 times, 24 at once on 16 CPUs, without a failure; it had failed once or twice in 7,200.

### [x] W59-S02 Sessions and their terminal (E70.F02, BUG-0328)
- **What:** `TIOCSCTTY` with Linux's rules, a terminal by opening it, `SIGHUP` at the leader's end and when the other end closes, `SIGHUP` and `SIGCONT` for a stopped group that is left alone; `TIOCGSID` and `TIOCGPGRP` answer for the caller's terminal only.
- **Proof:** host tests for each; `user/sessiontest` with the same answers on the host's Linux and on Burrow; the smokes that live on terminals (ssh, tmux, st, podman, bash).
- **Done:** 2026-12-30. `kernel/tty/session.go`, `kernel/proc/session.go`; `user/sessiontest` answers the same on Linux and on Burrow. The smokes that live on terminals pass on 4 CPUs and on 1.

### [x] W59-S03 The address on the disk (E70.F03, BUG-0314)
- **What:** the root's `/etc/net.conf` is read when the root is mounted and the cards that it changes get their new settings; `dns` lines of a fixed address go into `/etc/resolv.conf`; the cards that the file does not name keep the image's settings, `net=dhcp` among them.
- **Proof:** `make netconf-smoke`: an address written on Burrow is there after the next start, and names are looked up at the server the file names.
- **Done:** 2026-12-30. `kernel/netstack/rootconf.go`, `kernel/cmd/kernel/netroot.go`; `make netconf-smoke` writes the file on Burrow and starts the same root twice more. Changed from the plan: the file wins over `net=dhcp` for the cards it names, since a file somebody wrote on the disk says more than how the image was made.

### [x] W59-S04 Small answers (E70.F04, BUG-0329)
- **What:** those of BUG-0329 that take little: root's `SCM_CREDENTIALS`, `bind` with `AF_UNSPEC`, the thread number of `SECCOMP_FILTER_FLAG_TSYNC` in a pid namespace. The rest stays listed.
- **Proof:** host tests.
- **Done:** 2026-12-30. `TestBUG0329ClaimedCredentials`, `TestBUG0329BindAnyFamily`, `TestBUG0329TsyncNamesItsOwnNumber`. Six smaller ones stay listed in BUG-0329.

### [x] W59-S05 M59
- **What:** the demo, the pages, ARCHITECTURE.md §7.44, the full suite, the wave's docs.
- **Done:** 2026-12-31. `make loose-ends-demo-smoke` on 4 CPUs and on 1. It failed at first: busybox was built without `nohup`, so the job that should stay had never started (`user/busybox.config`). ARCHITECTURE.md §7.44.

Exit: **M59 demo — close the lid.** `make loose-ends-demo-smoke`: a root is given a fixed address in its own `/etc/net.conf` and starts with it; over ssh to that address a user starts one job in the foreground and stops another, and the connection is cut: both are gone, and one started with `nohup` in the background is still there.

Not in this wave: BUG-0284 (a sound that breaks up on one CPU), BUG-0253 and BUG-0248 (Firefox's own sandbox, `strace` on it), a hung-up console whose old descriptors are dead for writing.

Risks:
- **Every login goes through S02.** A program that leaned on Burrow's laxness fails after it. The full suite is the check, and what fails there is first asked of Linux.
- **A kept root could lose its network in S03.** Hence the comparison with the initrd's file, and the log line that says which file was used.
