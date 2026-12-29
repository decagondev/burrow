# Sandboxing on Burrow

Burrow gives a process the tools Linux and OpenBSD give for running with less than root: capabilities that split root, `no_new_privs`, seccomp-bpf filters, Landlock rulesets, OpenBSD's `pledge` and `unveil`, and a random layout with W^X for every program. `svc`, a service supervisor on every ext2 root, uses them to start each service in its own sandbox. Every refusal can be an audit record (W37, [AUDIT.md](AUDIT.md)). This guide is for whoever writes a service's file or sandboxes a program. The design is in [ADR-0016](../03-decisions/ADR-0016-sandboxing.md) and ARCHITECTURE.md §7.23, and the wave in [WAVE-38](../04-plan/waves/WAVE-38-sandboxing.md).

A program built for Linux that sandboxes itself (Chrome's or Docker's seccomp profiles, Landlock's `sandboxer`, `capsh`-style capability code) behaves on Burrow as it does on Linux: the numbers, structures and answers are Linux's.

## 1. Capabilities and no_new_privs

Root is Linux's 41 capabilities in five sets (permitted, effective, inheritable, bounding, ambient), with securebits. `capget`/`capset`, `prctl`'s `PR_CAPBSET_*`, `PR_CAP_AMBIENT_*` and `PR_SET_SECUREBITS` work as on Linux, and `/proc/<pid>/status` shows the sets as `CapInh`, `CapPrm`, `CapEff`, `CapBnd` and `CapAmb`.

- A capability dropped from the bounding set never comes back, even through a set-user-id root program. `svc` drops what a service does not need, and dropbear's sessions inherit dropbear's bounding set: root logged in over ssh cannot set the clock (`CAP_SYS_TIME`).
- Ambient capabilities survive `execve` as a non-root user, which is how busybox `httpd` binds port 80 as `www`.
- There are no file capabilities (no extended attributes). A set-user-id root program still gets the full set unless `SECBIT_NOROOT` is set.
- `prctl(PR_SET_NO_NEW_PRIVS)` makes `execve` ignore set-id bits for good, for the process and its children. A seccomp filter or Landlock domain needs it, or `CAP_SYS_ADMIN`.

## 2. seccomp

`seccomp(2)` and `prctl(PR_SET_SECCOMP)` take Linux's classic BPF over `seccomp_data`, with every action (`KILL_PROCESS`, `KILL_THREAD`, `TRAP`, `ERRNO`, `TRACE`, `LOG`, `ALLOW`) and the flags `TSYNC`, `LOG` and `SPEC_ALLOW`. `USER_NOTIF` is refused. `seccomp_data.arch` is `AUDIT_ARCH_X86_64`, and x32's numbers reach the filter as Linux passes them.

`scload` runs a program under a profile in Docker's JSON format:

```sh
scload -- /bin/busybox sh                         # /etc/seccomp/docker-default.json
scload -profile my.json -log -- /usr/bin/prog     # every refusal an audit record
scload -probe                                     # twelve calls with known answers
```

Docker's default profile (`initrd/etc/seccomp/docker-default.json`, moby's `profiles/seccomp/v0.3.0`) compiles to 1171 instructions. svc and scload add a rule allowing `pledge` and `unveil` (`AllowNarrowing`), which only take rights away, as the profile allows `seccomp` and `landlock_*`. Linux's allow cache answers most calls with one bit test, so `getpid` under the profile costs what a plain one does, about 8 us under KVM (`make sandbox-bench`).

## 3. Landlock

`landlock_create_ruleset`, `landlock_add_rule` and `landlock_restrict_self` (Linux's 444-446) speak ABI 6:

- file system rights beneath a directory or on a file, `REFER` included;
- TCP bind and connect ports;
- abstract Unix socket and signal scoping.

A domain has up to 16 layers and survives `fork` and `execve`. Linux's sample `sandboxer` runs as written:

```sh
LL_FS_RO=/ LL_FS_RW=/tmp sandboxer /bin/sh
```

Paths are checked on the walk's resolved path, after the permission bits: a file the permission bits refuse is `EACCES` from them, and only a file they allow can be refused by Landlock (which writes a `landlock` record).

## 4. pledge and unveil

OpenBSD's calls are Burrow's own, 0x4010 and 0x4011, declared in `<burrow/pledge.h>` for musl programs:

```c
unveil("/var/www", "rx");
unveil(NULL, NULL);                        /* no more unveils */
pledge("stdio rpath inet", "stdio rpath");  /* promises, execpromises */
```

- `pledge` compiles OpenBSD's promise table into a filter the kernel keeps on the process. A call outside the promises kills with `SIGABRT`, or returns `ENOSYS` when the promises include `error`. Either way it writes a `pledge` record naming the promise that was missing.
- The execpromises become the promises of the program `execve` starts. Without execpromises, that program runs unpledged.
- `unveil` is a Landlock domain of its own, and `execve` drops it, as on OpenBSD.

busybox `httpd` unveils its document root and pledges itself after start-up (`user/busybox-patches/httpd-pledge.patch`). Its CGI programs run with `stdio rpath error`.

## 5. ASLR and W^X

Every `execve` draws a new layout: the stack and vDSO, the mmap base, a PIE's and musl's loader's bases, and `brk`'s start, with at least Linux's random bits (`user/aslrtest`). `personality(ADDR_NO_RANDOMIZE)` (gdb's `disable-randomization`, `busybox setarch linux64 -R`) and kargs `norandmaps` keep the fixed layout. `/proc/sys/kernel/randomize_va_space` reports which one is in effect.

