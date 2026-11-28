# ADR-0015: Audit in the Go kernel

- **Status:** Accepted
- **Date:** 2026-11-28
- **Wave:** W37

## Context
A server is asked for a security record: who did what to which object, with what result, kept where the people it records cannot change it unseen, and copied off the machine (PCI DSS 10.2-10.5, the DISA STIG's audit rules). Linux keeps it with a kernel half (`kernel/audit*.c`: filters on the system call exit, records over `NETLINK_AUDIT`) and a user half (`auditd` writes the file, `auditctl` loads rules, `audisp` ships, `ausearch` reads). Burrow has one place every ring-3 call passes, the Go dispatcher (`Thread.syscall`, ADR-0012's quick path included), and no netlink family for audit. W37 had to decide where the record is made, who keeps it, how it is protected, and what it costs when nobody asked for it.

## Options
1. **Linux's split: a kernel filter and a user daemon over `NETLINK_AUDIT`.** Linux's own `auditd`, `auditctl` and `ausearch` would run unchanged. But a daemon is a process root can stop, kill or feed, so the record is only as good as the daemon's uptime; the netlink protocol is large (rule structures, status, user messages, multicast); and the store, the chain and the shipping would still have to be written.
2. **The nucleus makes the records.** Every request passes it first, so nothing escapes. But policy in C goes against ADR-0001, the nucleus knows nothing of paths, credentials or processes, and its requests are not yet calls (a quick answer, a restart, a signal).
3. **The Go kernel makes, filters, stores and chains the records; only shipping is a program.** One hook in `Thread.syscall` sees every call with its process, credentials, resolved paths and result. The rules are parsed in Go, in auditctl's own words. The kernel writes the log itself to an append-only file on the ext2 root, each line chained by an HMAC under a key that moves forward. A program (`auditshipd`) only copies the finished lines off the machine, so killing it delays the copy and loses nothing.

## Decision
We choose option 3. Records are JSON lines with sorted keys, so a hash covers a canonical form and any host tool reads them. `/dev/audit` (root's alone) takes auditctl's lines and user records and gives readers the ring; `user/auditctl` is a thin client because the kernel parses and lists rules itself, as `auditctl -l` prints them. The store is one more reader of the ring, in the kernel: `/var/log/audit/audit.log`, kept by ext2's `APPEND_FL` for root too, every line carrying its place, the line before's mac and its own HMAC-SHA-256 under K(place / 256), the key moving by `K(n+1) = SHA-256("evolve" || K(n))` with the old one wiped, K(0) sealed for a verifier's X25519 key. `auditverify` names the first bad line of an edited, cut-into or reordered log. What the chain cannot catch (a cut tail, or a new chain forged by whoever holds the kernel) the shipped copy answers: auditshipd sends the chained lines over RFC 5425 TLS with anchors, and the collector holds what root on Burrow cannot take back. Beside Linux's always and never, Burrow adds a deny action, checked before the call, for refusals the record should carry. User records take their subject from the writing thread, never from the program. Without rules a call pays one atomic load; with rules, one bit of the union of what they can match.

## Consequences
- Linux's user-space audit tools do not run: no `NETLINK_AUDIT`, so no `auditd`, `ausearch` or `aureport` (named in the wave's "not in this wave"). Rule files from the STIG and PCI load unchanged through `auditctl -R`; what Burrow cannot honour (other arches, object fields, other lists) is refused with a reason, never accepted and ignored (PIT-155).
- The store writes from inside the kernel, so its failures are the kernel's to handle: `audit=halt|block|fail-open` says what a full disk does, and a power-off waits for the store (`Store.Drain`).
- The right to change rules or clear `APPEND_FL` is root's (euid 0) until capabilities come; `-e 2` locks the rules until a restart, even for root, and every change is a record with its writer.
- The cost is measured in one boot (`make audit-bench`): no rule and audit off are a plain boot's speed, the STIG rules under twice a plain `getpid`.
- Tested: `kernel/audit`'s host tests (listings against auditctl's form, the chain, the seal, tampering), `make audit-smoke` (the store, rotation, tampered copies, a full disk), `audit-ship-smoke` (TLS, a cut connection, a restart from the cursor), `unix-smoke` and `ssh-smoke` (user records, a deny rule), `audit-demo-smoke` (M37).
