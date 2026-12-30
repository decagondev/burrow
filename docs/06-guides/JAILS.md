# Jails on Burrow

A jail gives a process tree its own `/`, its own pids starting at 1, its own hostname and SysV objects, its own network stack behind a bridge, and a cgroup that holds it to a number of processes, an amount of memory and a share of a CPU. Burrow serves Linux's interfaces for all of it (`unshare`, `setns`, `clone`'s and `clone3`'s `CLONE_NEW*`, `mount`, `pivot_root`, `chroot`, `cgroup2`, rtnetlink), so busybox `unshare`, `nsenter`, `ip` and `mount` work unchanged. The `jail` tool gathers them into one command, and `svc` runs a service in a jail. This guide is for whoever runs a jail or writes one into a service's file. The design is in [ADR-0017](../03-decisions/ADR-0017-jails.md) and ARCHITECTURE.md §7.24, and the wave in [WAVE-39](../04-plan/waves/WAVE-39-jails.md). Sandboxing inside a jail is [SANDBOXING.md](SANDBOXING.md).

Only root makes jails: every `CLONE_NEW*`, `mount` and `pivot_root` wants `CAP_SYS_ADMIN`, and `chroot` `CAP_SYS_CHROOT`. User namespaces came later (W41-S08): a jail is still root's, and [CONTAINERS.md](CONTAINERS.md) is how a user runs one.

## 1. The jail tool

`jail` is on every ext2 root (`/bin/jail`, `ROOT_JAIL`):

```sh
jail run --name web --root /jails/web --hostname web --net 10.99.0.2/24 \
    --mem 64M --pids 32 --cpu 25 --publish 8090:80 -- /bin/busybox httpd -f -p 80 -h /www
jail list                       # each jail with its pids.current and memory.current
jail exec web -- /bin/busybox ps
jail stop web                   # cgroup.kill; the veth, the forward and the group go away
```

- `--root` is a directory with the jail's programs (a static busybox is enough). It is bound on itself and becomes `/` through `pivot_root`; the jail gets its own `/proc`, a tmpfs `/tmp` and a `/dev` with `null`, `zero`, `full`, `random`, `urandom`, `tty`, `ptmx` and `pts` (the machine's whole `/dev` until BUG-0311).
- Every namespace is new: mount, UTS, IPC, pid, cgroup and network. The command runs as the jail's pid 1, with `jail -init` before it naming the jail and setting it up.
- `--net` puts one end of a veth pair in the jail with that address and the other on `bridge0` (10.99.0.1/24, made the first time). The bridge's subnet is masqueraded out of `eth0`, so a jail reaches the host and the world, and the jails on `bridge0` reach each other. Without `--net` a jail has only `lo`.
- `--publish HOST:JAIL` forwards a TCP port of the machine to the jail's port; it may be given more than once.
- `--mem`, `--pids` and `--cpu` (a percentage of one CPU) are the jail's `memory.max`, `pids.max` and `cpu.max` in `/sys/fs/cgroup/jails/<name>`. The jail tool's own threads count toward `pids.max` while `jail exec` runs.
- The jail's bounding set lacks `CAP_SYS_ADMIN`, `CAP_SYS_TIME`, `CAP_SYS_BOOT`, `CAP_AUDIT_CONTROL`, `CAP_SYS_MODULE` and `CAP_NET_ADMIN`, so root inside cannot mount, make namespaces, set the clock, restart the machine, change audit rules or reconfigure its network.

## 2. A jail as a service

svc's `jail` key takes `jail run`'s flags; the service's name is the jail's name, and svc's other sandbox keys do not apply:

```
# /etc/svc/web.conf
exec /bin/busybox httpd -f -p 80 -h /www
jail --root /jails/web --hostname web --net 10.99.0.2/24 --mem 64M --pids 32 --publish 8090:80
restart always
```

When the jail's pid 1 dies the jail dies, and svc runs it again by its `restart` policy. A run that finds an empty group or a forward left behind by a killed one clears them first.

## 3. Linux's interfaces one at a time

```sh
unshare -p -f --mount-proc sh       # a shell that is pid 1 of its own namespace
unshare -u sh -c 'hostname inner; hostname'
nsenter -t <pid> -m -u -p -n sh     # into a running jail's namespaces
ip link add v0 type veth peer name v1; ip link set v1 netns <pid>
mount -t tmpfs -o size=16m none /mnt; mount --bind /a /b; umount -l /b
```

- Mounts are private unless made shared or slave (`MS_SHARED`, `MS_SLAVE`; since W41-S04, `kernel/vfs/propagate.go`). A jail may mount binds, `tmpfs`, `proc` (its mounter's pid namespace), `sysfs` and `cgroup2` (from its cgroup namespace); `devpts` instances are not here.
- `/proc/<pid>/ns/` has `ipc`, `mnt`, `pid`, `pid_for_children`, `uts`, `cgroup` and `net`, for `setns` and for telling namespaces apart by inode.
- A pid namespace's processes see their own numbers everywhere a pid crosses (`getpid`, `kill`, `wait4`, `/proc`, `SCM_CREDENTIALS`, `si_pid`); a process outside them is not there.
- cgroup v2 is mounted at `/sys/fs/cgroup` with the `pids`, `memory` and `cpu` controllers: `cgroup.procs`, `cgroup.subtree_control`, `cgroup.kill`, `cgroup.events`, `pids.max`, `pids.events`, `memory.max`, `memory.current`, `memory.events` (`oom_kill`), `cpu.max`, `cpu.weight` and `cpu.stat`. Page-cache pages are not charged to a group.

## 4. Records

An audit record of a jailed process names its jail (`"subj": {"jail": "work", ...}`), so a rule like

```
-a always,exit -F arch=b64 -S mount,unshare,settimeofday,clock_settime,reboot -F exit=-EPERM -k jail-escape
```

records each escape attempt with the jail it came from ([AUDIT.md](AUDIT.md)). `user/jailescape` tries the well-known escapes from inside a jail (chroot's `..`, `/proc/<outside pid>`, `kill` of an outside pid, a mount, `unshare`, the root stack's loopback, the clock, `reboot`, an rtnetlink change) and wants each refused.

## 5. What it costs

`make jail-bench` runs `lat` outside and inside a jail in one boot: under KVM getpid, the clock and the ping-pongs are the same within the noise of one boot (getpid 8.3 us inside, 8.7 outside), and a `jail run` of `true` takes 0.1 s (`tests/smoke/jail-budgets.py`).

## 6. What is not here

User namespaces and rootless jails; mount propagation; overlayfs, OCI images and their runtimes; `iptables`' and nftables' interfaces (NAT is Burrow's call 0x4012, `<burrow/jail.h>`); cgroup v2's `io` and `cpuset` controllers; time namespaces; seccomp's `USER_NOTIF`. These are the OCI wave's.
