# Audit on Burrow

Burrow's kernel keeps a security record: which system calls were made, by whom, on what, with what result, and what login programs say happened. It filters calls by rules in Linux `auditctl`'s language, writes the record itself to an append-only, hash-chained log on the ext2 root, and `auditshipd` copies it to another machine over TLS. This guide is for the operator. The design is in [ADR-0015](../03-decisions/ADR-0015-audit.md) and ARCHITECTURE.md §7.22, and the wave in [WAVE-37](../04-plan/waves/WAVE-37-audit.md).

## 1. What you get with no setup

A boot from an ext2 root (`make run-unix`) opens `/var/log/audit/audit.log` and keeps:

- `audit` records for audit's start, every rule change, and any records lost;
- `power` records for each restart and power-off;
- `user` records from busybox `login`, `su` and `passwd` and from dropbear: logins, failed logins, `su`, password changes;
- an `attr` record whenever someone sets or clears a file's append-only or immutable flag.

No system call is recorded until a rule asks for it. With no rules a call costs one atomic load.

Each line is one JSON object with sorted keys:

```json
{"chain":5,"mac":"…","msg":{"acct":"alice","exe":"/bin/login","op":"login","res":"failed","terminal":"tty1"},"prev":"…","seq":4,"subj":{"auid":4294967295,"comm":"login","euid":0,…},"time":1795856095116174016,"type":"user","user_type":"USER_LOGIN"}
```

The fields:

- `subj` is who: the pid and tid, the four uids and gids, the login uid (`auid`, -1 until a login sets it), the session, comm, exe and tty, and since W39-S08 `jail`, the name of the jail a process is in (its cgroup below `/sys/fs/cgroup/jails`; absent outside one, [JAILS.md](JAILS.md)).
- A `syscall` record has the call's number, its first four arguments, `result` and `success`, and what the call named: `path`, `saddr` and `argv`. It also has `denied` for EACCES and EPERM, `key` for the rule that wanted it, and `cred_before`/`cred_after` when the call changed the subject's ids.
- `chain`, `prev` and `mac` belong to the store; see section 4.

## 2. Rules

`auditctl` (root only) speaks to `/dev/audit`:

```sh
auditctl -a always,exit -F arch=b64 -S openat -F exit=-EACCES -F auid>=1000 -k denied-open
auditctl -w /etc/passwd -p wa -k identity       # a watch: writes and attribute changes
auditctl -l                                     # list, as Linux's auditctl -l prints
auditctl -d always,exit -F arch=b64 -S openat …  # delete one; -D deletes all
auditctl -s                                     # status
auditctl -e 0 | -e 1 | -e 2                     # off, on, on and locked until restart
auditctl -R /etc/audit/pci.rules                # a file, line by line
auditctl -m "backup started"                    # a user record of your own
```

The kernel parses rules itself and refuses what it cannot honour, with the reason, rather than accepting and ignoring it. It refuses:

- lists other than `exit`;
- arches other than b64;
- object fields such as SELinux labels;
- unknown call names.

The first rule that matches a finished call decides: `always` records it and `never` does not. A watch on a directory covers everything below it.

Two files ship in `/etc/audit`:

- `pci.rules`: PCI DSS 10.2's groups, keyed by their numbers.
- `stig.rules`: the STIG's lists. It ends in `-e 2`, so load it last.

**Rules at boot.** The kernel loads `/etc/audit/audit.rules`, if the root has one, right after the store starts. Each change is recorded, and a refused line is named in the boot log. In that file ids must be numbers (`-F uid=1001`), because only `auditctl` turns names into numbers.

**Deny rules** are Burrow's own action. They refuse a call before it runs and record the refusal:

```sh
auditctl -a always,deny -F arch=b64 -S connect -F uid=1001 -k net-deny
```

The call returns EACCES, and the record says `"action":"deny"`. A deny rule must name its calls with `-S`, and it cannot test the result (`exit`, `success`), since it is decided first. `rt_sigreturn`, `exit`, `exit_group` and `restart_syscall` cannot be denied.

## 3. User records

A root program writes one line to `/dev/audit`:

```
user USER_LOGIN op=login acct="alice" exe="/bin/login" terminal=tty1 res=failed
```

`TYPE` is one of Linux's user record types (`USER_AUTH`, `USER_LOGIN`, `USER_CHAUTHTOK`, `USER_START`, `ADD_USER` …), and a value with spaces is quoted. The kernel adds the writer's subject, so a program can say what happened but not who it is. Login programs also write `/proc/self/loginuid` before they become the user, so every record of the session carries that login uid, `su` included. Nothing is recorded while audit is off (`-e 0`).

## 4. The log and its chain

The store lives in `/var/log/audit/audit.log`, mode 0600, and is append-only even for root: `>`, `rm` and `mv` of it are refused. Past `audit_size=` bytes (8 MiB) it is rotated to `audit.log.1` through `.4`.

Every line carries:

- `chain`: its place;
- `prev`: the line before's `mac`;
- `mac`: an HMAC-SHA-256 of the line, under a key that moves forward every 256 lines and is wiped behind.

Each boot starts a chain with a `log-start` line. Its first key is sealed for the verifier's public key in `/etc/audit/verifier.pub` (64 hex digits). Without that file the key is written in the clear: an edit is still caught, but a rewrite by someone who read the key is not, and the boot warns.

```sh
build/auditverify -genkey priv pub          # on the host; put pub in the root's /etc/audit/verifier.pub
auditverify -key priv audit.log.2 audit.log.1 audit.log   # oldest first
```

`auditverify` (the same static binary on the host and on Burrow) names the first bad line, with why:

- its mac does not match (edited);
- it is at the wrong place (removed or moved);
- a later boot's `after` does not follow on;
- a seal is wrong.

A torn last line (a full disk, a power cut) is reported, not refused.

What to do when the store cannot write is set by kargs `audit=`:

- `fail-open` (the default) keeps 4 MiB of lines, then drops them and records how many were lost;
- `block` holds every call a rule may record until the store writes again;
- `halt` prints the reason on the screen and the serial line, syncs and powers off.

## 5. Shipping

`/bin/auditshipd` (on every ext2 root) follows the stored files and sends each chained line as an RFC 5424 message over RFC 5425 TLS. `/etc/audit/auditshipd.conf`:

```
server=collector.example:6514
ca=/etc/audit/collector.pem
```

How it behaves:

- It keeps its place by the mac of the last line sent, in `/var/lib/auditshipd/cursor`.
- It resends its last 4 MiB on every new connection, since TLS cannot say what a lost connection delivered. A collector keeps each line once by its mac.
- It sends an `anchor` every minute (`-anchor`) and when stopped with SIGTERM. The anchor gives the lines so far, the last mac and the hash of the last line, so the collector can check what it should hold.

Set the clock first: TLS refuses a certificate "not yet valid". As root, run `ntpd -n -q -p <server>`; root may set `CLOCK_REALTIME`.

On the collector, `auditverify` checks the received lines as one file.

## 6. What is not here

- No `NETLINK_AUDIT`, so Linux's `auditd`, `ausearch` and `aureport` do not run.
- No capabilities: audit's controls are euid 0's.
- No other arches' calls, and no SELinux fields.
- A user-space program cannot decide a call. Deny rules are the kernel's.

The demo of all of it is `make audit-demo-smoke`. `make audit-bench` measures what it costs.
