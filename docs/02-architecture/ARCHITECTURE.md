# Burrow Architecture

> Status: **living document**. Sections marked *(provisional)* are validated by a spike slice before they are relied on. Last reviewed: Wave 3 complete.

This is the map of the whole system. Read it once end-to-end, then come back to the section that matches the wave you are working on.

## 1. The one-paragraph version

Burrow boots through **four layers, each written in the language that suits it best**. Assembly does what only assembly can (the first 512 bytes, CPU mode switches). C does the careful, byte-exact work of loading images and owning the hardware *mechanisms* (page tables, interrupts, context switches). Go runs on top as the actual kernel, owning *policy* (processes, files, drivers, POSIX). The trick that makes Go possible is that the C layer (the **nucleus**) pretends to be a tiny Linux: the stock Go compiler builds the kernel as an ordinary `linux/amd64` program, and every system call the Go runtime makes is answered by the nucleus. Later, user programs built against musl libc speak the very same Linux system-call ABI, so Doom, Lua and friends port with minimal changes.

## 2. Layers

```mermaid
flowchart TB
    subgraph U["Ring 3 - user space (Wave 9+)"]
        direction LR
        doom["DOOM<br/>(doomgeneric + musl)"]
        sh["shell, busybox"]
        lua["Lua, C, C++, Go programs"]
    end
    subgraph K["Ring 0 - Go kernel (policy)"]
        direction LR
        posix["POSIX syscall layer"]
        proc["process manager"]
        vfs["VFS + filesystems"]
        drv["drivers<br/>(uart, ps2, fb, ata)"]
        hal["HAL interfaces"]
    end
    subgraph RT["Go runtime (stock, unmodified)"]
        gort["scheduler, GC, goroutines"]
    end
    subgraph N["Ring 0 - nucleus, C + asm (mechanism)"]
        direction LR
        shim["Linux syscall shim<br/>(for the Go runtime)"]
        sched["threads + scheduler"]
        vm["physical + virtual memory"]
        irq["IDT, exceptions, IRQ to wake-up"]
    end
    subgraph B["Boot chain (runs once)"]
        direction LR
        s1["stage1.asm<br/>512 B MBR"] --> s2["stage2.asm<br/>real to long mode"] --> ldr["loader (C)<br/>loads ELF images"]
    end
    HW[("x86-64 hardware / QEMU")]

    U -- "SYSCALL (Linux ABI)" --> N
    N -- "syscall ring: forwarded to Go" --> posix
    K --> RT
    RT -- "SYSCALL (Linux ABI subset)" --> shim
    drv --> hal
    hal -- "port I/O, MMIO, nu_* calls" --> N
    N --> HW
    B -- "boot_info + images" --> N
```

| Layer | Language | Owns | Never does |
|---|---|---|---|
| stage1 | NASM, 16-bit | load stage2 | anything else (512-byte budget) |
| stage2 | NASM, 16/32/64-bit | A20, memory map, mode switches, verify + start loader | parse ELF, drive hardware beyond BIOS |
| loader | freestanding C | read disk, verify images, load ELF, build first real page tables, fill `boot_info` | stay resident after hand-off |
| nucleus | C + asm | IDT/GDT/TSS, PMM/VMM mechanism, threads, futexes, timers, syscall gate, Linux shim for the Go runtime | file systems, process policy, POSIX semantics |
| Go kernel | Go (+ tiny Go asm) | drivers, VFS, processes, POSIX syscalls, console | interrupt handlers (it receives *wake-ups*, not interrupts) |
| user space | C/C++/Go/Lua + musl | applications | — |

**Why split mechanism (C) from policy (Go)?** Everything that must run with interrupts off, on a fixed stack, without allocating, lives in C. Go's runtime can allocate, grow stacks and pause for GC at almost any function call, which is fine for policy and lethal inside an interrupt handler. This split is the single most important design decision; see [ADR-0003](../03-decisions/ADR-0003-go-runtime-hosting.md).

## 3. Boot sequence

```mermaid
sequenceDiagram
    autonumber
    participant BIOS
    participant S1 as stage1 (0x7C00)
    participant S2 as stage2 (0x7E00)
    participant L as loader (0x10000)
    participant N as nucleus (higher half)
    participant G as Go kernel
    BIOS->>S1: load LBA 0, jump, DL = boot drive
    S1->>S1: segments, stack, COM1 init
    S1->>S2: INT 13h AH=42h reads LBA 2..33
    S2->>S2: A20, E820 map, read manifest (LBA 1)
    S2->>S2: load "loader" entry to 0x10000
    S2->>S2: CPUID long-mode check, fill boot_info
    S2->>S2: protected mode, CRC-check loader
    S2->>S2: identity paging, EFER.LME, long mode
    S2->>L: call 0x10000 with RDI = boot_info
    L->>L: verify boot_info, memory map, manifest, ATA
    L->>L: W4 - read nucleus ELF (CRC), copy segments, page tables, boot_info v2
    L->>N: W4 - load CR3, jump with RDI = physmap + 0x1000
    N->>N: W5 - GDT/TSS/IDT, PMM, VMM, LAPIC timer, threads, futexes, SSE
    N->>G: W6 - load Go ELF, Linux-style stack, enter _rt0_amd64_linux
    G->>N: runtime syscalls (mmap, clone, futex, ...)
    G->>G: W7 - main() - self-tests, driver registry, console
    G->>N: driver goroutine: nu_irq_wait(n) blocks its thread
    N->>G: ISA IRQ n - ISR masks, EOIs, wakes the thread
    G->>N: nu_irq_ack(n) after draining the device
    G->>G: W8 - VFS (initrd, ramfs, devfs, FAT32), framebuffer, ATA in Go
    G->>G: W9+ - processes, init
```

## 4. CPU mode state machine

```mermaid
stateDiagram-v2
    [*] --> Real16: power on / BIOS
    Real16 --> Real16: stage1, stage2 BIOS calls
    Real16 --> Protected32: lgdt + CR0.PE + far jmp
    Protected32 --> Long64: PAE + CR3 + EFER.LME + CR0.PG + far jmp
    Long64 --> Long64: loader, nucleus, Go kernel
    Long64 --> Ring3: iretq / sysretq (Wave 9)
    Ring3 --> Long64: SYSCALL, interrupt, exception
    Real16 --> Halted: any FAIL code
    Protected32 --> Halted: CRC mismatch
    Long64 --> Halted: PANIC
    Halted --> [*]
```

## 5. Component view (static structure)

```mermaid
flowchart LR
    subgraph repo["Repository"]
        boot["boot/<br/>stage1, stage2,<br/>boot_abi.inc"]
        inc["include/burrow/<br/>boot_info.h,<br/>manifest.h"]
        loader["loader/<br/>C modules"]
        nucleus["nucleus/<br/>(W4+)"]
        kernel["kernel/<br/>Go module"]
        tools["tools/mkimage<br/>Go host tool"]
        tests["tests/<br/>unit, smoke,<br/>regression"]
    end
    boot -. "same bytes as" .- inc
    loader --> inc
    nucleus --> inc
    tools -. "same bytes as" .- inc
    tools -- "builds" --> img[("build/disk.img")]
    boot --> img
    loader --> img
    tests -- "boots" --> img
```

The `include/burrow/` headers are **contracts** between components written in different languages. Each contract is mirrored in exactly one other place (`boot/boot_abi.inc` for asm, `tools/mkimage/manifest.go` for Go) and is protected by tests: `_Static_assert` offsets in C, `TestManifestLayoutMatchesC` in Go, and the smoke test end-to-end.

## 6. Interfaces (UML)

### 6.1 C "interfaces" (struct of function pointers)

```mermaid
classDiagram
    class char_sink {
        +putc(ctx, c)
        +ctx
    }
    class block_device {
        +name
        +read(dev, lba, count, buf) int
        +ctx
    }
    class kprintf {
        +kprintf_set_sink(char_sink)
        +kvprintf_to(char_sink, fmt, ap) int
    }
    class serial_16550 {
        +serial_init(base)
        +serial_sink(base) char_sink
    }
    class ata_pio {
        +ata_pio_open(channel, block_device) int
    }
    class test_buffer_sink
    kprintf ..> char_sink : depends on
    serial_16550 ..|> char_sink : provides
    test_buffer_sink ..|> char_sink : provides (host tests)
    ata_pio ..|> block_device : provides
    class image_loader_W4 {
        +load_entry(block_device, manifest_entry)
    }
    image_loader_W4 ..> block_device : depends on
```

### 6.2 Go kernel HAL

```mermaid
classDiagram
    class PortIO {
        <<interface>>
        +In8(port) uint8
        +Out8(port, v)
    }
    class Clock {
        <<interface>>
        +Nanotime() int64
    }
    class IRQLine {
        <<interface>>
        +Wait() error
        +Ack()
    }
    class Ports {
        arch/amd64, tag burrow
    }
    class FakePorts {
        haltest, host tests
    }
    class IRQ {
        arch/amd64, nu_irq_wait
    }
    class UART {
        +Init()
        +WriteByte(c) error
        +Write(p) int, error
    }
    class Logger {
        +Infof(f, args)
        +With(subsystem) Logger
    }
    Ports ..|> PortIO
    FakePorts ..|> PortIO
    IRQ ..|> IRQLine
    UART --> PortIO : uses
    Logger --> UART : io.Writer
```

## 7. Data flows

### 7.1 A Go runtime system call (Wave 6)

```mermaid
sequenceDiagram
    participant GR as Go runtime (ring 0)
    participant GATE as syscall_gate.asm
    participant SHIM as syscall_shim.c
    participant VM as nucleus vm
    GR->>GATE: SYSCALL (RAX=9 mmap, RCX=return RIP)
    GATE->>GATE: RCX inside Go text range, so caller = Go
    GATE->>GATE: switch to per-thread kernel stack
    GATE->>SHIM: nu_syscall_dispatch(frame)
    SHIM->>VM: vm_reserve(hint, len) - PROT_NONE, no RAM used
    VM-->>SHIM: address
    SHIM-->>GATE: RAX = address
    GATE-->>GR: IRETQ (never SYSRET to ring 0)
```

### 7.2 An interrupt becomes a goroutine wake-up (Wave 7)

```mermaid
sequenceDiagram
    participant HW as PS/2 keyboard
    participant ISR as nucleus ISR (IST stack)
    participant T as nucleus thread parked in nu_irq_wait(1)
    participant D as Go keyboard driver goroutine
    participant V as /dev/input/event0
    D->>T: syscall nu_irq_wait(1) - blocks this thread only
    HW->>ISR: IRQ1
    ISR->>ISR: mask IRQ1, send EOI, mark pending
    ISR->>T: make runnable
    T-->>D: Wait() returns
    D->>D: inb(0x60), decode scancode
    D->>V: queue struct input_event
    D->>T: nu_irq_ack(1) - unmask
```

### 7.3 A user system call (Wave 9, full frames since Wave 10)

```mermaid
sequenceDiagram
    participant P as user process (ring 3)
    participant GATE as syscall gate
    participant RING as request queue (nucleus/uthread.c)
    participant GD as Go dispatcher goroutine
    participant H as handler goroutine
    P->>GATE: SYSCALL read(fd, buf, n)
    GATE->>GATE: CR3 is not the kernel's, so caller = user, kernel stack
    GATE->>RING: queue request (tid, nr, args), block the user thread
    RING-->>GD: nu_syscall_wait returns (copies the requests out)
    GD->>H: go handle(req)
    H->>H: VFS read, copyout through the physmap
    H->>GATE: nu_syscall_reply(tid, result)
    H->>H: signal pending? write an rt_sigframe, nu_uthread_regs(set)
    GATE-->>P: IRETQ from the saved trap_frame (a non-canonical RIP becomes a fault first)
```

### 7.4 One DOOM frame (Wave 11)

```mermaid
flowchart LR
    tick["doomgeneric_Tick()"] --> render["render into DG_ScreenBuffer<br/>640x400 XRGB"]
    render --> draw["DG_DrawFrame():<br/>scale + copy"]
    draw --> fbmem[("mmap of /dev/fb0<br/>= linear framebuffer")]
    fbmem --> screen["QEMU display"]
    kbd["PS/2 IRQ1"] --> evdev["Go driver to<br/>/dev/input/event0"]
    evdev --> getkey["DG_GetKey():<br/>read() O_NONBLOCK"]
    getkey --> tick
    clock["LAPIC/PIT time"] --> ticks["clock_gettime:<br/>DG_GetTicksMs"]
    ticks --> tick
```

### 7.5 Many CPUs (Wave 20)

Every CPU the ACPI MADT lists comes online at boot (ADR-0011). The nucleus
copies a trampoline (`nucleus/ap.asm`) to physical 0x8000 and starts each
application processor with INIT and two STARTUP IPIs; the AP climbs from
real mode to long mode, loads its own GDT, TSS and IST stacks, binds
`GS_BASE` to its `struct percpu`, turns on its LAPIC timer and becomes its
own idle thread. From then on, all CPUs schedule from one run queue:

- **Per-CPU state through GS.** `this_cpu()` is one `gs:` load; `trap.asm`
  and `syscall.asm` read the current kernel stack at `gs:0`/`gs:8`. Ring 3
  runs with the user's GS base: every entry from ring 3 and every return to
  it swaps (`swapgs`), and SYSCALL has a user and a kernel entry, which the
  scheduler switches between in LSTAR.
- **One run queue.** `g_sched_lock` guards every thread's state and is held
  across the context switch; the thread switched to releases it. Waking a
  thread sends the wake IPI (0xF0) to an idle CPU that may run it. Lock
  order: an object's lock (futex bucket, IRQ lines, the uthread FIFO), then
  the scheduler's.
- **TLB shootdown.** Each CPU publishes the page-table root it runs on; a
  change to a present entry is flushed on every CPU on that root (all of
  them for the shared upper half) through IPI 0xF1 before the call returns
  and before a freed frame is reused. CPUs spinning on a lock with
  interrupts off answer shootdowns while they spin.
