# Debugging Guide

Sections 1-5 are for debugging Burrow itself (the boot chain, the nucleus, the Go kernel); section 6 (W35) is for debugging programs that run on Burrow, with strace and gdb there.

## 1. First moves for any failure

1. Read the serial log: `build/smoke-*.log`, or `make run`.
2. The last marker tells you which slice to suspect.
3. One-letter codes are in [BOOT_PROTOCOL.md §5](../02-architecture/BOOT_PROTOCOL.md).
4. If QEMU resets or hangs, use the tools below, then open a BUG entry *before* fixing.

## 2. QEMU flags

| Flag | Use |
|---|---|
| `-d int,cpu_reset -D build/qemu.log` | log every interrupt/exception and the CPU state at a triple fault |
| `-no-reboot -no-shutdown` | stop instead of rebooting on triple fault, so you can inspect |
| `-monitor stdio` (instead of `-serial mon:stdio`) | `info registers`, `info mem`, `info tlb`, `x /16gx 0x1000` |
| `-s -S` | gdb server on :1234, start paused (`make debug`) |

Triple fault recipe: run with `-d int,cpu_reset -no-reboot`, search the log for the **first** `v=0e` (page fault) or `v=0d` (GP) before `check_exception old: 0x8` → that RIP and CR2 are the culprit.

## 3. GDB across CPU modes

```text
make debug                  # terminal 1
gdb -x scripts/gdbinit      # terminal 2: stops at 0x7c00 in i8086 mode
(gdb) x/8i $pc              # 16-bit disassembly (cs*16 + ip on real mode!)
(gdb) set architecture i386:x86-64
(gdb) add-symbol-file build/loader.elf
(gdb) break loader_main
(gdb) continue
(gdb) x/16gx 0x1000         # boot_info
(gdb) x/7gx 0x2000          # first E820 entries (24 bytes each)
```

In real mode gdb ignores segments: an address `ds:si` is `ds*16+si`. Use `p/x $ds*16+$si`.

## 4. Reading a GDT descriptor

`0x00AF9A000000FFFF` → limit 0xFFFF, base 0, access `0x9A` (present, ring 0, code, readable), flags `0xA` (G=1, L=1 long mode, D=0). Data `0xCF92...`: access `0x92` (present, data, writable), flags `0xC` (G=1, D=1).

## 5. Common traps

| Symptom | Usual cause |
|---|---|
| Reboot loop right after `[stage2] entering protected mode` | GDT pointer wrong / far jump selector wrong |
| Reset right after enabling paging | page tables not identity-mapping the code you are executing |
| Loader prints garbage | stack not aligned, or SSE used without enabling (`-mgeneral-regs-only` missing) |
| Random corruption in interrupt-heavy code | red zone (`-mno-red-zone` missing) |
| Works in QEMU, fails on hardware | uninitialised memory assumed zero, or BIOS-reserved memory used |
| Go runtime crashes early (W6) | missing syscall (check `[shim] UNIMPLEMENTED`), FS base not restored on switch, SSE off |

## 6. Debugging programs on Burrow (W35)

Since W35 a program on Burrow can be stopped, traced and debugged as on
Linux: job control in the shell, strace and gdb on the `DEVDATA` disk, and
gdbserver for the host's own gdb. This guide is how to use them; the
design is [ARCHITECTURE.md §7.20](../02-architecture/ARCHITECTURE.md), and
what each call does is in [POSIX_COVERAGE.md](../02-architecture/POSIX_COVERAGE.md).

### What you need

```sh
make busybox ports gcc        # the base and the toolchain (GCCDATA)
make git nvim tmux            # DEVDATA: git first, it empties bin/
make strace gdb               # strace 7.3, gdb 16.3 and gdbserver onto DEVDATA
make run-unix                 # boot to a login, every built disk attached
```

`/etc/profile` puts `/opt/dev/bin` (gdb, gdbserver, strace) and
`/opt/gcc/bin` (gcc) in `PATH`. Log in as `burrow` (password `burrow`).

### Job control