W^X refuses a mapping that is writable and executable at once, whether `mmap` or `mprotect` asks for it (`EACCES`). kargs `wx=off|log|enforce` choose the policy (enforce by default), and each refusal or logged request is a `wx` record. JITs that need such memory carry a `.note.burrow.wxneeded` section: `make` adds it to Node (V8) with the Makefile's `wx_exempt`. Since W45-S04 an extended attribute does the same without changing the file: `user.pax.flags` holding `m`, PaX's and grsecurity's mark (`setfattr -n user.pax.flags -v m`, or `scripts/paxmark.sh` on an ext2 image); the JDK's launchers carry it, since jlink refuses a JDK whose files changed. Whoever may set a file's `user.*` attributes may rewrite the file too, so it trusts no one more than the note does; a copy (jlink's own image, for one) carries neither. Qt's static programs ask once, are refused, and go on without the mapping.

W^X judges each mapping alone. One object mapped writable at one address and executable at another is allowed: this is .NET's double mapping (a `memfd` written through one view and run through the other, W44-S03, `user/rtmemory`'s `doublemap`). It is the way a JIT keeps every address either writable or executable without an exemption. PaX's MPROTECT judges the same way. Code changed through the writable view needs `membarrier(MEMBARRIER_CMD_PRIVATE_EXPEDITED_SYNC_CORE)` before another thread runs it.

The Go kernel and the nucleus keep their fixed addresses; their ASLR belongs to the trusted-boot wave.

## 6. svc

`svc` (`user/go/root/svc`) is on every ext2 root. With kargs `svc` the kernel starts `/bin/svc daemon` before login and starts it again if it dies. Each service is a file in `/etc/svc`:

```
# /etc/svc/httpd.conf
exec /bin/busybox httpd -f -p 80 -h /var/www
user www
caps net_bind_service
seccomp /etc/seccomp/docker-default.json
landlock /var/www rx
landlock /bin rx
landlock /etc r
landlock_tcp bind 80
rlimit nofile 256
restart always
after syslogd
```

| Key | Meaning |
|---|---|
| `exec` | the program and its arguments (required) |
| `user`, `group` | ids the service runs as (default root) |
| `caps` | capabilities kept, names without `CAP_`, or `none`; they become the bounding set, and as a user the ambient set |
| `no_new_privs` | `yes` or `no`; a seccomp profile sets it (seccomp wants it without `CAP_SYS_ADMIN`) |
| `seccomp` | a profile in Docker's format |
| `landlock <path> <rights>` | `r` read, `w` write and truncate, `x` execute, `c` make and remove; any line makes the file system handled |
| `landlock_tcp` | `none`, `bind <port>` or `connect <port>`; any line makes TCP handled: a service with only `bind` lines can connect nowhere |
| `rlimit <name> <soft> [hard]` | `nofile`, `nproc`, `as`, `core`, `fsize`, `stack`, `data`, `memlock` |
| `restart` | `always`, `on-failure` or `never`; restarts back off |
| `after` | services started first |
| `needs <path>` | the service is absent without that file |
| `env KEY=VALUE` | added to the environment |

Each service is launched by a short-lived `svc -launch`. It applies the steps in Linux's order, so no step undoes another: rlimits, Landlock (still root), the bounding set, the ids, capabilities and the ambient set, `PR_SET_PDEATHSIG`, `no_new_privs`, seccomp, then `execve`. A service's output goes to `syslogd`.

`svc status [name]` and `svc start|stop|restart <name>` talk to `/run/svc.sock`, which answers root or a holder of `CAP_SYS_ADMIN` only. `start` and `restart` read the service's file again (W56-S06), so a new or changed one needs no reboot; a stopped service whose file is gone is forgotten at the next `start`. When svc itself is killed, `PR_SET_PDEATHSIG` takes its services with it, and the kernel starts svc again with all of them.

The root disk ships `syslogd`, `httpd`, `dropbear` and `auditshipd` (when `/etc/audit/auditshipd.conf` exists) as services (`user/go/root/svc/etc`).

## 7. Refusals as records

| What refused | Record | When |
|---|---|---|
| seccomp | `seccomp` | a kill, `LOG`, or any answer of a filter installed with `SECCOMP_FILTER_FLAG_LOG` (`scload -log`) |
| Landlock, unveil | `landlock` (`by: unveil` for unveil) | always |
| pledge | `pledge`, with the promise that was missing | always |
| W^X | `wx` | always |
| a capability or the permission bits | `syscall` | when a rule asks: `-a always,exit -S clock_settime -F exit=-EPERM -k cap` |

`make sandbox-demo-smoke` (M38) runs a compromised CGI program under busybox `httpd`. The CGI tries to start a shell, read `/etc/shadow`, read a file outside httpd's domain and open a socket, and each step is refused. The host then finds every refusal's record, with its subject, in the copy `auditshipd` shipped (`tests/smoke/sandbox-check.py`).

## 8. What is not here

- file capabilities and extended attributes;
- seccomp's `USER_NOTIF`;
- namespaces, cgroups and jails (the next wave);
- Landlock's ABIs past 6;
- ASLR for the Go kernel and the nucleus, signed payloads and KPTI (the trusted-boot wave);
- SELinux, AppArmor and other LSM policy languages.