- **Go on every CPU.** The shim's `sched_getaffinity` reports the CPUs
  online, so the Go kernel runs with that many Ps; `kernel/proc` reports
  the same to user programs (`nproc`, `sysconf`, a Go program's
  GOMAXPROCS). Interrupts from devices still arrive on CPU 0 through the
  8259; a driver's goroutine may run anywhere.

```mermaid
flowchart LR
    bsp["CPU 0 (BSP)<br/>timer, 8259 IRQs"] --> rq[("one run queue<br/>g_sched_lock")]
    ap1["CPU 1..n (APs)<br/>own timer, own GDT/TSS"] --> rq
    rq --> th["kernel threads, Go's Ms,<br/>user threads"]
    vm["vm_unmap / vm_protect"] -- "IPI 0xF1, wait" --> ap1
    wake["thread_wake"] -- "IPI 0xF0 to an idle CPU" --> ap1
```

### 7.6 Framebuffer and firmware (Wave 21)

The screen's mode comes from the firmware, as on real hardware, not from
QEMU's Bochs registers. An image asks for a mode with a small `video`
payload (`mkimage -video WxHxB[,pitch]`); stage2's last real-mode step
(`boot/vbe16.inc`) walks the VBE mode list, sets a linear direct-colour
mode, asks for a padded scanline with 4F06 when told to, and records base,
size, pitch, depth and colour fields in boot_info (version 3). The nucleus
checks that descriptor (`nucleus/fbdesc.c`) and clears it if it is wrong;
the Go kernel's display driver maps it write-combining (the PAT's entry 1
is WC on every CPU) and hands `gfx` the geometry and pixel format, and only
an image that asked for nothing (or a mode the BIOS lacks) gets a DISPI mode
instead. `/dev/fb0` reports the mode as it is, `line_length` included, and
maps it into programs write-combining too, so a page never has two memory
types.

```mermaid
flowchart LR
    req["video payload<br/>WxHxB, pitch"] --> s2["stage2: VBE<br/>4F00 4F01 4F02 4F06"]
    s2 --> bi[("boot_info v3<br/>fb_* fields")]
    bi --> chk["nucleus: fbdesc check"]
    chk -- "ok" --> drv["display driver:<br/>map WC, gfx.Format"]
    chk -- "none or refused" --> dispi["DISPI 1024x768x32"]
    dispi --> drv
    drv --> con["console"] & fb0["/dev/fb0: X, Qt, Doom"]
```

Programs must take the geometry from `FBIOGET_VSCREENINFO` and step rows by
`line_length`; `make fb-smoke` boots 1280x1024 with a 5248-byte pitch to
keep that true.

### 7.7 Sound and input (Wave 22)

Two PCI devices arrived together, and QEMU put both on IRQ 11 beside the
e1000, so the wave started with **shared lines**: the nucleus still lets one
thread wait on a line, and in Go that thread is the line's goroutine
(`driver.Lines`), which calls every handler registered there; each reads its
own device's status and says whether the interrupt was its own (an
unclaimed one is counted and logged once).

**Sound** is an AC'97 (`drivers/ac97`): the mixer and the bus master are two
I/O BARs, and playback is a ring of 32 buffer descriptors pointing at DMA
pages. The driver fills buffers ahead of the card and moves the last valid
index forward after the data is written; an interrupt per completed buffer
frees room. `kernel/sound` puts OSS's playback subset over it as
`/dev/dsp`: rates through the codec's variable rate, 16-bit stereo native and
8-bit or mono converted, `write` blocking while the ring is full, one
opener. Doom mixes its effects in a thread and writes them there.

**The pointer** is QEMU's virtio tablet. `kernel/virtio` is the virtio 1.0
PCI transport, pure Go: the capabilities in configuration space, the status
handshake with `VIRTIO_F_VERSION_1` required, split virtqueues in DMA pages
whose indices are read and written as whole aligned words, notification
and the ISR. `drivers/virtioinput` keeps the event queue full of 8-byte
buffers; the device's events are already Linux input events, and
`kernel/evdev` makes them `/dev/input/event2` (`EV_ABS` with `EVIOCGABS`
ranges). Readers of the relative `/dev/input/mice` (TinyX) get the same
packets as moves: the position scaled to the current mode minus the last
one, a session starting at the screen's centre, and moves to an edge
overshot by a screen so a reader that lost packets clamps back in step.

```mermaid
flowchart LR
    irq11["IRQ 11<br/>(8259 line)"] --> lines["driver.Lines<br/>one goroutine per line"]
    lines --> e1000["e1000"] & ac97["ac97: ring of 32<br/>DMA buffers"] & vin["virtioinput:<br/>event queue"]
    ac97 --> dsp["/dev/dsp<br/>(OSS)"] --> doom["Doom, tone"]
    vin --> ev2["/dev/input/event2<br/>EV_ABS"] --> paintqt["paint, Qt (abs)"]
    ev2 --> mice["/dev/input/mice<br/>scaled moves"] --> x["TinyX (xaccel: 1/1)"]
```

The virtio transport is meant for more than input: virtio-blk and
virtio-net would use the same capabilities, negotiation and queues.

### 7.8 /proc and virtio devices (Wave 23)

**/proc** is `kernel/procfs`, an `io/fs.FS` built over a small `Source`
interface that `proc.System` implements: procfs never imports the process
code. Each open takes one snapshot (under `s.mu`, then each `p.mu`, then
the memory's lock, one at a time) and formats it as `proc(5)` says, so
busybox, musl and Go parse it unchanged. Some links read differently for
each process: `self`, and `fd/N`, `exe` and `cwd`, which only the
process's user or root may read. The VFS carries a `Caller` through its
walk for them (`ResolveAs`, `ReadLinkAs`). A descriptor with a path is
reopened by following its link; a pipe's or socket's `fd/N` gives the
caller the same description.

**CPU time** is the nucleus's to count (`nucleus/cputime.c`): at every
switch, every tick and every crossing between ring 3 and the kernel, the
running thread's time goes to user, kernel or (for a CPU's idle thread)
idle. Only the CPU running a thread writes its counters, and they only
grow, so Go reads them with two nucleus calls and no lock. Go keeps the
time of threads that end, fixes a process's at exit and adds it to the
parent that reaps it (`times`, `getrusage`, `wait4`'s `rusage`,
`/proc/stat`). Time Go spends serving a call is not charged to the caller.

**virtio devices** reuse W22's transport: `drivers/virtiopci` opens a
device, `drivers/virtioblk` makes block devices of chained requests
(header, data pages, status) with several in flight, `drivers/virtionet`
keeps a receive queue full and sends from slots. The disks are mounted by
label like the IDE ones, the card is `eth0` like the e1000.
`virtio/virtiotest` plays the device in host tests. **DHCP** takes its
first lease on raw frames before the stack exists, then renews over the
stack's own UDP.

```mermaid
flowchart LR
    subgraph nucleus
        ct["cputime.c<br/>switch, tick, ring crossing"]
    end
    subgraph go["Go kernel"]
        sys["proc.System<br/>(procfs.Source)"] --> pfs["kernel/procfs<br/>/proc"]
        ct -- "nu_thread_times<br/>nu_cpu_times" --> sys
        vpci["drivers/virtiopci"] --> vblk["virtioblk: vda.."] & vnet["virtionet: eth0"]
        vblk --> blk["block.Device<br/>mounted by label"]
        vnet --> dhcp["DHCP (raw frames)"] --> stack["netstack (gVisor)"]
    end
    pfs --> tools["ps, top, free, tty,<br/>df, mount, lsof"]
```

### 7.9 Remote access and the web (Wave 24)

Wave 24 added no kernel layer: it ported programs and fixed what they
found. **TLS** is mbedTLS, a static library on the NETDATA disk
(`/opt/net`) with Mozilla's CA bundle; `curl` and NetSurf use it through
libcurl, busybox `wget` uses its own TLS. **ssh** is dropbear: the server
checks `/etc/shadow` and `authorized_keys`, gives each session a
pseudo-terminal and the user's ids, and runs itself again for each
connection (`execveat`); `dbclient` and `scp` are its client side. The
**browser** is NetSurf's framebuffer front end drawing through libnsfb's
X surface into an X window (MIT-SHM images), fetching with libcurl.

Each port's system calls were taken on the host first (`census-net.sh`,
`census-ssh.sh`, `census-browser.sh`) and checked against `kernel/proc`'s
table (`TestCensus*`). What the ports found: `set_robust_list` and
`execveat` (dropbear), owners for pseudo-terminal slaves (a session's
`chown`), write-back of big files by doublings (`scp`, `wfile`), `mkdir`'s
`EEXIST` before permission (BUG-0031), and directories that only mounts
make, which must be walked (BUG-0030) and read as "not a link" (BUG-0032).

```mermaid
flowchart LR
    host["host: OpenSSH, browser test servers"] -- "hostfwd :22" --> db["dropbear<br/>(/opt/net/bin)"]
    db --> pty["/dev/ptmx, /dev/pts/N<br/>(owner set by chown)"] --> sh["login shell"]
    subgraph burrow["Burrow (user space on the NETDATA disk)"]
        db
        ns["NetSurf<br/>libnsfb X surface"] --> x["Xfbdev (/opt/x11)"]
        ns --> curl["libcurl + mbedTLS<br/>CA bundle"]
        wget["busybox wget<br/>(own TLS)"]
    end
    curl -- "HTTP, HTTPS" --> host
    wget -- "HTTPS" --> host
```

### 7.10 The round trip, measured and shortened (Wave 25)

A user system call is still the request of §7.3; W25 measured it step by
step and shortened what did not need to be there (ADR-0012). The nucleus
stamps one traced request with the TSC at the gate, when Go takes it, when
Go answers, when the thread runs again and on its way out
(`nucleus/lattrace.c`, read through `/dev/lattrace`); `user/lat.c` times
whole round trips on Burrow and on the host's Linux (`make lat-bench`,
`make lat-linux`). Three changes came of it:

- **Clock reads are not calls.** A vDSO (`[vvar]`, a data page the nucleus
  keeps with a sequence count, and `[vdso]`, code from `user/vdso/vdso.c`)
  is mapped into every process and into the Go kernel itself, named by
  `AT_SYSINFO_EHDR`; musl and Go find it on their own.
- **Calls that cannot block are answered on the dispatcher**
  (`kernel/proc/quick.go`), with no goroutine, unless a signal is ready.
- **An answer travels with the next wait** (`nu_syscall_reply_wait`): one
  crossing hands the CPU to the answered thread and blocks the dispatcher.

```mermaid
sequenceDiagram
    participant P as user thread (ring 3)
    participant N as nucleus (gate, queue)
    participant D as Go dispatcher
    participant H as handler goroutine
    P->>N: SYSCALL (stamp: gate)
    N->>D: nu_syscall_wait returns the batch (stamp: taken)
    alt cannot block (getpid, the id getters, sched_yield)
        D->>N: nu_syscall_reply_wait: answer + next wait (stamp: replied)
    else may block (read, write, poll, futex, ...)
        D->>H: go handle(req), Gosched
        H->>N: nu_syscall_reply (stamp: replied)
    end
    N-->>P: thread runs again (stamp: resumed), IRETQ (stamp: out)
    Note over P: clock_gettime, gettimeofday, time, getcpu never trap: the vDSO
```

| On QEMU TCG, four CPUs | W24's end (S01) | W25's end |
|---|---|---|
| `getpid` | 101-155 us | 48-94 us |
| getpid's Go side (taken to replied) | 68-70 us | 23-43 us |
| a clock read | 110-164 us | 0.08-0.14 us |
| the Go kernel's own calls per user call | 5.1 | 0.14 |
| pipe / futex / socketpair ping-pong | 351-437 / 116-211 / 379-602 us | 400-524 / 181-213 / 402-581 us |
| loopback TCP ping-pong | 1933-2713 us | 2168-2840 us |
| `scp` 4 MiB | 1.0-1.1 MB/s | 1.15-1.27 MB/s |
| NetSurf's first page | 3.52 s | 2.71-2.82 s |

What is left is a blocking call's hand-off between goroutines (a pipe
write: 118 us from taken to answered), which answering on the dispatcher
does not fix: the goroutines such a call wakes wait for the dispatcher's P
while it waits in the nucleus (W25-S04; RISKS.md R-09).

### 7.11 Booting from UEFI (Wave 26)

The loader has two front halves and one back half (ADR-0013). Under a BIOS,
stage1 and stage2 find the memory map and a VBE mode, enter long mode and call
`loader/main.c`, which reads the payloads with its own ATA driver. Under UEFI,
the firmware runs `\EFI\BOOT\BOOTX64.EFI` from the GPT disk's EFI system
partition: `loader/efi/` asks the firmware for the same facts and reads the
same payloads from `burrow/` on that partition. Both fill one `struct
boot_info` and call `loader/handoff.c`, which puts the nucleus at 1 MiB, builds
the page tables and jumps. From the nucleus up nothing knows which firmware it
had, except that the RSDP may come in `boot_info` and the nucleus draws its
lines on GOP's screen until the Go kernel starts (BOOT_PROTOCOL.md §8).

```mermaid
sequenceDiagram
    participant F as UEFI firmware (OVMF)
    participant L as loader/efi (BOOTX64.EFI)
    participant H as loader/handoff.c
    participant N as nucleus
    participant G as Go kernel
    F->>L: efi_main(image, system table)
    L->>F: AllocatePages(AllocateAddress): 0x1000-0x2FFF, 0x8000, 1-4 MiB
    L->>F: GetMemoryMap, configuration table (RSDP)
    L->>F: file protocol: burrow/manifest, each payload (CRC checked)
    L->>F: GOP: set the video payload's mode
    L->>H: boot_info v4 filled, the payloads as modules
    H->>H: nucleus segments to 1 MiB, page tables, physmap
    L->>F: GetMemoryMap (into a buffer taken before), ExitBootServices(key)
    L->>N: cli, CR3, jump (RDI = boot_info)
    N->>N: GDT, IDT, frames, VMM, ACPI from rsdp_addr, CPUs
    N->>G: BURROW:NUCLEUS:OK, the screen handed over, the Go kernel mapped
    G->>G: the GPT boot disk: partitions mounted by label (hda2..)
```