ash's job control works on the screen console, in st and over ssh: Ctrl-Z
stops the foreground job, `jobs` lists them, `bg` and `fg` continue one.
A background job that reads the terminal stops (SIGTTIN), and one that
writes stops too after `stty tostop` (SIGTTOU). `ps` shows a stopped
process as `T`.

### strace

```sh
strace ./prog                  # every system call, its arguments and result
strace -f ./prog               # and every thread and child
strace -c ./prog               # a table: calls, errors and time per call
strace -e trace=%file ./prog   # only calls that take a path (or a name, %desc, !write...)
strace -o out.txt ./prog       # into a file, not the terminal
strace -p 42                   # attach to a running process; Ctrl-C detaches
```

The same strace runs on the host. A program that behaves differently on
Burrow is easiest to understand from `strace -f -o burrow.txt prog` there
beside `strace -f -o host.txt prog` on the host: the first line that
differs (an error, a short read, a missing call) is usually the place.
`make strace-smoke` does exactly that for a fixed program, line by line.

### gdb

Build with debug information and without optimisation:

```sh
gcc -g -O0 -pthread -o prog prog.c
gdb ./prog
```

What works, as on Linux: `break`, `run`, `step`, `next`, `finish`, `bt`,
`print`, `info locals`, `watch` (a hardware watchpoint: up to four at a
time, each 1, 2, 4 or 8 bytes), `info threads` and `thread N`, `info
registers` including the AVX registers (`print $ymm0.v8_float`), signals
(a crash stops at the faulting instruction), `attach PID` or `gdb -p PID`,
`detach`, and `gdb -tui` for the source window (in st, or on the console
with `TERM=linux`). gdb reads a program's memory through
`/proc/<pid>/task/<tid>/mem`, so `/proc` must be mounted, as it always is.

A typical hunt (`make debug-demo-smoke` runs this one, `tests/debugdemo`):

```text
(gdb) run                       # it crashes
(gdb) bt                        # where it died: main, writing through st.out
(gdb) print st.out              # $1 = (int *) 0x40: something broke the pointer
(gdb) watch st.out              # who writes it?
(gdb) run                       # again: main sets it, fine
(gdb) continue                  # Thread 3 hit Hardware watchpoint 1: in fill, i = 8
```

Under QEMU's TCG (not KVM, not real hardware) a single step onto a store
that a watchpoint covers never finishes (BUG-0126): set a watchpoint before
`run`, or after the program has moved past the store, rather than at a
breakpoint on the store itself.

`gdb -batch -x script.gdb ./prog` runs a script and quits, which is how
`tests/gdb/*.gdb` run in `make gdb-smoke`.

### From the host: gdbserver

gdbserver runs the program on Burrow and the host's own gdb drives it over
TCP. Forward a port to Burrow's (QEMU's `hostfwd`; `make run-unix` forwards
only ssh, so add one to its `-nic`, as `tests/smoke/gdb-smoke.sh` does:
`hostfwd=tcp:127.0.0.1:1234-:1234`), then:

```sh
# on Burrow
gdbserver :1234 ./prog
# on the host, with the same binary (and its source) at hand
gdb -ex 'target remote 127.0.0.1:1234' ./prog
```

`kill` or `detach` in the host's gdb ends gdbserver. The host's gdb needs
the very binary Burrow runs; build it once (a static musl build runs on
both) and copy it over.

### What is not here

Core dumps, `seccomp`, `perf`, valgrind, gdb's Python scripting and
pretty-printers (gdb was built without Python), `PTRACE_INTERRUPT` of a
tracee in `PTRACE_LISTEN`. To debug Burrow's own kernel, use QEMU's gdb
stub from the host (`make debug`, `scripts/gdbinit`; sections 2 and 3).

### How fast

Every traced call is two stops, each a round trip to the tracer: under
KVM a call under strace costs about 185 us and a single step about 53 us
(`make debug-bench`, budgets in `tests/smoke/debug-budgets.py`), close to
the host's; under QEMU's TCG, ten to twenty times that.
