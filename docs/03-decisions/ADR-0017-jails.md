# ADR-0017: Jails as one object with Linux's namespaces and cgroup v2 as its views

- **Status:** Accepted
- **Date:** 2026-11-29
- **Wave:** W39

## Context
After W38 a service could be held to the calls, paths and capabilities it needs, but every process still saw every other: one mount table, one root, one pid space, one hostname, one set of SysV objects, one network stack. Nothing limited how many processes, how much memory or how much CPU a process tree could take. Linux answers this with namespaces (mount, UTS, IPC, pid, network, cgroup, user, time) that a process can make or join one at a time, and cgroup v2. FreeBSD answers it with one `prison` per jail. Busybox's `unshare` and `nsenter`, container runtimes and Linux's own tests speak Linux's interfaces. W39 had to decide how Burrow holds the isolation, what of Linux's interfaces it serves, where the CPU controller runs, and how a jail's network reaches the world.

## Options
1. **Linux's namespaces as separate objects**, each with its own lifetime and lookups, as Linux's `nsproxy` points to them. Every combination works, but every check that two processes may meet asks each namespace on its own.
2. **One jail object only**, FreeBSD's way, made by a Burrow call. Simple to check, but busybox's `unshare` and `nsenter` and every Linux program that makes namespaces would not work.
3. **One `Jail` of parts, with Linux's interfaces as views onto it.** A process's jail points to its parts (mounts, UTS, IPC, pid space, pid space for children, cgroup root, network stack); `unshare`, `setns` and `clone`'s `CLONE_NEW*` copy the jail with the named parts new or joined, and a Burrow jail is the case where every part is new. cgroup v2 in Go, with the nucleus told only what it must to schedule.

## Decision
We choose option 3.

- `kernel/proc/jail.go`: a process meets another process, a mount, an IPC object or a socket only through its jail's parts. Root makes jails (`CAP_SYS_ADMIN`; `chroot` `CAP_SYS_CHROOT`). There are no user namespaces: `CLONE_NEWUSER` is `EINVAL`, as on a Linux built without them.
- Mounts are private (`kernel/vfs/mounts.go`, `views.go`: a view is a copy of the mount table); `MS_SHARED` waits for the OCI wave.
- Pid namespaces keep global numbers inside the kernel and translate at every crossing (`pidns.go`: `out`, `in`, `lookPID`); a namespace's init adopts its orphans and its death kills the namespace.
- cgroup v2 is pure Go (`kernel/cgroup`, mounted at `/sys/fs/cgroup`): `pids` charged at fork and thread start, `memory` charged where the kernel hands a process frames (a wrapper of the nucleus, `cgcharge.go`), the out-of-memory kill chosen inside the group. W33's page cache is not charged.
- The cpu controller is the one part in the nucleus (ADR-0001: the scheduler is mechanism): `nucleus/cgsched.c` (pure) gives groups weighted virtual run time and quotas, set through `nu_cgroup_set`/`move`/`destroy`/`stat` (0x1033-0x1036). Only user threads are in groups; the Go kernel's threads are never throttled.
- A network namespace is a gVisor stack of its own (`netns.go`), linked by veth pairs and a learning bridge (`netstack/veth.go`, `bridge.go`), made through rtnetlink as busybox `ip` speaks it. NAT (masquerade out, port forwards in) is gVisor's iptables set by Burrow's call 0x4012 until iptables' interfaces are served.
- The `jail` tool (`user/go/root/jail`) gathers the calls into `jail run|list|exec|stop`, drops `CAP_SYS_ADMIN`, `CAP_SYS_TIME`, `CAP_SYS_BOOT`, `CAP_AUDIT_CONTROL`, `CAP_SYS_MODULE` and `CAP_NET_ADMIN` from the jail's bounding set, and svc's `jail` key runs a service in one.
- Audit records name a jailed subject's jail (`subj.jail`, the cgroup below `/jails`).

## Consequences
- busybox `unshare`, `nsenter`, `ip` and `mount` work unchanged, and Linux's own programs (`mounttest`, `nstest`, `pidnstest`, `cgtest`, `netnstest` on the host's Linux as root) are the tests.
- Isolation is checked in one place per kind of meeting, so an escape is a missed check in `jail.go`'s helpers rather than a missed namespace. `user/jailescape` keeps the well-known escapes as a regression.
- A jail's calls cost what they cost outside (`make jail-bench`: getpid and the ping-pongs within noise under KVM), and a `jail run` of `true` takes about 0.1 s.
- Each network namespace is a whole gVisor stack: forwarding, conntrack and masquerade come for free, at the price of a stack's goroutines and memory per jail.
- Without user namespaces there are no rootless jails, and root inside a jail is held only by its bounding set and its namespaces. User namespaces, propagation, overlayfs, OCI images and iptables' interfaces are the OCI wave's.
- Tested by host tests of `kernel/cgroup`, `nucleus/cgsched.c`, the pid translation, veth, the bridge and NAT; `mounttest`, `nstest`, `pidnstest`, `cgtest`, `cputest` and `netnstest` in `make ports-smoke`; ktest suite `cgsched`; `make jail-smoke` and `make jail-demo-smoke` (M39).