The image is GPT: a protective MBR, the tables, the FAT32 boot partition
`BURROWBOOT` at 1 MiB, and for a USB stick the root and data volumes as more
partitions (`make uefi-usb`). The BIOS images are the manifest disks they
always were; every Go image has a UEFI twin from the same payload list.

| On QEMU TCG, four CPUs, medians of three boots (`make boot-bench`) | BIOS (`go.img`) | UEFI (`go-uefi.img`) |
|---|---|---|
| before the first line on COM1 | 0.15 s (SeaBIOS writes nothing there) | 2.2 s |
| the firmware after its first line | - | 1.9 s (OVMF's boot manager) |
| Burrow's front half (to the nucleus) | 14.6 s (25 MB by ATA PIO, 1.75 MB/s) | 3.4 s (the firmware's block I/O, 8 MB/s) |
| the nucleus | 0.42 s | 0.56 s |
| the Go kernel mapped and started | 0.37 s | 1.44 s (BUG-0036: TCG's first stores into frames that held OVMF's code) |
| first line to `BURROW:GO:OK` | 15.4 s | 7.3 s |

### 7.12 A real PC's devices (Wave 27)

Interrupts keep ADR-0005's shape on every route (ADR-0014): the nucleus masks
what must be masked, acknowledges, marks the line pending and wakes the one
goroutine waiting on it. What changed is where a line comes from. ISA lines
0-15 go through the I/O APIC when the MADT names one, by its overrides (on
QEMU the PIT is GSI 2, the PCI lines 5, 9, 10 and 11 level-triggered); only
level lines stay masked until the driver's ack, because an I/O APIC drops an
edge on a masked pin. PCI functions get MSI-X or MSI where they have it, on
lines 16-47, and fall back to their INTx line through `driver.Lines`. The 8259
in virtual wire stays for a machine with no I/O APIC, or kargs `irq=pic`.

```mermaid
flowchart LR
    subgraph dev["Devices"]
        PIT["PIT, keyboard, serial: ISA lines"]
        INTX["e1000, AC'97: INTx"]
        MSIX["virtio, AHCI, NVMe, xHCI: MSI or MSI-X"]
    end
    PIT --> IOAPIC["I/O APIC: the MADT's overrides"]
    INTX --> IOAPIC
    IOAPIC --> LAPIC["local APIC of CPU 0"]
    MSIX -->|"a message write"| LAPIC
    LAPIC --> ISR["nucleus irq.c: mask a level line, EOI, pending, wake"]
    ISR --> G["the line's goroutine: driver.Lines or driver.Serve"]
    G -->|"irq_ack"| ISR
```

The USB stack is two layers. `drivers/xhci` is the host controller: one page
per ring (the command ring, each endpoint's transfer ring, the event ring on
interrupter 0), contexts in DMA pages, root-hub ports reset and enumerated.
It hands each device to `kernel/usb` as a `usb.Device` (control transfers) and
opens `usb.Pipe`s (interrupt and bulk) for the class drivers `usb.Bind`
starts: a HID boot keyboard's reports become scancode set 1 bytes on the PS/2
path, a boot mouse's go to `Env.Mouse`, a mass storage interface (bulk-only
transport, SCSI) becomes a `ub*` block device.

```mermaid
flowchart TB
    X["drivers/xhci: rings, contexts, ports, event ring on MSI-X"] --> D["usb.Device and usb.Pipe"]
    D --> B["usb.Bind: SET_CONFIGURATION, one driver per interface"]
    B --> K["HID keyboard: set 1 scancodes"] --> P["Env.Scancodes, ps2.Decoder, the console, /dev/input/event0"]
    B --> M["HID mouse"] --> E["Env.Mouse: /dev/input/event1, /dev/input/mice"]
    B --> S["mass storage: BOT + SCSI"] --> U["ub* block.Writer, mounted by label"]
```

Every disk, whatever its driver (`hd*` IDE, `sd*` AHCI, `vd*` virtio,
`nvme*n1` NVMe, `ub*` USB), is read for a GPT, a file system on the whole
disk or an MBR (`kernel/block/part`), and each volume is mounted by its
label; the boot disk is the first with Burrow's manifest or an EFI system
partition, whose other partitions come first. A hardware report of what was
found (every PCI function with its driver or none, the USB devices, the disks,
the routes) is written to `/var/log/hw.txt` and printed by `hw`, and on the
screen with kargs `hwreport`, for the tester of a real PC.

| `make disk-bench`: 64 MiB written, then read, on QEMU TCG (one boot each) | write | read |
|---|---|---|
| IDE (`hdb`, PIO) | 2.1 MiB/s | 7.6 MiB/s |
| virtio-blk (`vda`) | 118.5 MiB/s | 124.2 MiB/s |
| AHCI (`sda`) | 100.0 MiB/s | 114.1 MiB/s |
| NVMe (`nvme0n1`) | 137.9 MiB/s | 162.0 MiB/s |

### 7.13 More of a real PC (Wave 28)

W28 filled in what W27's hardware report still called "no driver" on a modern
PC, inside the shapes W27 built. The e1000 driver takes a model table and
drives the 82574L (QEMU's `e1000e`, `q35`'s own card) on MSI; every network
card takes the lowest free `ethN`, so a second card never renames the first.
USB hubs are a class driver in `kernel/usb` that asks the host controller,
through `usb.HubHost`, to address what is on its ports: xHCI writes the route
string, the root port and, for a slow device behind a high-speed hub, that
hub's slot and port as its transaction translator. HD Audio is a second
`sound.Output` behind `/dev/dsp`: codec verbs over the CORB and RIRB, a path
found by searching the codec's widget graph from an output pin to a DAC, and a
ring of pages the controller plays round and round. ACPI still has no
interpreter (ADR-0014): `\_S5` is found in the DSDT or an SSDT, and a restart
tries the FADT's reset register, port 0xCF9, the keyboard controller and a
triple fault, saying each on the screen first.

```mermaid
flowchart TB
    subgraph usb["USB through a hub"]
        X["drivers/xhci: Device as usb.HubHost"] -->|"route string, TT, Hub slot fields"| H["kernel/usb hub.go: power, reset, status changes"]
        H -->|"Attach(port, speed)"| X
        H --> C["usb.Connect: Bind and one line per device (port 5.2.1)"]
    end
    subgraph snd["HD Audio"]
        R["CORB / RIRB: codec verbs"] --> W["widget walk: pin to DAC"]
        W --> S["stream: 32-page BDL ring, LPIB from its start"]
        S --> D["sound.Output: /dev/dsp"]
    end
    subgraph pwr["Restart and power-off"]
        K["reboot(2), PID 1's signals, the console"] --> P["cmd/kernel power: SetPower"]
        P --> N["nu_reset: reset register, 0xCF9, 8042, triple fault"]
        P --> A["poweroff: ACPI S5 from the DSDT or an SSDT"]
    end
```

The M28 run (`make q35-full-smoke`) is one `q35` boot under OVMF with QEMU's
own devices and no PS/2 controller: the stick behind a hub (with the keyboard
and the mouse), an NVMe disk with Doom's WAD, the e1000e with an address from
DHCP, the ICH9's HD Audio recording Doom, a restart through the reset register
into a second boot, and a power-off. Its hardware report names a driver for
every PCI function but the two bridges and the SMBus controller.

### 7.14 Python (Wave 29)

CPython 3.14 is the biggest Linux program Burrow runs, and it needed no
Burrow-specific code: `python3` is built static against musl on the host
(`scripts/python.sh`; every extension module linked in, OpenSSL 3.5.9 behind
`ssl` and `_hashlib`), and it lives with its library on the PYDATA FAT disk
at `/opt/python`. The standard library is one zip file
(`lib/python314.zip`), so an `import` is a read from an open file and not a
walk of thousands of small ones; `ensurepip` and `venv` stay plain
directories, since pip reads its bundled wheel as a file. The work was on the
kernel's side, found two ways. The census (`tests/py/census.py`, under
`strace` on the host) lists every system call the interpreter makes in each
area (files, processes, signals, sockets, TLS), and `TestCensusPython`
checks `kernel/proc` serves each one. CPython's own regression tests then
run on Burrow and on the host with the same build, and are compared case by
case (`tests/py/regrtest-compare.py`): a case that passes on the host must
pass on Burrow or be named, with its reason, in `tests/py/skips.txt`. That
comparison found most of the wave's bugs (BUG-0040 to BUG-0052): writers
that must share a file's contents, record locks, an 8 MiB demand-zero
stack, the nucleus's thread and address-space limits, and more.

```mermaid
flowchart TB
    subgraph host["On the host"]
        B["scripts/python.sh: CPython 3.14, OpenSSL, SQLite, zlib, static for musl"] --> D["PYDATA disk: bin/python3, lib/python314.zip, ssl/cert.pem, share/terminfo"]
        B --> C["census.py under strace: census-python.txt"]
        B --> R["regrtest on the host: the expected results"]
    end
    subgraph burrow["On Burrow"]
        D --> P["python3: a static Linux program in ring 3"]
        P -->|"Linux system calls"| K["kernel/proc: files, fork and exec, signals, sockets, futexes, mmap"]
        K --> V["vfs: FAT /opt/python, ext2 home through block.Cache"]
        K --> N["netstack: TCP, TLS's sockets, AF_NETLINK route dumps"]
        P --> T["regrtest on Burrow: compared case by case with skips.txt"]
    end
    C -. "TestCensusPython" .-> K
    R -. "regrtest-compare.py" .-> T
```

Three things of the system's own came out of it. `block.Cache`
(`kernel/block/cache.go`, BUG-0065) is a write-through cache of small reads
under every ext2 mount: ext2 re-reads its inodes and directory blocks for
each operation, and pip unpacking itself made tens of thousands of reads. The
screen console learnt the `linux` terminfo entry's insert, delete and erase
character, so 3.14's own REPL (`_pyrepl`, which reads terminfo itself, with
no curses) draws on it as it does in `st` and over ssh. And
`multiprocessing`'s default start method, `forkserver`, put fork with
threads running, descriptors over Unix sockets and POSIX semaphores in
`/dev/shm` together on four CPUs. The M29 run (`make python-demo-smoke`) is
one boot of `go-unix.img`: burrow logs in on the ext2 root, uses the REPL,
pip-installs the host's wheel into a venv in the home, and runs a script that
fetches from the host over HTTPS, runs a pool on every CPU and serves the
host a report it checks. `make python-bench` puts its numbers beside the
host's run of the same build.

### 7.15 A native toolchain (Wave 30)

GCC, binutils and GNU make run on Burrow as ordinary static musl programs
from an ext2 disk at `/opt/gcc` (`scripts/gcc.sh`: cross-built on the host
as a cross-native toolchain, `--prefix=/opt/gcc`, musl's sysroot inside), so
the kernel sees a compiler as a storm of `fork`, `execve`, pipes and small
files: `gcc` runs `cc1`, `as` and `collect2`/`ld`, and `make -j` runs many
of those at once on every CPU. Nothing in the nucleus changed; two things in
`kernel/proc` did, both found by make: the temporary signal mask of
`pselect6`, `ppoll` and `epoll_pwait` (`sigtemp.go`, which GNU make's
jobserver waits on, BUG-0069) and Linux's 2 MiB of `execve` arguments
(BUG-0070). Every test is a script run twice with the same toolchain, once
on the host and once on Burrow, and `tests/gcc/compare.py` wants the same
result lines: a wrong answer shows as a difference, not as a hand-written
expectation that might be wrong too. A second CPython (`scripts/python-dyn.sh`,
the PYDYN disk) runs on musl's loader with its modules as shared objects and
a sysconfig naming Burrow's `gcc`, so pip builds C extensions in place. The
M30 run is `make gcc-demo-smoke`; `make gcc-bench` puts compile times beside
the host's.

### 7.16 Node.js (Wave 31)

Node 24 is the first program on Burrow that writes machine code and runs it:
V8's JIT maps pages read-write, fills them and turns them read-execute with
`mprotect`, on any CPU, so W18's areas and W20's TLB shootdown carry it with
no change to the nucleus. It is cross-built on the host with W30's cross GCC
(`scripts/node.sh`) `--partly-static`: libstdc++ inside, musl dynamic through
`/lib/ld-musl-x86_64.so.1`, because a static musl program cannot `dlopen` the
native addons npm builds. It lives on the ext2 NODEDATA disk at `/opt/node`.
The census (`tests/node/census.js` under strace, with and without the JIT)
found only `capget`/`capset` (`kernel/proc/caps.go`) and io_uring, which
answers `ENOSYS` so libuv uses its thread pool. Node's own `test/parallel`
files (`make node-tests`: 2052 of the 2059 that pass on the host, the rest
named in `tests/node/skips.txt`) found the rest: a blocked `epoll_wait`
counting as a terminal reader (BUG-0084), FAT directory lookups
(`fs/fat/dircache.go`, BUG-0085), inotify for `fs.watch`
(`proc/inotify.go`, `inotifywatch.go`), `/dev/stdin` and pipes through
`/proc/self/fd` (BUG-0086), socket permissions, `SO_LINGER` and multicast
options, the layout of the argument strings (BUG-0089), `RLIMIT_FSIZE` and
stat's nanoseconds. npm installs from a static registry on the host
(`tests/smoke/npm-registry.py`), and node-gyp builds a C++ addon with
Burrow's own `g++`, which loads because the ext2 root's
`/etc/ld-musl-x86_64.path` names `/opt/gcc/lib64`. The M31 run is
`make node-demo-smoke`; `make node-bench` puts Node's speed beside the host's.

### 7.17 GTK, Xorg and Qt over xcb (Wave 32)

The desktop's X server is Xorg 21.1 since W32 (`scripts/xorg.sh`), in place of
TinyX: `xf86-video-fbdev` on `/dev/fb0` and `xf86-input-evdev` on the event
devices, named in a static `xorg.conf` (Burrow has no udev), its drivers
loaded with `dlopen` through musl's loader, with XKB and XInput 2, which the
toolkits use. Burrow gave it a one-device `/sys` (`kernel/cmd/kernel/sysfs.go`),
event devices that take writes and an `rt_sigreturn` that is never restarted
(BUG-0095, BUG-0096). GTK 3.24 and its stack (glib, pango, cairo, HarfBuzz,
fontconfig, gdk-pixbuf, atk) and gedit with its libraries and ICU are
cross-built with W30's GCC as shared libraries under `/opt/gtk`, the ext2
GTKDATA disk (`scripts/gtk.sh`): about 260 `.so` files, each found through the
rpath, its caches made on the host, no D-Bus (settings in memory, no
accessibility bridge) and Adwaita's icons as PNGs made at build time (no SVG
loader). W15's static Qt draws in X too since S05 (`-xcb` beside linuxfb,
`QT_QPA_PLATFORM=xcb` from `startx`). The kernel's share was small: an
`inotify` flag glib passes (BUG-0097), `faccessat2`'s `AT_SYMLINK_NOFOLLOW`
(BUG-0100) and `recvmsg`/`sendmsg` past 1 MiB, which Xorg makes for Qt's
images (BUG-0102); the censuses (`TestCensusGtk`, `TestCensusQt` over xcb)
found every call served. dwm is patched to grab its keys before it maps its
bar and never to ungrab a bound key (BUG-0101: the first key Xorg reads
switches the core keyboard and sends a `MappingNotify`). The M32 run is
`make gtk-demo-smoke`: the widget factory, st, qtpad over xcb, NetSurf, gedit
and Doom in one dwm session. `make gtk-bench` puts GTK's start-up beside the
host's: 2.1 s to a window's first frame and 4.2 s to gedit's window under KVM,
eight to ten times the host's, the shared libraries read from ext2 at every
start (PIT-127); a redraw is under twice the host's.

