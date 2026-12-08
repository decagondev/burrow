# ADR-0016: Sandboxing as Linux's ABI, pledge and unveil as front ends

- **Status:** Accepted
- **Date:** 2026-11-28
- **Wave:** W38

## Context
After W37, root on Burrow was one bit: an effective uid of 0 passed every check, and every other process could call anything and touch whatever its permission bits allowed. Services (dropbear, busybox `httpd`, `syslogd`, `auditshipd`) were started by hand as root. A server needs each service to run with only what it needs, so that a compromised one is refused and recorded rather than obeyed. Linux offers capabilities, `no_new_privs`, seccomp-bpf and Landlock, each with its own ABI that real programs already use (Docker's and Chrome's profiles, Landlock's `sandboxer`, dropbear's privilege drop). OpenBSD offers `pledge` and `unveil`, which are far easier to write into a program. W38 had to decide which of these Burrow speaks, where the policy runs, and who starts services in their sandboxes.

## Options
1. **Linux's ABIs only.** Capabilities, seccomp and Landlock as Linux defines them. Every Linux program that sandboxes itself works unchanged, but writing a policy by hand means BPF or rulesets, and few programs get one.
2. **OpenBSD's model only.** `pledge` and `unveil` as the kernel's mechanism. Easy to adopt in a program, but nothing built for Linux would sandbox itself, and Docker's profiles would not load.
3. **Linux's ABIs as the mechanism, pledge and unveil as front ends over them.** The kernel implements capabilities, seccomp and Landlock as Linux does. `pledge` compiles OpenBSD's promise table into a seccomp program the kernel keeps on the process, and `unveil` becomes a Landlock domain of its own. A supervisor program applies a service's sandbox from a short file before `execve`.

## Decision
We choose option 3. All of it is policy in the Go kernel (ADR-0001), with nothing new in the nucleus.

- Capabilities live on `Cred`, and every check root used to pass asks `capable(cap)` for the capability Linux asks for there.
- seccomp (`kernel/seccomp`, pure: the checker, an interpreter, a chain with Linux's allow cache) runs at the top of `Thread.syscall`, on both of the dispatcher's paths, before W37's deny rules.
- Landlock (`kernel/landlock`, pure) is asked with the walk's resolved path after the permission bits, in the same places Linux asks.
- `pledge` and `unveil` are Burrow's calls 0x4010 and 0x4011. The pledge program is checked first, apart from the threads' filter chains. unveil's domain is dropped by `execve`, as on OpenBSD.
- ASLR and W^X apply to programs, not the kernel. W^X was found with `wx=log` before `wx=enforce` became the default, and JITs opt out with an ELF note, or (since W45-S04) PaX's `user.pax.flags` attribute holding `m`, for programs whose bytes must not change (the JDK, which jlink checks).
- `svc`, a Go program on every ext2 root, is not PID 1. The kernel starts it with kargs `svc`. It launches each service through a short-lived `svc -launch` that applies the steps in Linux's order, and it restarts services by policy.

Every refusal is, or can be, an audit record with its subject (`seccomp`, `landlock`, `pledge`, `wx`, or a `syscall` record a rule asks for).

## Consequences
- Programs built for Linux sandbox themselves on Burrow as on Linux, and Docker's default profile loads as written. With Linux's allow cache, it costs a cached call almost nothing (`make sandbox-bench`).
- Two front ends share one mechanism, so a pledged program's refusals and a seccomp filter's are decided and recorded in one place. The strictest answer wins, so a pledge refuses a call before any seccomp filter is asked.
- There are no file capabilities, because there are no extended attributes. A set-user-id root program still gets the full set, bounded by what its parent's bounding set kept, unless `SECBIT_NOROOT` is set.
- The Go kernel and the nucleus keep fixed addresses. Their ASLR, signed payloads and KPTI wait for the trusted-boot wave.
- Namespaces, cgroups and seccomp's `USER_NOTIF` are not here, so there are no containers yet. They are the next wave's.
- Tested by:
  - host tests of `kernel/seccomp`, `kernel/landlock` and `kernel/pledge`, and of the capability checks with each capability alone and with none;
  - `captest`, `seccomptest`, `landlocktest`, Linux's `sandboxer`, `pledgetest`, `aslrtest` and `wxtest` in `make ports-smoke`, the same programs passing on the host's Linux;
  - `make svc-smoke`, and `make sandbox-demo-smoke` (M38).