### 7.18 A file cache (Wave 33)

Since W33 a file's pages are read from the disk once. `kernel/pagecache` keeps
4 KiB pages of ext2 and FAT files in frames from `nu_page_alloc`, named by
volume and inode, filled in runs with a read-ahead window that grows while a
file is read in order, in a least-recently-used list; a generation taken at
open must still match when a fill ends, and a change drops a file's pages, so
nothing stale is kept and reads take no lock against writes (memfs, devfs's
`/dev/shm` and the initrd's tarfs are in memory already and stay out). A
private file mapping or a program's segment maps the cache's own frame, pinned
and always copy-on-write (`proc/cachemap.go`, MEMORY_MAP.md's fifth kind of
page), so every process that maps `libgtk-3.so` shares its frames. ext2 files
are written in place (`fs/ext2/blockfile.go`): an open file keeps only its
changed pages (`proc/wblocks.go`) and writes them back in runs at 8 MiB, at
`fsync` and `sync`, at the last close and from the syncer every 5 s; FAT and
memfs keep whole files. The cache takes the free memory above a low mark
(`cmd/kernel/pagecache.go`: RAM/8, or the nucleus's reserve plus 64 MiB for
the Go heap) and gives it back: a program's page that finds no frame takes the
cache's oldest pages first, so the out-of-memory killer comes only once the
cache is empty, and a watcher trims it every 250 ms for the Go heap, which
cannot ask. `/proc/meminfo` shows `Cached`, `Mapped` and the kernel's own
memory as `Slab`; `/proc/sys/vm/drop_caches` empties it for cold runs. The M33
run is `make cache-demo-smoke`: node, python3 and gedit started cold and warm,
a 1 GiB file written and read back with the kernel holding no second copy, and
memtest taking 1200 MiB beside the full cache. Under KVM a warm GTK window's
first frame is 374 ms and gedit's window 817 ms, 1.2 times the host's each
(W32: 2.1 s and 4.2 s); Node starts in 189 ms and python3 in 105 ms;
busybox's build on Burrow takes half its W32 time.

### 7.19 Developer tools (Wave 34)

W34 added no subsystem; it is ports on one more disk and the system calls
they found missing. The `DEVDATA` ext2 disk, mounted at `/opt/dev` and first
in a login's `PATH` (`/etc/profile`), holds git (static, HTTPS through the net
ports' libcurl over mbedTLS with its own CA bundle in `dev.env`), Neovim (on
musl's loader, so it can `dlopen` its tree-sitter parsers), tmux and less over
a static ncurses with terminfo entries in `/opt/dev/share/terminfo`, fzf
(Go) and ripgrep and fd (Rust, cross-built on the host for
`x86_64-unknown-linux-musl`). Geany shares the GTK stack on `GTKDATA` and
builds with `GCCDATA`'s gcc and make. git's ssh goes through NETDATA's
`dbclient` (`GIT_SSH`).

What the ports asked of the kernel and the console:
- the screen console became a `TERM=linux` terminal for the boot's logins:
  it answers device status and attribute queries through a reply hook
  (`gfx.Console.SetReply`), swallows DCS strings (BUG-0113), draws into a
  copy of its area and flushes changed rows (BUG-0112), and the serial line
  is a queue written by a goroutine of its own (`drivers/uart/queue.go`,
  PIT-141), so a program's console write no longer waits for COM1;
- `/proc/<pid>/maps` names file mappings (BUG-0115: Geany finds its data
  from where `libgeany` is mapped);
- `waitid(P_PIDFD)` and `clone`'s `CLONE_PIDFD` (BUG-0116: GLib 2.90's child
  watch, and Qt's forkfd once the first was served);
- a process that called `setsid` has no controlling terminal at all, so it
  reads any terminal without the background check (`Process.noCtty`,
  BUG-0117: tmux's server reads its clients' terminals, passed over a Unix
  socket with `SCM_RIGHTS`);
- `restart_syscall` answers `-EINTR` (git's census).

Each port was censused on the host under strace first (`TestCensusGit`,
`TestCensusNvim`, `TestCensusGtk` with Geany, `TestCensusTmux`); git's own
`t/` files (4871 cases) pass on Burrow as on the host (`make git-tests`).
The M34 run is `make dev-demo-smoke`: burrow clones a project from the host
over HTTPS, edits it in Neovim on the console and in Geany under dwm, builds
and runs it with gcc, commits and pushes it over ssh, and the host's git and
gcc check what arrived. [DEVELOPING.md](../06-guides/DEVELOPING.md) is the
guide.

### 7.20 Debugging (Wave 35)

W35 made Burrow's processes stoppable and traceable as Linux's are, and put
strace and gdb on the `DEVDATA` disk. Every piece is policy in the Go
kernel but two nucleus mechanisms.

- **Stops** (`kernel/proc/stop.go`): a stopped thread holds its unanswered
  request in a goroutine of its own, never the dispatcher, until `SIGCONT`
  or its end; a call a stop interrupted runs again. Job control (`wait4`'s
  WUNTRACED and WCONTINUED, SIGCHLD's CLD_STOPPED and CLD_CONTINUED,
  SIGTTIN and SIGTTOU) sits on it.
- **ptrace** (`ptrace.go`, `ptracestop.go`, `ptracewait.go`): a traced
  thread stops for its tracer the same way, before a signal is delivered,
  at a system call's entry and exit (`ptracesys.go`: every call of a traced
  process goes through `tracedCall`), after a single step, at the fork,
  clone, exec and exit events (`ptraceevent.go`). The tracer reads and
  writes the stop's registers (`ptraceregs.go`) and the tracee's memory
  (`ptracemem.go`: POKE copies a shared page first; `/proc/<pid>/mem` and
  each thread's `task/<tid>/mem`).
- **The nucleus** gives a thread created from a register image the flag
  to post an interrupt request before its first instruction
  (`UREGS_START_HELD`: a followed fork child stops for its tracer first),
  passes TF through to `#DB`, and since W35-S06 keeps DR0-DR3 and DR7 per
  thread (`nu_uthread_debugregs`; `debugregs.c` loads them at a switch and
  at each return to ring 3, only when the thread or the CPU's last one has
  any armed: BUG-0125), so gdb's watchpoints are hardware ones.

```mermaid
sequenceDiagram
    participant T as tracee thread (ring 3)
    participant N as nucleus
    participant G as Go: tracedCall
    participant R as tracer (strace, gdb)
    T->>N: SYSCALL
    N->>G: request {tid, nr, args}
    G->>G: entry stop: the request held
    R->>G: wait4 sees SIGTRAP|0x80, PTRACE_GETREGS
    R->>G: PTRACE_SYSCALL
    G->>G: the call runs, then the exit stop
    R->>G: PTRACE_SYSCALL
    G->>N: reply
    N->>T: SYSRET
```

What the debuggers needed beyond `ptrace` itself: `personality` (gdb's
address-randomisation switch, W35-S05), `/proc/<tid>/` for every thread
(BUG-0124), and SIGCHLD's `si_uid` (BUG-0122, strace's first boot).
strace's 74 traced lines of a fixed program match the host's
(`make strace-smoke`); gdb's 65 lines of three scripts do (`make
gdb-smoke`), and the host's own gdb works through gdbserver. The M35 run is
`make debug-demo-smoke`: a threaded program crashes, gdb's backtrace shows
where and a hardware watchpoint shows which thread broke it, Neovim fixes
it, `strace -f` follows its threads and `strace -c` counts its calls as on
the host. [DEBUGGING.md](../06-guides/DEBUGGING.md) is the guide.

### 7.21 Bare metal and speed (Wave 36)

W36 made a page fault cheap and gave the E73s their network. A ring-3 page
fault was a request like a system call: queued by the nucleus, handed to a
goroutine, answered after `nu_page_alloc` and `nu_as_map`, about 55 us a
page on a real PC (BUG-0104). It still is a request; what changed is how
much one answers.

- **Measured first** (`user/faultbench`, `make fault-bench`): fresh pages,
  reused ones and copy-on-write breaks, on the host's Linux and on Burrow,
  and `/dev/lattrace`'s stamps of a fault's steps (`UREQ_FAULT | 14`).
- **Answered on the dispatcher** (`kernel/proc/quickfault.go`): a
  not-present fault in a plain anonymous area, and a copy-on-write break,
  is answered without a goroutine when the process's `Mem` lock is free at
  once (`TryLock`), its answer sent with the next wait as `quick.go`'s are.
- **In windows** (`anonaround.go`, `cowaround.go`): a fault beside a page
  the process already has fills or breaks up to 16 pages with one
  `MapBatch`, away from that neighbour; a lone touch still costs one page.

Under KVM on four CPUs a first write is 2.0 us a page and a copy-on-write
break 2.7 (the host's Linux 2.5 and 3.3); fork and exit themselves are
still about three times the host's (BUG-0105), so a pool started by fork is
4.5 times the host's and one started by forkserver 1.8.

The Realtek RTL8111/8168 and RTL8169 (`kernel/drivers/r8169`) are the
first driver with no emulator behind it: QEMU has no model, so a fake card
(`fake_test.go`) is its test, and the hardware says which way it works
(the PHY found by its identifier over PHYAR or the OCP window, not a table
of chip versions). The all-programs stick boots with kargs `net=dhcp`
because the network starts before the root is mounted. On the E73 it took
a DHCP lease from a home router and answered pings in under 1 ms on its
first run (2026-11-27).

The demos on the Athlon also showed the scheduler placing two busy
threads on one core's two hyperthreads while the other core idled
(BUG-0127). Each CPU now knows its core (`nucleus/smt.c`, from CPUID):
a kick goes to an idle core first, and a busy CPU whose hyperthread
sibling is busy hands its thread to an idle core at a tick.

### 7.22 Audit (Wave 37)

W37 gave Burrow a security record of its own (ADR-0015; `docs/06-guides/AUDIT.md`). Everything but shipping lives in the Go kernel, because every ring-3 call already passes one place there, `Thread.syscall`.

- **Randomness first** (`kernel/random`): ChaCha20 with fast key erasure, seeded from RDSEED or RDRAND plus TSC jitter and reseeded every minute. The nucleus answers the Go kernel's `getrandom` from its own ChaCha20 (`nucleus/chacha.c`). The store's keys and seals come from it.
- **Records** (`kernel/audit`): one hook in `Thread.syscall`. With no rule it is an atomic load. Otherwise it is a bit per call number before the call and the rules after it. The subject comes from the process (ids, login uid, session, comm, exe, tty) and what the call named from its arguments (paths resolved for path rules, socket addresses, argv). Records are JSON lines with sorted keys, held in a ring with a cursor per reader.
- **Rules** in auditctl's own words, parsed and listed by the kernel (`rule.go`, `match.go`). What it cannot honour is refused with a reason. `-e 2` locks the rules until a restart. `always,deny` rules refuse a call before it runs. `/etc/audit/audit.rules` loads at boot (`cmd/kernel/auditrules.go`).
- **User records**: login, su, passwd and dropbear write `user TYPE key=value` lines to `/dev/audit`, and the kernel adds the writer's subject (`audit.SubjectWriter`).
- **The store** (`store.go`, `chain.go`, `seal.go`): one more ring reader writes `/var/log/audit/audit.log` on the ext2 root.
  - ext2's `APPEND_FL` keeps the file append-only for root too.
  - Every line carries its place, the line before's mac, and its own HMAC-SHA-256 under a key that moves forward every 256 lines.
  - The first key is sealed for the verifier's X25519 key.
  - `audit=halt|block|fail-open` says what a full disk does.
  - `auditverify` names the first bad line.
- **Shipping** (`user/go/root/auditshipd`): the chained lines go as RFC 5424 over RFC 5425 TLS, with a cursor by mac, the window resent on a new connection, and anchors, so the collector holds what root on Burrow cannot take back.

`make audit-demo-smoke` (M37) does PCI DSS 10.2.1.1-7 and the STIG's items in one boot, restarts, and ships the log. The host finds each item's record in a verified, sealed copy, and a tampered copy is named at its line. `make audit-bench` measures the cost in one boot of `user/lat`. Under KVM, getpid takes 8.5 us with no rule, 8.0 with audit off and 8.7 with the STIG's rules loaded (getpid is in none of them). A recorded getpid costs 14 us more.

### 7.23 Sandboxing (Wave 38)

W38 split root and let a process give up what it does not need (ADR-0016; `docs/06-guides/SANDBOXING.md`). The mechanism is Linux's ABIs, and OpenBSD's calls are front ends over it. All of it is policy in the Go kernel. The nucleus gained nothing.

- **Capabilities** (`kernel/proc/capability.go`): Linux's five sets, securebits and `no_new_privs` live on `Cred`. Every check root used to pass asks `capable(cap)` for the capability Linux asks for there. `execve` transforms the sets as Linux does, without file capabilities.
- **seccomp** (`kernel/seccomp`, pure: the checker, an interpreter, a chain with Linux's allow cache): the filter is asked at the top of `Thread.syscall`, on both of the dispatcher's paths (`quickAllowed`), before W37's deny rules. `user/go/seccomp` compiles Docker's JSON profiles for `scload`.
- **Landlock** (`kernel/landlock`, pure: ABI 6): the domain lives on `Cred`. It is asked with the walk's resolved path after the permission bits, and on TCP bind and connect, signals and abstract sockets (`landlockcheck.go`).
- **pledge and unveil** (`kernel/pledge`; calls 0x4010 and 0x4011): promises become a seccomp program kept on the process and checked first. unveil is a Landlock domain of its own that `execve` drops.
- **ASLR and W^X for programs** (`layout.go`, `wx.go`): a `Layout` is drawn per `execve`, and writable-and-executable mappings are refused unless the program carries `.note.burrow.wxneeded`.
- **svc** (`user/go/root/svc`): a supervisor program on every ext2 root, started by the kernel with kargs `svc` (`cmd/kernel/svcboot.go`). A short-lived `svc -launch` applies each service's sandbox in Linux's order before `execve`. `PR_SET_PDEATHSIG` ties the services to svc.

Refusals are records: `seccomp`, `landlock`, `pledge` and `wx`, plus `syscall` records for the permission bits or a missing capability when a rule asks.

`make sandbox-demo-smoke` (M38) boots svc with syslogd, httpd, dropbear and auditshipd, each sandboxed:

- a compromised CGI is refused at every step;
- root over ssh cannot set the clock;
- `scload` runs busybox under Docker's profile;
- the host finds each refusal's record in the copy auditshipd shipped.

`make sandbox-bench` measures `lat` plain, under Docker's profile, in a Landlock domain and without ASLR, in one boot. Under KVM, getpid takes 7.5-7.9 us plain, 7.6-8.6 under Docker's profile (Linux's allow cache answers it with one bit test), and 7.8-8.7 in a Landlock domain. Without ASLR it takes 7.7-8.5, within the 16% that runs of one boot differ.

### 7.24 Jails, namespaces and cgroups (Wave 39)

W39 let services on one Burrow stop seeing each other (ADR-0017; `docs/06-guides/JAILS.md`). A process's `Jail` (`kernel/proc/jail.go`) points to its parts: a mount view, UTS names, IPC objects, a pid space and one for its children, a cgroup root and a network stack. Linux's interfaces are views onto it: `unshare`, `setns` and `clone`'s and `clone3`'s `CLONE_NEW*` copy the jail with the named parts new or joined. Root makes jails; there are no user namespaces.

- **Mounts** (`kernel/vfs/mounts.go`, `views.go`; `proc/mountcalls.go`, `chroot.go`): `mount(2)`, `umount2(2)`, binds, remounts, `MNT_DETACH`, `chroot` and `pivot_root`, every mount private. A view is a copy of the mount table; `vfs.Sync` walks every live view.
- **Pids** (`proc/pidns.go`, `procview.go`): the kernel keeps global numbers, and every pid that crosses a boundary is translated (`out`, `in`, `lookPID`). A namespace's init adopts its orphans, and its death kills the namespace. A proc mount shows its mounter's namespace.
- **cgroup v2** (`kernel/cgroup`, pure; `proc/cgcharge.go`, `cgfiles.go`): `pids` charged at fork and thread start, `memory` charged by a wrapper of the nucleus wherever a process gets frames, the out-of-memory kill chosen inside the group. The **cpu** controller is the one part in the nucleus: `nucleus/cgsched.c` (pure) gives groups weighted virtual run time and quotas for `sched_pick.c`, set through `nu_cgroup_*` 0x1033-0x1036 (`proc/cgcpu.go`); only user threads are in groups.
- **Networks** (`proc/netns.go`; `netstack/veth.go`, `bridge.go`, `nat.go`): a gVisor stack per namespace with `lo` alone, veth pairs and a learning bridge made through rtnetlink, masquerade and port forwards on gVisor's iptables through Burrow's call 0x4012.
- **The jail tool** (`user/go/root/jail`): `jail run|list|exec|stop` makes a cgroup under `/sys/fs/cgroup/jails`, every namespace, a `pivot_root`, a veth end on `bridge0`, and drops `CAP_SYS_ADMIN` and five more from the jail's bounding set. svc's `jail` key runs a service in one.

Audit records of a jailed process name its jail (`subj.jail`, the group below `/jails`).

`make jail-demo-smoke` (M39) boots svc with two jails, `web` (busybox `httpd`, 64 MiB, 32 tasks, a published port) and `work` (a quarter of a CPU, 32 tasks):

- the host and `work` reach `web`;
- `work`'s spinner is held to its quarter, and its fork bomb stops at `pids.max` while `web` answers;
- a memory hog in `web` is killed alone;
- `user/jailescape` is refused at each of nine steps from `work`, each refusal recorded with `subj.jail` "work";
- svc runs `web` again after its pid 1 is killed.

`make jail-bench` runs `lat` outside and inside a jail in one boot. Under KVM getpid takes 8.7 us outside and 8.3 inside, the ping-pongs differ within noise, and a `jail run` of `true` takes 0.1 s.

### 7.25 Games and emulators (Wave 40)

W40 ran SDL2 programs, two games and four emulators on Burrow (ADR-0018; `docs/06-guides/GAMES.md`). They sit on Linux's interfaces, which the kernel already served or W40 added; the only Burrow-specific piece is one SDL video driver.

- **SDL2** (`scripts/sdl.sh`; EMUDATA at `/opt/emu`): X11 through Xorg, OSS's `/dev/dsp`; on the console `burrowfb` (`user/emu/sdl/SDL_burrowfb.c`) draws into `/dev/fb0` in rows and reads keys and mice from the event devices without udev.
- **Pads** (`kernel/evdev/pad.go`, `joydev.go`, `uinput.go`; `cmd/kernel/inputs.go`; `kernel/usb/report.go`, `padmap.go`): event devices made and removed at run time, `/dev/input/jsN`, `/dev/uinput`; USB HID pads by their report descriptors; IN_CREATE/IN_DELETE for SDL's hot-plug.
- **OpenGL** (`scripts/mesa.sh`): Mesa's llvmpipe and softpipe behind GLX over Xlib, LLVM static (since W61 through DRI, with graphics cards' drivers beside them).
- **The ports**: Chocolate Doom and OpenTyrian (`sdl-games.sh`), DOSBox Staging (`dosbox.sh`), ScummVM (`scummvm.sh`), Amiberry on AROS (`amiberry.sh`), 86Box (`86box.sh`), each with a launcher that keeps its state under `/tmp`. Their recompilers keep W^X: patched to map code writable, then executable, or exempted one program at a time by `.note.burrow.wxneeded`.
- **Kernel additions** for them: `mmap`'s address hints, `MAP_FIXED_NOREPLACE` and `MAP_32BIT` (`proc/mmaphint.go`), `sched_setscheduler`/`sched_setparam` (`proc/schedpolicy.go`), and the devices' groups: devfs gives `/dev/fb0` to `video` (44) and `/dev/input/*` and `/dev/uinput` to `input` (97), mode 0660 (`fs/devfs/groups.go`; `mkroot.py`'s `/etc/group`, `--player`).
- **The user's own firmware** (`USER_ROMS`, `make user-roms`, `make pc-roms`): 86Box's ROM set, IBM's VGA BIOS, Kickstarts and disk images become the USERROMS disk at `/opt/roms` (`cmd/kernel/disks.go`), never shipped; the smokes that need it skip without it.

`make emu-demo-smoke` (M40) logs burrow in on a fresh ext2 root, has root put it in `video` and `input`, and plays from one dwm session: Chocolate Doom's E1M1 with its music, DOSBox Staging with a uinput pad in its game port, Beneath a Steel Sky's first room, AROS's Workbench on Amiberry's JIT, glxgears; then Chocolate Doom by a pad and DOSBox Staging on the console. With the user's ROMs a second boot plays 86Box's Xi 8088 in dwm. `make emu-bench` holds Chocolate Doom's timedemo, glxgears and DOSBox Staging's `spin.com` to a share of the host's (under KVM on four CPUs: the timedemo 303 fps in X and 783 on the console against the host's 1051, glxgears 190 against 670, DOSBox 35% of the host's).

### 7.26 OCI containers and podman (Wave 41)

W41 runs real podman on Burrow (ADR-0019; `docs/06-guides/CONTAINERS.md`): images pulled from a registry, unpacked into a kernel overlay, started by Burrow's own OCI runtime, networked by netavark through the kernel's nftables, as root or as a user. The programs are Linux's, unchanged; the kernel serves the interfaces they expect, and the runtime is Burrow's.

- **The programs** (`scripts/podman.sh`; PODDATA at `/opt/pod`): podman 6.2, conmon, netavark and aardvark-dns, catatonit, passt/pasta, `nft`, all static; `user/pod/etc/containers` (cgroupfs, netavark's nftables driver, `burrow-oci`, a container's name as its hostname).
- **The runtime** (`user/go/root/burrow-oci`): runc's commands and flags; the pure `spec` package turns `config.json` into clone flags, mount steps, cgroup files and capability masks; the init builds the container on one locked thread and becomes its process, writing `pids.max` just before `execve`. The runtime spec's validation programs pin it (`make oci-smoke`).
- **Files**: extended attributes on ext2 and memfs (`fsattr.Xattrer`), overlayfs (`kernel/fs/overlay`, pure: copy-up, whiteouts, opaque directories), device nodes, mount propagation (`kernel/vfs/propagate.go`, `spread.go`).
- **Network**: nftables over gVisor's own engine (`kernel/nfnl`, `NETLINK_NETFILTER`), a namespace bound onto a path, a thread's own network namespace, rtnetlink's links, kinds and peers, `/dev/net/tun` for pasta, `/proc/sys/net` per namespace.
- **Users**: user namespaces (`kernel/proc/userns.go`, `idmap.go`: ids kept as the kernel's and named at the crossings, Linux's capability rules), `newuidmap`/`newgidmap`, delegated cgroups (`kernel/cgroup/owner.go`), busybox `login` making `/run/user/<uid>` and `user.slice/user-<uid>.slice`, `/run` a tmpfs, `clone`'s `CLONE_VM`/`CLONE_FILES`/`CLONE_VFORK` shared.
- **Records**: a process with a UTS and a cgroup namespace of its own is in a container, named by its hostname, in audit's `subj.jail` (`kernel/proc/audit.go`).

`make pod-demo-smoke` (M41) boots go-svc.img on a fresh ext2 root with PODDATA: root pulls alpine, busybox and Python's image, runs a Python web server on a network of its own that the host fetches through a published port and a client finds by name, then `ps`, `logs`, `stop`, `rm`; svc runs a container as a service, fetched by the host and stopped; burrow logs in and does the same rootless through pasta and rootlessport; `pod-demo-check.py` wants every container's processes recorded under its name in the verified audit log, root's as uid 0 and burrow's as uid 1000. `make pod-bench` compares a run of `podman run --rm alpine true` with the host's podman (runc, rootless, cgroups disabled), a call inside a container with one outside, the overlay with ext2 and a published port's round trip with a plain one (under KVM on four CPUs: a run 1.45 s against the host's 1.72 s, getpid 16.3 us in a container against 13.4 outside, the ping-pongs within their noise, 64 MiB written through the overlay in 0.94 s against ext2's 1.01 since BUG-0146 writes a container's files in place, a published round trip 11.4 ms against 8.8). The slowest part is the disk: on IDE a pull of alpine took 171 s, on virtio-blk 17 s (BUG-0066).

### 7.27 USB tethering (Wave 42)

W42 puts a PC with no network cable online through a phone on USB, and lists its disks as Linux does.

- **Cards** (`kernel/usb`): `usb.Choose` reads every configuration and picks one as Linux does; `usbnet.go`'s `Card` is a `netdev.Device` over a framing: CDC-ECM (`cdcecm.go`), RNDIS (`kernel/usb/rndis`, pure; `usbrndis.go`), CDC-NCM (`kernel/usb/ncm`, pure; `usbncm.go`). A goroutine reads the IN pipe and one sends from a queue; the xHCI keeps 8 receive transfers queued and 8 sends in flight (`drivers/xhci/readahead.go`, `writebehind.go`, `usb.ReadAhead`/`WriteBehind`; BUG-0148).
- **The stack while running** (`kernel/netstack/cards.go`, `routes.go`; `cmd/kernel/netcards.go`): cards join and leave the live gVisor stack, each with its own lease; a card with no link has no routes; metrics 100 wired, 200 USB; `/etc/resolv.conf` follows the routing card (again once the root is mounted, BUG-0149); rtnetlink's groups tell `netmon` and others.
- **Hot-plug**: a pulled card's pipes fail, it ends once and unregisters; a re-plugged one is a new card with the lowest free name.
- **Disks as Linux lists them** (`kernel/sysblock`, pure; `cmd/kernel/sysblock.go`): `/sys/block` from a snapshot rebuilt on `block.Watch`, read-only block nodes in `/dev` with Linux's numbers (`block/numbers.go`), `/proc/partitions`, mounts named by their disk; util-linux's lsblk, blkid and findmnt on DEVDATA.

`make tether-demo-smoke` (M42 in QEMU) boots the all-programs stick on q35 from usb-storage with the e1000e's link cut and usb-net in RNDIS mode behind a hub: HTTPS, `git clone`, `pip`, `npm`, `dbclient`, the card pulled and plugged in again and `git fetch`, the cable back taking the route. `make tether-bench`: usb-net 7.2 MB/s down and 7.0 up under KVM, the e1000e 20 and 6.5. The real proof is an E73 with an Android phone (REAL_HARDWARE.md).

### 7.28 Go on Burrow (Wave 43)

W43 puts the official Go 1.27.3 release on Burrow and has Burrow build itself.

- **The toolchain** (`scripts/go-toolchain.sh`): the release's tarball, pinned, unpacked onto the ext2 `GODATA` disk at `/opt/go`; every tool is static. `user/go-env/go.env` is `$GOROOT/go.env`: `GOTOOLCHAIN=local`, no telemetry, `GOPROXY=off` unless a test names one, caches under the home.
- **`flock` kept** (`kernel/proc/flock.go`): Linux's rules, by open file description, keyed by device and inode, apart from record locks; Go's build and module caches lock with it, and two builds share one cache.
- **Byte for byte** (`scripts/kernel-build-flags.sh`, sourced by the Makefile and the tests): the same flags on the host and on Burrow, with `-trimpath` and `-buildvcs=false`, so the kernel and every Go user program Burrow builds have the host's sha256. Any difference would be Burrow's bug: a short read, a listing out of order, a time or random number reaching the output.
- **Tests and modules**: the kernel's own `go test` runs on Burrow against the host's results (`tests/go/test-compare.py`, `skips.txt`: only `fs/ext2`, which needs e2fsprogs); modules come from a pinned proxy tree on the host (`scripts/go-modules.sh`, `tests/smoke/go-proxy.py`).
- **cgo** with Burrow's gcc (W30's GCCDATA): go's linker, external, static; output compared with the host's cross GCC.

`make go-demo-smoke` (M43) builds the kernel and the Go user programs on Burrow, runs ten packages' tests, a module from the proxy and the cgo program, copies the kernel out, and boots it: its `uname -v` names the same commit. `make go-bench`: under KVM the kernel builds in 62 s cold (2.1 times the host's on 16 CPUs) and 9 s warm.

### 7.29 Runtime groundwork (Wave 44)

W44 does the kernel work the managed runtimes and Rust need before any of them is ported (Java W45, then bash and a GNU userland W46, .NET and Rust pencilled in, now W48 and W50 after W47's ext2 speed, with W49 RDP between), and proves each piece with a small C program that runs on the host's Linux first.

- **Faults as Linux reports them** (`kernel/proc/faultinfo.go`): each vector's signal, `si_code` and `si_addr`, and the frame's `err`, `trapno` and `cr2`; a handler moves RIP and changes registers and `rt_sigreturn` takes them; SIGBUS past a file mapping's end. HotSpot's implicit null checks and safepoint polls and CoreCLR's managed exceptions are built on this.
- **Censuses** (`scripts/runtimes.sh`, `make runtimes-census`): Temurin JDK 25, the .NET 10 SDK and Rust stable, all for musl, under the host's strace; every call is served or named with the wave that serves it.
- **Memory** (`membarrier.go` over the nucleus's empty shootdown `nu_as_barrier`, `madvise.go`, `rangewalk.go`): a real process-wide barrier, Linux's `madvise`, reservations of hundreds of GiB that cost what is mapped.
- **The system** (`getcpu.go`, `kernel/syscpu`, `/proc/net/if_inet6`): the CPUs, caches and nodes in `/sys/devices/system` as runtimes size their heaps and pools from them.
- **Core dumps** (`coredump.go`, `corefile.go`, `corememory.go`, `corepattern.go`): an ELF core with Linux's notes while the other threads are held unanswered, `core_pattern`, `coredump_filter`, `RLIMIT_CORE` at Linux's 0.

`user/rtpatterns`, `rtmemory` and `rtsystem` print the host's lines in `make ports-smoke`. `make runtime-groundwork-smoke` (M44) runs the first two on the ext2 root (where BUG-0152 showed: a mapping now holds a written file's contents), then a JDK trimmed to `java.base` by its own jlink (`scripts/javamin.sh`, the ext2 `JAVAMIN` disk at `/opt/java`, bin/java exempt from W^X for the code cache) says its version with class-data sharing and runs Hello with the JIT and `-Xint` with the host's output; `Hoard` runs out of heap under `-XX:+CrashOnOutOfMemoryError`, HotSpot writes `hs_err` and aborts, and gdb on Burrow opens the JVM's core.

### 7.30 Java (Wave 45)

W45 runs the whole of Temurin's JDK 25 for musl, unchanged but for one library, from the ext2 `JAVADATA` disk at `/opt/java`, and uses OpenJDK's own tests as a test of the kernel.

- **The disk** (`scripts/java.sh`, `make java`): the JDK as shipped, its 29 launchers exempt from W^X by PaX's `user.pax.flags` attribute holding `m` (`kernel/proc/paxflags.go`, `scripts/paxmark.sh`), so the bytes jlink checks are untouched; Maven 3.9 when `make maven-repo` has fetched it; `java.env` (`JAVA_HOME`, `_JAVA_AWT_WM_NONREPARENTING=1`).
- **OpenJDK's tests** (`tests/java/jtreg-list.txt`, `run-jtreg.sh`, `compare.py`, `skips.txt`): about 4,700 tests from `java/lang`, `java/util/concurrent`, `java/nio`, `java/io`, `java/net`, the HTTP server, headless `java/awt` and `javax/swing`, and HotSpot's runtime, collector and serviceability tests, run on the host (`make java-host-tests`) and on Burrow (`make java-tests`, by part); every host pass passes on Burrow or is named. They found most of the wave's kernel changes: 4,096 nucleus threads (BUG-0156), big ext2 directories indexed in memory (BUG-0163), an open removed file kept until its last close (BUG-0169), whole reads and writes past 1 MiB (BUG-0154, BUG-0167), multicast membership and Linux's interface ioctls (BUG-0166), and smaller ones in BUGS_AND_MITIGATIONS.md.
- **The network and Maven**: HttpClient over TLS with a truststore keytool makes, `com.sun.net.httpserver` serving the host, Unix-domain channels (`make java-net-smoke`); Maven building and testing a project from a mirror on the host, then offline (`make java-maven-smoke`). Neither needed a kernel change.
- **AWT and Swing** (`scripts/java-xawt.sh`, `user/java/xawt-region.c`): Temurin's Alpine JDK is headless, so `libawt_xawt.so` is built from the release's own sources against the GTK stage's X libraries (BUG-0175: the clip rectangles the headless `libawt.so` fills are four ints); AWT finds fontconfig through the ext2 root's loader path (BUG-0176), and under dwm, which does not reparent, AWT needs `_JAVA_AWT_WM_NONREPARENTING` (BUG-0177). `make java-swing-smoke` types into a window and clicks it with the tablet.

`make java-demo-smoke` (M45) is one session as burrow: Maven builds and tests `tests/java/demo` from the host's mirror, keytool trusts the host's test CA, and the demo's `burrow.demo.Report` fetches over HTTPS, counts primes on one thread and on every CPU, shows the results in a Swing window in dwm (waited for by pixel) and serves a report that `tests/smoke/javademo-host.py` checks through hostfwd. `make java-bench` puts start-up, a JIT loop, each collector's pauses, HTTP round trips and a pool's speed-up beside the host's (`tests/smoke/java-budgets.py`).

### 7.31 Bash and a GNU userland (Wave 46)

W46 gives burrow a Linux shell: bash 5.3 as the login shell on every ext2 root and GNU's tools ahead of busybox on a login's `PATH`, each package's own test suite used as a test of the kernel. busybox stays `/bin/sh` and root's shell.

- **bash** (`scripts/bash.sh`, `make bash`): static with musl-gcc over its own static ncursesw, so the roots need no ports; `/bin/bash` and `/usr/share/terminfo` on every ext2 root (`ROOT_BASH`), burrow's shell in `/etc/passwd` and `/etc/shells` (`scripts/mkroot.py`). Its census (`make bash-census`) found every call served; bash 5.3 writes here-documents into a `memfd`.
- **GNU's tools** (`scripts/gnu.sh`, `make gnu`): coreutils, findutils, grep with PCRE2, sed, gawk, diffutils, tar, gzip and patch, static for musl on DEVDATA (`/opt/dev/bin`, first in `/etc/profile`'s `PATH`). Their census found POSIX timers (`kernel/proc/posixtimer.go`), which `timeout` uses.
- **The suites** (`make bash-tests`, `make gnu-tests`): bash's own tests and the nine packages' own tests, packed with their build's helpers onto ext2 disks (`scripts/bash-suite.sh`, `gnu-suite.sh`, `gnu-suite-pkg.sh`), run on the host and on Burrow and compared test by test against skips files that name every difference. They found most of the wave's kernel changes: a relative name walked from its start directory (BUG-0182), a reader opened before a writer seeing the writer's data (BUG-0188), an ext2 file removed while open for reading keeping its inode (BUG-0191) and `execve` closing its program file (BUG-0192), whole pipe writes up to `PIPE_BUF` (BUG-0189), `RLIMIT_AS` applied, and smaller ones (BUG-0178..0195). Of the named differences, three are busybox's: its ash runs its own applets ahead of `PATH` in `#!/bin/sh` scripts.

`make bash-demo-smoke` (M46) logs burrow in to bash and runs `tests/bashdemo/demo.sh`, a script written as for Linux: arrays and associative arrays, `[[ =~ ]]`, `<(...)`, `mapfile` and `wait -n`; GNU's `find -printf`, `sort -V`, `sed -z`, `grep -P` and gawk; Lua's tarball unpacked with tar, patched with GNU patch and built with make and gcc on every CPU, and a report; its lines must be the host's. `make bash-bench` puts bash's start-up, a fork-and-wait loop, a GNU pipeline and `tar xzf` beside the host's (`tests/smoke/bash-budgets.py`).

### 7.32 Fast small files on ext2 (Wave 47)

W47 makes ext2's small-file work cost about what Burrow's `/tmp` costs, without a journal: metadata waits in memory for ext2's `Sync`, as on Linux's ext2, and a disk command no longer waits for the nucleus's tick.

- **Counters** (S01): `block.Register` wraps every disk in Linux's counters (`kernel/block/stats.go`), served as `/sys/block/<disk>/stat` and `/proc/diskstats` (`kernel/sysblock`, procfs). `make fs-bench` (`tests/fsbench/fsbench.sh`, `tests/smoke/fs-budgets.py`) runs a dozen small-file steps on the host's ext4 and tmpfs and on Burrow's ext2 home and `/tmp`, each with its disk writes, which are exact and budgeted.
- **Write-back metadata** (S02): `block.NewWriteBackCache` (`kernel/block/cachewb.go`) keeps small writes in dirty 4 KiB chunks that are never evicted; `Flush` writes them sorted and merged, then flushes the disk. A writable ext2 mounts through it (`cmd/kernel/disks.go`), so inodes, directory and indirect blocks reach the disk at ext2's `Sync`: every 5 s, `sync`, `fsync`, power-off and restart. A power cut loses what came after the last sync, and `e2fsck` repairs the volume (`TestPowerCutLeavesARepairableVolume`).
- **One command's cost** (S03): virtio-blk stamps each command's steps (`drivers/virtioblk/timing.go`), and `make disk-bench` times single commands on every interface (`cmd/kernel/diskbench_small.go`). A command took exactly a tick because two wake-ups waited for one: `sched_kick` now marks its own idle CPU kicked (BUG-0196), and `driver.Serve` yields after each interrupt so the goroutine it readied runs (BUG-0197). What is left is QEMU's own work (RISKS R-11).

`make fs-bench`'s judged steps (create, write, chmod, touch, mkdir, unlink, untar, rmtree) take 0.4 times `/tmp`'s time on ext2 under KVM (2.2 to 5.6 before), and `make bash-bench`'s `tar xzf` of Lua 2.6 s (9.3 before).

### 7.33 .NET (Wave 48)

W48 runs Microsoft's .NET 10 SDK for musl (`linux-musl-x64`), unchanged, from the ext2 `DOTNETDATA` disk at `/opt/dotnet`, and uses dotnet/runtime's own library tests as a test of the kernel.

- **The disk** (`scripts/dotnet.sh`, `make dotnet`): the pinned SDK with OpenSSL 3 (and its legacy provider for old PFX files), ICU 79 (cultures stay on), W30's musl `libstdc++`, IANA's tzdata (`TZDIR`) and PowerShell 7.6; `dotnet.env`. The ext2 root's profile puts it in `PATH` and its loader path names `/opt/dotnet/lib`. NuGet packages come from a v3 feed on the host (`scripts/nuget-packages.sh`, `tests/dotnet/nuget.sha256`, `tests/smoke/nuget-feed.py`), never from nuget.org.
- **dotnet/runtime's tests** (`scripts/dotnet-tests.sh`, `tests/dotnet/test-list.txt`, `run-tests.sh`, `compare.py`, `skips.txt`): 27 test assemblies built at the commit behind the SDK's runtime, for musl, in Microsoft's own build container; about 148,000 cases pass on the host (`make dotnet-host-tests`) and run on Burrow by part (`make dotnet-tests`), compared case by case. On the way they found a shared file mapping that lost its object when an area was split (BUG-0199), epoll items that outlived their file (BUG-0200), `/proc` files gdb and the runtime read (BUG-0201), open and working directories that must follow a rename (BUG-0202), and a woken thread that waited for a tick on a busy CPU (BUG-0203).
- **The network** (`make dotnet-net-smoke`): `HttpClient` over TLS trusting only the host's test CA, refusals, many-client echo servers over TCP and Unix sockets, DNS, and a Kestrel app built on Burrow serving the host over HTTP and HTTPS. No kernel change.
- **PowerShell** (`make pwsh-smoke`, `TestCensusPwsh`): object pipelines, JSON, files, processes, `Invoke-WebRequest`, ICU's cultures, scripts and jobs, on the console and in st, compared with the host's run line by line.
- **Avalonia** (`tests/dotnet/avalonia`, `make avalonia-census`, `make avalonia-smoke`): Avalonia 12 with SkiaSharp's musl natives in dwm, typed into and clicked with the tablet; its X11 backend always opens libICE and libSM, which the GTK stage now builds.

`make dotnet-demo-smoke` (M48) is one session as burrow: `dotnet test` and `dotnet build` of `tests/dotnet/demo` from the host's feed, then in dwm `Demo.Web` fetches over HTTPS, counts primes on one thread and on every CPU and serves a report with Kestrel, a PowerShell script checks the report, and an Avalonia view shows it (waited for by pixel) while `tests/smoke/dotnetdemo-host.py` checks it through hostfwd. `make dotnet-bench` puts start-up, a JIT loop, both collectors' pauses, loopback HTTP and a parallel loop's speed-up beside the host's (`tests/smoke/dotnet-budgets.py`).

### 7.34 Remote desktop (Wave 49)

W49 lets Burrow open a Windows desktop over RDP with FreeRDP 3.34.2: `xfreerdp` in a dwm window and `sdl-freerdp` full screen on the console through `burrowfb` (§7.25), both on the EMUDATA disk at `/opt/emu`. As a network client FreeRDP needed almost nothing new from the kernel: its census found every call served, and the smokes found `TCP_USER_TIMEOUT` (BUG-0213) and `/dev/mixer`, without which FreeRDP's OSS sound is silent (BUG-0215).

- **The build** (`scripts/rdp.sh`, `rdp-build.sh`, `make rdp`): FreeRDP with OpenSSL 3 shared, its X11 client, its SDL2 client (deprecated upstream, RISKS R-27), OSS sound, no FFmpeg; FreeRDP's shadow and sample servers are built from the same source for the host's tests only.
- **Test servers on the host.** The smokes never reach a Windows PC. FreeRDP's shadow server shares an Xvfb (certificates, NLA, the picture and input, behind `tests/smoke/rdp-host.py`'s proxy); `rdptestd` (`user/emu/rdp`, on FreeRDP's server library, never shipped to Burrow) is a server written for the tests: it draws a known picture uncompressed, so pixels are exact, and logs each exchange in words the host checks: the clipboard both ways, a drive's files each way, a tone, display-control resizes, typed words, and a RemoteApp. Its bench mode times frames and keys from the server's own clock (`make rdp-bench`), so no clock is shared with the guest.
- **RemoteApp** (`rdptestd-rail.c`, `rdptestd-railwin.c`): the server answers RAIL's handshake, the client's exec request and its moves with window orders; xfreerdp makes each remote window an X window of class `RAIL:<id>`, typed as a dialog or an override-redirect menu from its Windows styles, so stock dwm tiles the program, floats its dialogs and leaves its menus alone with no rule. When dwm tiles a window xfreerdp tells the server its new place, and the server must redraw there.
- **The console** needed `burrowfb` to answer the display's DPI (BUG-0216); a desktop smaller than the screen is centred.
- **Speed.** Uncompressed frames run at Burrow's TCP download rate (32 frames a second against the host's 599, R-09); a key reaches the server and its frame is acknowledged in 3.5 ms against 0.4.

`make rdp-demo-smoke` (M49) is one session as burrow: xfreerdp's RemoteApp against `rdptestd` in dwm (the app tiled, its button clicked, a word typed into the dialog it opens, the clipboard both ways, a drive's file each way, the tone recorded from the AC'97), closed with dwm's Alt+Shift+C, then `sdl-freerdp` on the console ended by typing `logoff`. A real Windows PC (the E73) and RemoteApp against the user's own Windows are hand checks (REAL_HARDWARE.md, `docs/06-guides/REMOTE_DESKTOP.md`).

### 7.35 Everyday basics (Wave 50)

W50 is a light wave of things a desktop Unix is expected to have, almost all ports in user space; the kernel gained only what they asked for.

- **Local time** (S01): IANA's zones in every ext2 root's `/usr/share/zoneinfo` (`scripts/tzdata.sh`), `/etc/localtime` a link `tzset` changes, UTC on the smokes' roots and `Europe/London` on the sticks (`USB_TZ`). svc's `ntpd` service (busybox ntpd, present only with `/etc/ntp.conf`) steps the clock and `ntp-hwclock` writes it back to the CMOS clock through `/dev/rtc0` (`drivers/rtc/dev.go`, `write.go`; `RTC_SET_TIME` wants `CAP_SYS_TIME`); `adjtimex`/`clock_adjtime` (`proc/adjtimex.go`) let ntpd slew it. musl, Go, Python and Node all read the same `/etc/localtime`.
- **Scheduled jobs and old logs** (S02): busybox `crond` as svc's `crond` service with the set-user-id `crontab`; logrotate 3.22 in `/usr/sbin`, run daily from root's crontab over syslogd's and the services' logs (audit's log keeps its own rotation, §7.22).
- **The X desktop** (S03, S04): xclip and xsel over the selections, `xshot` (`user/x11/xshot.c`: the screen, a window, a dragged region or the clipboard as a PNG) on dwm's Print and Shift+Print, slock set-user-id on Alt+Shift+L; the kernel's evdev keymap gained Print Screen (`E0 37`). With the GTK disk `startx` runs the session under `dbus-run-session`: dunst is started on demand by D-Bus activation when `notify-send` (libnotify) calls; slstatus fills dwm's bar (CPU, memory, disk use, the network, the volume through `/dev/mixer`, the local time); xset sets the key repeat and xrandr reports the fbdev driver's one mode.

`make basics-demo-smoke` (M50) boots go-svc.img on a fresh root with the CMOS clock in 2020: ntpd's time in London as date, python3 and node see it, cron's minute ticks rotated by logrotate, then burrow's dwm session with the bar's clock as `date`'s, a notification, a screenshot copied as a PNG and the lock; the host checks the rotated log and the screenshot.

### 7.36 Quality of life (Wave 51)

W51 gathered E32's small things a user notices every day.

- **Scrollback** (S01): the screen console keeps the 2,000 rows that scroll off its top (`gfx/scrollback.go`, kargs `scrollback=`). Shift+PageUp and PageDown are picked out of the key stream before the terminal sees them (`vt/scrollkeys.go`) and served by a goroutine of their own (`cmd/kernel/screenscroll.go`); any typed key returns to the bottom.
- **The monitor's own size** (S02): `mkimage -video native` asks the UEFI loader for the size in GOP's EDID (`loader/efi/edid.c`, pure), else it keeps the firmware's mode, which real firmware sets to the panel's. The sticks are built so (`VIDEO_STICK ?= native`). `gfx.ConsoleScale` picks the font's scale for the size, and kargs `fontscale=` overrides it. The BIOS path keeps a fixed mode.
- **Boot logs** (S03): `klog.BootLog` keeps a boot's lines in memory (the nucleus's own through `nu_klog_read`, `nucleus/nulog.c`) and writes them to `/var/log/boot.log` once the root is mounted, on every sync and before a restart or power-off; the last five boots are kept. Doom's X front end grabs the keyboard while its window has the focus (BUG-0083). `burrowfetch` sums up the machine; since S05 it is on every ext2 root and reads the screen's size from `/sys/class/graphics/fb0` when its user cannot open `/dev/fb0`.
- **btop** (S04) on DEVDATA. The console decodes UTF-8 and draws box-drawing, block and braille characters from the cell (`gfx/utf8.go`, `cellchars.go`). Three kernel bugs fell out: the serial drainer gave up the CPU every 16 bytes (BUG-0218), a key's escape sequence reached a raw reader in pieces (BUG-0220, `tty.InputAll`), and full-screen redraws waited for COM1 (BUG-0221: on the alternate screen the serial copy leaves out what does not fit).

`make qol-demo-smoke` (M51) boots go-unix-native-uefi.img under OVMF on q35 with QEMU's EDID saying 1600x900: burrowfetch, 300 lines scrolled back, btop killing a busy loop on the console and in st, Doom from st holding the keyboard, a restart by root and the first boot's log read after it.

### 7.37 Alpine's packages in a container (Wave 52)

W52 gave Burrow a distribution's packages without porting each one: Alpine 3.25's musl programs run in a long-lived rootless podman container (W41), as distrobox runs them on Linux. The guide is `docs/06-guides/ALPINE.md`.

- **The mirror and the census** (S01): `alpine325` is pinned by digest in `scripts/pod-images.py`; `scripts/apk-mirror.py` keeps a checked cache of the packages its lock names (`apk-mirror.lock`, 266 packages), and the tests serve it from the host (`tests/smoke/apk-mirror.py`), so no boot reaches the internet. `make alpine-census` runs Alpine's programs under strace on the host and lists their calls (`census-alpine.txt`, `TestCensusAlpine`).
- **The kernel's gaps** (S02): `openat2` with its resolve flags (`kernel/vfs/resolveflags.go`), `mount_setattr`, `fchmodat2`, `preadv2`/`pwritev2`, SysV ids that MIT-SHM's check can trust, and others (`user/alpinegaps`, run on Linux and Burrow alike).
- **`burrow-apk` and keep-id** (S03): `user/pod/burrow-apk` (a shell script on PODDATA) makes the container with `--userns=keep-id`; `burrow-oci` makes the user namespace in the init's one clone and writes its maps from outside. The user inside is the user outside, with the home, the X socket, the host's IPC namespace and `/dev/dsp` shared in.
- **GTK, Qt and sound** (S04, S05): Alpine's ristretto (with glycin's bubblewrap sandbox), mousepad, galculator, qterminal and qalculate-qt in dwm, and mpg123, aplay and sox through OSS and ALSA's `pcm_oss`. Sixteen kernel bugs fell out of S04 alone, among them descriptors dying across `pivot_root` and a detached unmount (BUG-0229), memfd seals and a private mapping of a closed memfd (BUG-0230, BUG-0233), and an overlay lookup that walked every layer per component (BUG-0235).
- **Firefox ESR** (S06): headless and windowed, HTTPS with a test CA, a restored session, under W^X: burrow-apk turns on Firefox's `content_process_write_protect_code`, so its JIT never asks for writable and executable memory at once. The user GS base is kept per thread (BUG-0245, `struct uregs` 680 bytes); `recvmmsg`/`sendmmsg` and gVisor's UDP error queue serve pasta (BUG-0249, BUG-0250); and a detached unmount in one mount namespace no longer renames descriptions held in another, which had left Firefox's profile lock behind (BUG-0252).

`make alpine-demo-smoke` (M52) runs the whole story on a fresh root: htop in st beside Burrow's own btop, ristretto and qterminal tiled in dwm, mpg123's tone heard in QEMU's recording, Firefox on the host's page, qterminal exported and started from dmenu, and `burrow-apk rm` giving the space back.

### 7.38 Everyday programs from Alpine (Wave 53)

W53 ran the programs a desktop is used for through W52's `burrow-apk`, a group at a time, and fixed in the kernel what stopped them. No program was changed and none was ported.

- **The census** (S01): the 31 packages in the pinned mirror (579 with what they need), each program doing its test's work under strace on the host; `mlock` and its family were missing (`mlock.go`).
- **The test's parts** (S02): `tests/smoke/alpine.sh` takes a part name (`ALPINE_PART`) and sources `alpine-<part>-host.sh` for its files, servers and after-boot check; the X session, keys, markers and pixels are files of the same name. `alpine_files.py` makes every document, picture and mail, so nothing is downloaded or stored.
- **Documents, office, keys, files** (S02-S05): zathura, nsxiv, feh and Thunar; LibreOffice and Gnumeric; GnuPG, pass and KeePassXC, with Burrow's git signing through the exported gpg; rsync, restic and rclone against servers on the host.
- **Sound, video and drawing** (S06): mpv, GIMP and Inkscape. Futex's priority-inheritance operations (`futexpi.go`, BUG-0261); descriptors listed without the memory map (BUG-0262); path lookups that read nothing the second time, through ext2's inode cache and an overlay that lists a directory only when asked (BUG-0263); and `Mem.placing`, which makes choosing an address and reserving it one step (BUG-0264).
- **Mail, news and a calendar** (S07): neomutt through msmtp to an SMTP sink (`mail-sink.py`), newsboat, calcurse and Thunderbird. A memfd opened again through `/proc/<pid>/fd` is a description of its own (`memfdopen.go`, BUG-0266), which Mozilla's read-only shared memory rests on.

`make alpine-programs-demo-smoke` (M53) is one story in one container: a line typed into a letter in Writer, its PDF opened from Thunar, signed with gpg and committed with Burrow's git, backed up and restored with restic, a clip in mpv, the letter mailed with its signature and compared on the host, and the space given back.

### 7.39 Rust (Wave 54)

W54 runs the official Rust 1.100.1 for musl, unchanged, from the ext2 `RUSTDATA` disk at `/opt/rust`. The kernel served every call it makes from the start; what the wave changed there is speed.

- **The toolchain** (S01, S02): `scripts/rust.sh` copies W44's pinned release without LLVM's own tools. rustc links with `cc`, a link to GCCDATA's gcc; the host's reference runs use the same two programs (`scripts/rust-host.sh`), so a difference is Burrow's.
- **Crates** (S03): `scripts/rust-crates.py` makes a sparse registry of the crates two `Cargo.lock` files pin, `tests/smoke/crate-registry.py` serves it from the host, and cargo reaches it by source replacement. A changed crate is refused.
- **ripgrep** (S04, S05): built from vendored sources, C allocator included, its sha256 the host's; the 1,388 tests of its workspace pass as on the host.
- **A process's areas** (`kernel/proc/areaedit.go`, BUG-0274): one place changes the sorted list, in place, and joins anonymous neighbours that are alike. Before, every `mmap` and `munmap` copied the list, and the kernel's garbage collector took most of the machine during a build.
- **Pages in runs** (BUG-0275): neighbouring pages are unmapped in one call to the nucleus, and a fault on a mapped file maps the pages around it that the page cache holds (`cachemap.go`), read from no disk.

A build still takes several times the host's time under KVM: rustc's allocator and threads make some 80,000 requests a second, and each is handed from the program's thread to the Go kernel's and back (BUG-0276). `make rust-demo-smoke` (M54) runs the three jobs; `make rust-bench` holds the times to a multiple of the host's.

### 7.40 Fewer requests to the kernel (Wave 55)

A request costs a hand-over from the program's thread to the Go kernel's and back. W55 lets the nucleus answer two kinds by itself, from two frames per address space it shares with Go (ADR-0020). Go still decides what is allowed; the nucleus answers or asks, and never refuses.

- **First touches** (S02): Go lists a process's plain anonymous areas in the shared page (`kernel/proc/quickshare.go`). A fault inside one gets a zeroed frame from `nucleus/quickfill.c`, which logs it. Go reads the log as it takes the process's memory lock, so its own list of pages is complete whenever it looks.
- **Futex calls that wait for nothing** (S03): Go counts waiters by address in the same page (`quickfutex.go`). `nucleus/quickfutex.c` answers a private wake where nobody waits, and a private wait whose word has already changed. The queues stay in Go.
- **When Go is asked as before**: a memory cgroup with a limit or a core being written, for touches; a tracer, a filter or pledge that does not plainly allow futex, an audit rule, or a second process in the same memory, for futexes.

ripgrep's build went from 279 s to 220 s on four CPUs, 2.6 to 2.7 times the host's time. On one CPU a prototype gained 4%.

### 7.41 Everyday pieces (Wave 56)

W56 added five things a desktop is expected to do. Most of it is programs and glue; the kernel changed where they met it.

- **Text and keys** (S01, S02): Noto and its colour emoji on the X, GTK and Qt disks (`scripts/noto.sh`), `C.UTF-8` for logins and services. A keymap is one table for the console, `KDGKBENT` and `/etc/vconsole.conf`, with dead keys and Compose (`kernel/vt`); X reads the same file.
- **Disks** (S03, S04): `kernel/fs/exfat` reads and writes, in an order that a power cut leaves whole; `kernel/fs/ntfs` only reads. A volume is opened once however often it is mounted (`heldvolumes.go`, BUG-0286), and FAT and exFAT take their owner from `mount`'s options (`fsattr.Owned`, BUG-0289).
- **WireGuard** (S05): wireguard-go over `/dev/net/tun`, which now passes packets with offloads (`IFF_VNET_HDR`), and a `wg-quick` for busybox. Burrow has one routing table, so a full tunnel is two half routes and a pinned way to its far end.
- **Remote desktop** (S06): `remote-desktop` makes svc services of FreeRDP's shadow server and x11vnc over startx's screen or an Xvfb. They run as the desktop's user, sandboxed; VNC answers on loopback only.
- **Printing** (S07, S08): CUPS without drivers. One filter of ours, `burrowtoraster`, draws PDF, text and pictures with MuPDF for printers that take only raster. GTK, Qt and Alpine's programs speak to cupsd's socket; the container sees it through `/run/host`.

`remote-desktop` and `printing` share `user/emu/services.sh`: a service file in `/etc/svc`, or, on an image without `svc`, a supervisor of their own. Nothing listens until root turns it on.

`make everyday-demo-smoke` (M56) uses all of it at once: a letter with an emoji typed on a German keyboard, saved to an exFAT stick, printed, and watched from another machine over RDP through the tunnel.

### 7.42 Linux's disks, and a pulled plug (Wave 57)

`kernel/fs/ext2` grew into the one package for ext2, ext3 and ext4 (ADR-0021): what a volume is follows from its feature flags, and a volume with one we do not know is read only or refused, by name.

- **Reading and writing** (S01, S03, S04): block maps and extent trees sit behind one interface for a file's blocks. Checksums (crc32c, or crc16 of the group descriptors) are written wherever Linux writes them. A directory's index is read past, and dropped when Burrow changes the directory; Linux builds a new one.
- **Linux's journal** (S02, S05): `kernel/fs/jbd2` reads and writes the log. Metadata changed between two syncs waits in one transaction in memory (`fs/ext2/txn.go`), shown over the disk to whoever reads. A commit is the files' data and the log's blocks, a flush, the commit block, a flush. The blocks' own places are written later, whenever the cache likes. Freed blocks are given out again only after their commit, and revoked in the log.
- **Where a promise ends** (S06): `fsync` commits its own volume alone. A commit that fails stops the volume: changes are `EROFS`, every sync `EIO`. A file removed while open stands in Linux's list of orphans. A disk that takes no flush is named in the log.
- **The root** (S07): `make run-unix` and the USB sticks make ext4 roots. Small files cost what they cost on ext2; an `fsync` costs two flushes, not one, and twice the time.

Three judges check it: `e2fsck`, Linux's own driver (`make ext4-interop`, in both directions, each cut off while it writes), and a disk that loses what was not flushed (`tests/powercut/lossynbd.py`, `make powercut-smoke`).

`make ext4-demo-smoke` (M57): Burrow builds Lua on its ext4 root and loses its power in the middle of the next build. It boots without `e2fsck`, finds all it had synced, and is cut off again. Linux replays Burrow's journal, runs that Lua, adds files and is cut off too; Burrow replays Linux's journal and reads them.

### 7.43 The manual (Wave 58)

`man` answers about Burrow, and a check fails when something new has no page.

- **The programs** (S01): mandoc is `man`, `apropos`, `whatis` and `makewhatis` in one static program, under Burrow's `pledge`; `less` shows the page. Pages and their database are made on the host, with the image.
- **Section 2 is written from the handlers** (S02 to S05): 151 pages for every call in `kernel/proc`'s two tables. `TestManualHasEveryCall` compares the tables with the pages in both directions, and each page's example is compiled.
- **What is Burrow's alone** (S06): devices, files, kargs, console commands, settings and our own programs. `scripts/man-lint.py` reads their names out of the source, so a new one without a word in a page fails.
- **Other people's pages** (S07) stay on the disk of their program, in their authors' words, with Burrow's header and a colophon that names source and licence. Nothing on a root disk is without a page or a stated reason.

`make man-demo-smoke` (M58): in st a user finds `pledge` with `apropos`, reads its page, cuts the example out of it, builds it with Burrow's gcc, and is killed where the page says. How to read and write pages: [MANUAL.md](../06-guides/MANUAL.md).

### 7.44 Loose ends (Wave 59)

Three faults that W58's readers and W55's tests had left written down, each on a path that everything takes.

- **A wait runs again** (S01): a signal for a process wakes one thread, and another may take it. The woken call is then set back to its `SYSCALL` (`kernel/proc/restart.go`); an `EINTR` that no wake-up caused stays (BUG-0283).
- **A terminal knows its session** (S02): `kernel/tty/session.go` keeps the number, `kernel/proc/session.go` is the one place where a session gets a terminal and lets go of it. The leader's end and `TIOCNOTTY` send `SIGHUP` to the foreground group, a closed other end sends it to the leader too, and a stopped group that nobody is left to continue gets `SIGHUP` and `SIGCONT` (BUG-0328).
- **The root's `net.conf`** (S03): the network starts before the disks are found, with the initrd's file. `kernel/cmd/kernel/netroot.go` reads the root's once it is mounted and rejoins the cards it names; one that repeats the initrd's file is passed over, so older roots keep their address (BUG-0314).
- **Small answers** (S04): the credentials root names in `SCM_CREDENTIALS`, `bind` with `AF_UNSPEC`, the thread number of `SECCOMP_FILTER_FLAG_TSYNC` (part of BUG-0329).

`make loose-ends-demo-smoke` (M59): a root gets a fixed address in its own file and starts with it; over ssh to that address a user leaves one job in the foreground, one stopped and one under `nohup`, and the connection is cut. Only the last is left.

### 7.45 Chat and calls (Wave 60)

Web pages that chat and call run in Alpine's Firefox. What was missing lay below it: sound that several programs share, sound that comes in, and devices that arrive in the middle of a call.

- **A page that stays connected** (S01): WebSockets, a service worker, IndexedDB, notifications and files, tried against a chat server of the project's own (`tests/smoke/chat-server.py`).
- **One mixer for everybody** (S02, ADR-0022): `kernel/sound` gives each open `/dev/dsp` a stream with its own rate and format, and the card one queue that is as short as it can be without running dry.
- **The microphone** (S04): `sound.Mic` hands what the card hears to every listener. Recording takes the group `audio`.
- **USB sound** (S06): isochronous rings in `kernel/drivers/xhci/iso.go`, the audio class in `kernel/usb/audio*.go`, and `kernel/sound/desk.go`, which moves `/dev/dsp` to what is plugged in and back while programs keep it open.
- **Webcams** (S07): the video class in `kernel/usb/video*.go`, and `kernel/v4l2`, which answers for `/dev/video0` as Linux's uvcvideo does. A picture is passed on as the camera made it. Its buffers are shared memory that outlives the device (`kernel/proc/devbuffer.go`).
- **A goroutine that waits gives its P away** (BUG-0340): `kernel/handoff`. A call on one CPU was what showed that a blocking nucleus call kept it for up to 10 ms.
- **A page as a program** (S09): `burrow-apk webapp`.

```mermaid
flowchart LR
    P["Firefox: WebRTC"] --> DSP["/dev/dsp"] --> MIX["kernel/sound<br/>mixer, microphone, desk"]
    M["another program"] --> DSP
    MIX --> A["AC'97, HD Audio"]
    MIX --> UA["kernel/usb audio"]
    P --> V["/dev/video0<br/>kernel/v4l2"] --> UV["kernel/usb video"]
    UA --> X["xHCI, isochronous"]
    UV --> X
```

The USB devices of the tests are programs that speak `usb-redir` with real devices' descriptors (`tests/smoke/usbredir`). `make calls-demo-smoke` (M60): the chat page is started from dmenu, a message is answered while music plays, a call comes and is taken on a USB headset with the webcam on, the screen is shown, the headset is pulled out and the call goes on, and the music is still there at the end. How to use it all: [CALLS.md](../06-guides/CALLS.md).

### 7.46 The PC's own hardware (Wave 61)

Programs draw with the PC's graphics chip and are heard through whatever socket has something in it. Nothing above the kernel was changed for that: Mesa, Xorg and Firefox find Linux's interface.

- **DRM** (S03, [ADR-0023](../03-decisions/ADR-0023-drm.md)): `kernel/drm` answers for `/dev/dri/card0` and `renderD128`: who is master, buffers, pictures, screens, fences. A driver behind it says only what its card can do. `simpledrm` is any screen the firmware left.
- **A virtual card that draws** (S04, S05): `drivers/virtiogpu` passes Mesa's commands to QEMU's virglrenderer. Mesa, and Xorg's modesetting driver with DRI3, came with it.
- **Intel's chips** (S06 to S08): `drivers/i915`, two generations behind one interface (`gen.go`). Gen9 has contexts the chip switches itself and an address space for each program. Haswell has one ring, one space for all, and a checker that reads a program's commands first.
- **Intel's screen** (S09): `drivers/i915/display` takes over the mode the firmware set and changes only which picture is read.
- **Sound on real PCs** (S01, S09): every controller and codec is tried, headphones silence the speakers, and a monitor's sound is `/dev/dsp1`.
- **Containers** (S10): `burrow-apk` passes `/dev/dri` on, and Alpine's own Mesa draws.
- **Short sleeps are short** (BUG-0346, BUG-0347): a wait for the chip used to last a tick or two of the clock.

```mermaid
flowchart TB
    G["a game, Firefox"] --> M["Mesa: virgl, iris, crocus"] --> N["/dev/dri<br/>kernel/drm"]
    X["Xorg"] --> N
    N --> V["drivers/virtiogpu"] --> Q["QEMU"]
    N --> I["drivers/i915"] --> C["the chip"]
    N --> S["simpledrm"] --> F["the firmware's screen"]
    I --> D["drivers/i915/display"] --> MON["the monitor"]
    D -->|"wakes its codec"| H["drivers/hda"]
    H --> SP["speakers, headphones"]
    H -->|"/dev/dsp1"| MON
```

QEMU has no Intel graphics chip, so it was tested three ways: against made-up chips that refuse what a real one would hang on, by 62,961 of Khronos' tests beside Linux's answers on a real Gen9 chip that Linux lends to QEMU ([REAL_HARDWARE_BENCH.md](../05-testing/REAL_HARDWARE_BENCH.md)), and by M61: `make real-demo-smoke`, where that chip draws Doom and a WebGL page while the laptop's microphone hears its speakers. Haswell and any screen of Intel's are still to be seen on a real PC. How to use it: [GRAPHICS.md](../06-guides/GRAPHICS.md).

## 8. Design principles applied (SOLID and friends)

| Principle | Where you will see it |
|---|---|
| **S**ingle responsibility | One file = one job: `crc32.c`, `elf64.c`, `manifest.c`. Stage1 *only* loads stage2. The shim has one function per syscall. |
| **O**pen/closed | New syscall = new table row. New disk controller = new `block_device` provider. New boot stage = new smoke markers appended, old ones never edited. |
| **L**iskov substitution | Every fake (`FakePorts`, buffer `char_sink`) must be usable wherever the real one is. Conformance tests per interface arrive with the second implementation (W8: ramdisk vs ATA). |
| **I**nterface segregation | `PortIO` has 2 methods, `IRQLine` 2, `char_sink` 1. Drivers ask for the smallest interface they need. |
| **D**ependency inversion | `kprintf` depends on `char_sink`, not the UART. Go drivers depend on `hal`, implementations are injected in `main`. This is *why* most kernel code runs as plain host unit tests. |
| Pure core, thin shell | Parsing/validation (ELF, manifest, CRC, printf, memory map) is pure and host-tested; hardware access is pushed to thin edges (`io.h`, `arch/amd64`). |
| Verify before execute | stage2 CRC-checks the loader before jumping; the loader will CRC-check the nucleus and kernel ([BUG-0003](../living/BUGS_AND_MITIGATIONS.md)). |
| Contracts are tested | Every cross-language struct has offset assertions on both sides. |

## 9. Where to go next

The physical and virtual memory layouts are in [MEMORY_MAP.md](MEMORY_MAP.md). Boot data structures, error codes and markers are in [BOOT_PROTOCOL.md](BOOT_PROTOCOL.md). The Go/nucleus contract is in [GO_RUNTIME_HOSTING.md](GO_RUNTIME_HOSTING.md), and the private nucleus calls in [NUCLEUS_ABI.md](NUCLEUS_ABI.md).
