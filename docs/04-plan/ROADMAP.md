# Roadmap

## Milestones

| M | Name | Demo you can show someone | Wave |
|---|---|---|---|
| M0 | Foundations | `make test` green on an empty-ish repo | W0 |
| M1 | It boots | text from our own boot sector on serial + screen | W1 |
| M2 | Long mode | stage2 reaches 64-bit and calls C | W2 |
| M3 | C loader | `BURROW:LOADER:OK` with every input verified | W3 |
| M4 | Higher half | nucleus runs at `0xFFFFFFFF80100000` with the physmap | W4 |
| M5 | Nucleus alive | exceptions dump registers; two kernel threads ping-pong via futex | W5 |
| M6 | **Go says hello** | stock Go binary prints from ring 0; goroutines + GC stress pass | W6 |
| M7 | Go drives hardware | typing on the keyboard echoes through a Go driver | W7 |
| M8 | Files + pixels | `cat /etc/motd` from initrd; Go draws on the framebuffer | W8 |
| M9 | First process | static musl `hello` runs in ring 3 | W9 |
| M10 | A Unix | busybox shell, pipes, fork/exec | W10 |
| M11 | **DOOM** | Freedoom E1M1 playable in QEMU (done: `make doom-smoke`) | W11 |
| M12 | Ports | Lua REPL, C++ hello with exceptions, Go user program | W12 |
| M13 | A workbench | edit, save and build code inside Burrow; files survive a reboot | W13 |
| M14 | Desktop groundwork | a mouse-driven paint program whose colour arrives over a Unix socket (done: `make desk-smoke`) | W14 |
| M15 | Qt | a Qt text editor on `/dev/fb0` edits and saves a file in `/home` (done: `make qt-smoke`) | W15 |
| M16 | A desktop | `startx`: dwm tiles st terminals, dmenu starts Doom in a window (done: `make x11-smoke`, `make run-desktop`) | W16 |
| M17 | On the network | busybox `wget` from the host, a Go program fetching an HTTPS page, `httpd` inside Burrow reached from the host (done: `make net-smoke`, `make run-net`) | W17 |
| M18 | Bigger programs | Doom in X through MIT-SHM at three quarters of its fbdev rate, a 64 MiB process forks in milliseconds, a dynamic program and `dlopen` (done: `make mem-bench`, `make x11-bench`, `make ports-smoke`) | W18 |
| M19 | A multi-user Unix | boot an ext2 root disk to `login:`, a user denied `/etc/passwd`, `su` with a password, `adduser`, a symbolic link; all still there after a reboot, `e2fsck` clean (done: `make unix-smoke`, `make run-unix`) | W19 |
| M20 | Many CPUs, hardened | four CPUs online, `nproc` 4, a four-thread program at least 2.5 times faster, `GOMAXPROCS=4`, SMEP and SMAP on, ACPI poweroff, `make test` green on four CPUs (done: `make smp-bench`, 3.8x for C and 4.0x for Go; `make test` with `SMP=4` and `SMP=1`) | W20 |
| M21 | A firmware framebuffer | stage2 sets a VBE mode; the console, `/dev/fb0` programs, Doom and X draw at 1280x1024 with a padded pitch from boot_info; the framebuffer is write-combining; DISPI still serves images that ask for no mode (done: `make fb-smoke`, `make vbe-smoke`) | W21 |
| M22 | Sound and an absolute pointer | Doom's sound effects through AC'97, recorded and checked; `tone`'s 440 Hz measured; the pointer in X, Qt and paint where the host's is, with no grab (done: `make sound-smoke`, `make tablet-smoke`, `desktop-smoke` with both) | W22 |
| M23 | /proc and virtio devices | busybox `ps`, `top`, `free`, `tty`, `df` and `mount` work and `top` sees CPU time; the root and home disks on virtio-blk, the network on virtio-net with DHCP; `logger` reaches `syslogd` (done: `make proc-smoke`, `make virtio-smoke`) | W23 |
| M24 | ssh, TLS and a browser | the host logs in to Burrow over ssh (password, key, interactive, `scp`), `dbclient` logs in over loopback; `wget` and `curl` fetch over TLS and refuse a bad certificate; NetSurf renders pages in X, follows a link, loads `https://` (done: `make tls-smoke`, `make ssh-smoke`, `make browser-smoke`) | W24 |
| M25 | Cheaper round trips | `make lat-bench` prints a round trip's steps; `getpid` about half (103 to 52 us), clocks through a vDSO (85 ns); BUG-0033 closed; burrow runs the desktop on the ext2 root (`make unix-desktop-smoke`). Not reached: the ping-pongs and `scp` (1.25 MB/s) twice as fast (R-09) | W25 |
| M26 | Booting from UEFI | OVMF boots a GPT disk's `BOOTX64.EFI`; the nucleus, the console, Doom and the desktop run with GOP's framebuffer and the firmware's ACPI tables, on four CPUs and on one; the BIOS images boot as before; a USB-stick image and a real-hardware guide (`make uefi-smoke`, `make uefi-usb`, REAL_HARDWARE.md); a boot to `BURROW:GO:OK` in 7.3 s under OVMF, 15.4 s under SeaBIOS (`make boot-bench`) | W26 |
| M27 | A real PC's devices | q35 with OVMF and no legacy devices boots one USB stick: interrupts through the I/O APIC and MSI, volumes on USB, SATA and NVMe, a USB keyboard and mouse driving the console, Doom and the desktop; the stick and an initrd-only image ready for a real PC, with a report of what it found (done: `make q35-smoke`, `make storage-smoke`, `make usb-smoke`, `make usb-desktop-smoke`) | W27 |
| M28 | More of a real PC | q35 with OVMF and its own devices: Burrow boots from a stick behind a USB hub, gets an address by DHCP on the e1000e, plays Doom's sound through HD Audio, reboots and powers off by ACPI; the hardware report names no desktop device without a driver (done: `make nic-smoke`, `make usb-smoke`'s hubs, `make hda-smoke`, `make reboot-smoke`, `make q35-full-smoke`) | W28 |
| M29 | Python | burrow logs in and works in CPython 3.14: the REPL on the console and in `st`, a script serving the host and fetching over HTTPS, `multiprocessing` on four CPUs, a venv with pip installing a wheel offline; CPython's own regression tests for what Burrow serves pass or are named (done: `make python-smoke`, `make python-net-smoke`, `make python-tests`, `make python-demo-smoke`, `make python-bench`) | W29 |
| M30 | A native toolchain | GCC 14, binutils and make on Burrow build Lua with `make -j` on every CPU (and busybox), C++20 programs against libstdc++, and a Python C extension that pip builds in a venv; `make gcc-demo-smoke` in one boot, `make gcc-bench` beside the host | W30 |
| M31 | Node.js and npm | Node.js with its JIT serves the host and fetches over HTTPS; its own tests pass or are named; npm installs packages from a local registry, a native addon built by node-gyp on Burrow; `make node-demo-smoke` in one boot, `make node-bench` beside the host | W31 |
| M32 | GTK | Xorg 21.1 with XKB and XInput 2; GTK's widget factory, gedit saving to the ext2 home and Qt over xcb in dwm windows beside st, NetSurf and Doom; `make gtk-demo-smoke` in one session, `make gtk-bench` beside the host | W32 |
| M33 | A file cache | the second start of gedit, Node and python3 reads nothing from the disk and maps shared pages; a 1 GiB file written and read back in blocks; a memory hog beside a full cache runs; `make cache-demo-smoke` in one boot, the benches' budgets tightened | W33 |
| M34 | Developer tools | burrow clones a repository over HTTPS, edits it in Neovim and Geany, builds it with GCC, commits and pushes it to the host in one boot; `make dev-demo-smoke` | W34 |
| M35 | Debugging | strace and gdb on Burrow over a real `ptrace`: a program stepped, a breakpoint hit, a crash's backtrace read; `make debug-demo-smoke` (done, E35) | W35 |
| M36 | Bare metal and speed | page faults near Linux's cost (BUG-0104), the process pool scaling (BUG-0105), a Realtek RTL8111 driver for the E73s; the DATATOM demos again on a real PC (done; BUG-0127, threads placed by core, fixed after it) | W36 |
| M37 | Audit | the Go kernel records what PCI-DSS 10.2.1 and the STIG audit rules list, filtered by `auditctl` rules, in an append-only hash-chained log on the ext2 root, shipped over TLS to the host, which verifies it and names the first bad record of a tampered copy; a random generator fit for cryptography under it (done, E30.F01) | W37 |
| M38 | Sandboxing | dropbear, busybox `httpd`, `syslogd` and `auditshipd` run under `svc`, each with only its capabilities, a seccomp filter and Landlock paths; a compromised CGI is refused at each step (pledge, unveil, seccomp) and the records reach the host; Docker's default seccomp profile loads; the suite passes with ASLR and W^X on (done, E30.F02) | W38 |
| M39 | Jails | two jails on one machine, each with its own pid 1, hostname and `/`, reaching each other over a bridge and the host through NAT; one held at its process, memory and CPU limits while the other runs on; busybox `unshare` and `nsenter` work; every escape from inside refused and every record names its jail (done, E30.F03) | W39 |
| M40 | SDL and emulators | SDL2 programs in dwm windows and full-screen on the console with sound, a gamepad and software OpenGL; Chocolate Doom and OpenTyrian; DOSBox Staging, ScummVM, Amiberry on AROS and 86Box on a free BIOS, each with free content, pixels and sound checked (done 2026-12-01, E40) | W40 |
| M41 | Containers | `podman run --rm alpine echo hi` on Burrow through its own OCI runtime over W39's jails; an image pulled, a detached server with a published port the host fetches from; rootless as burrow too (done 2026-12-03, E30.F04) | W41 |
| M42 | USB tethering | a real PC with no network cable online through an Android phone on USB (RNDIS, and the CDC classes QEMU's `usb-net` tests), a lease from the phone, ssh, git and pip over it (done in QEMU 2026-12-04, E39; the phone on a real PC left open) | W42 |
| M43 | Go on Burrow | the official Go toolchain on Burrow builds the Go kernel and the Go user programs byte for byte as the host does, and the kernel it built boots; the kernel's own tests, modules from a proxy, cgo with Burrow's GCC (done 2026-12-05, E36.F04) | W43 |
| M44 | Runtime groundwork | faults reach handlers as on Linux and resume where the handler says; the JDK's, .NET's and Rust's census calls served or named; core dumps open in gdb; C programs doing each runtime's tricks pass as on Linux; a trimmed JDK runs `java -version` and Hello (done 2026-12-06, E43; `waves/WAVE-44-runtime-groundwork.md`) | W44 |
| M45 | Java | the full JDK 25 compiles, runs and serves on Burrow with every collector, Maven builds and tests a project offline, a Swing program works in dwm, and OpenJDK's listed jtreg tests pass as on the host or each difference is named (done 2026-12-08, E36.F02; `waves/WAVE-45-java.md`) | W45 |
| M46 | Bash and a GNU userland | burrow logs in to bash with GNU's tools ahead of busybox, which stays `/bin/sh`; bash's and the GNU tools' own test suites pass as on the host or each difference is named (done 2026-12-10, E45; `waves/WAVE-46-bash-gnu.md`) | W46 |
| M47 | Fast small files on ext2 | creating, changing and removing small files on ext2 within twice Burrow's memory file system: inode and directory blocks wait for the sync and reach the disk in sorted runs; `make fs-bench`, `tar xzf` within a third of W46's time (done 2026-12-11, E46; `waves/WAVE-47-ext2-speed.md`) | W47 |
| M48 | .NET | the .NET 10 SDK builds, tests and runs C# and F# from the host's NuGet feed, Kestrel serves the host, PowerShell runs scripts, an Avalonia program in dwm, dotnet/runtime's listed tests as on the host (done 2026-12-14, E36.F03; `waves/WAVE-48-dotnet.md`) | W48 |
| M49 | Remote desktop | FreeRDP on Burrow logs in to an RDP server in a dwm window and full-screen on the console, with the clipboard, a shared folder and the remote sound; single Windows programs as their own windows (done in QEMU 2026-12-15, a RemoteApp too; the E73 and RemoteApp against real Windows by hand; E44; `waves/WAVE-49-rdp.md`) | W49 |
| M50 | Everyday basics | local time in a chosen zone from the network and kept in the PC's clock, cron and log rotation, and in dwm copy and paste, screenshots, a screen lock, notifications and a status bar (done 2026-12-16, E48, E64, E49; `waves/WAVE-50-everyday-basics.md`) | W50 |
| M51 | Quality of life | the monitor's native resolution with a scaled font, scrollback on the screen console, the last five boots' logs on the root, Doom in X keeping the keyboard, `burrowfetch` and btop (done 2026-12-17, E32; `waves/WAVE-51-quality-of-life.md`) | W51 |
| M52 | Alpine's programs | `burrow-apk` makes an Alpine 3.25 container sharing the home, the X socket, shared memory and `/dev/dsp`; a terminal program in st, GTK and Qt windows in dwm and sound from Alpine's packages, from a mirror on the host; Firefox ESR tried and written down; `make alpine-demo-smoke` (done 2026-12-21, E53; `waves/WAVE-52-alpine-containers.md`, `docs/06-guides/ALPINE.md`) | W52 |
| M53 | Everyday programs from Alpine | documents, office, passwords and keys, files and backup, video, sound and drawing, mail, news and a calendar, each program from `burrow-apk` opening a real file under a smoke, the kernel's gaps fixed; one letter written, signed, backed up and mailed in `make alpine-programs-demo-smoke` (done 2026-12-22, E68; `waves/WAVE-53-alpine-programs.md`, `docs/06-guides/ALPINE.md`) | W53 |
| M54 | Burrow builds ripgrep | the official Rust release on its own disk; cargo with crates from a registry and a vendored folder; ripgrep built on Burrow byte for byte as on the host, and its own 1,388 tests passing there; `make rust-demo-smoke` (done 2026-12-23, E42; `waves/WAVE-54-rust.md`) | W54 |
| M55 | Fewer requests | first touches of anonymous memory, and the futex calls that wait for nothing, answered without the Go kernel; ripgrep's build in 220 s on four CPUs, from 279 s (done 2026-12-23, E69; `waves/WAVE-55-fewer-requests.md`) | W55 |
| M56 | Everyday pieces | a letter typed on a German keyboard, with an emoji, saved to an exFAT stick and printed to a network printer, while the desktop is watched over RDP through WireGuard, in `make everyday-demo-smoke`; NTFS read (done 2026-12-29; E65, E61, E62, E66, E57; `waves/WAVE-56-everyday-pieces.md`) | W56 |
| M57 | A Linux disk, and a pulled plug | ext3 and ext4 read and written, checksums and Linux's journal; Burrow boots from an ext4 root, loses its power in the middle of a build, and boots again without `e2fsck`; then Linux writes to the same disk and Burrow replays its journal, in `make ext4-demo-smoke` (done 2026-12-29; E31; `waves/WAVE-57-ext4.md`) | W57 |
| M58 | Ask Burrow | a word looked up with `apropos`, `man 2 pledge` read in st, its example cut out of the page, built with Burrow's gcc and killed where the page says, in `make man-demo-smoke`; a page for every system call the kernel serves, checked against its tables (done 2026-12-30; E47; `waves/WAVE-58-manual.md`) | W58 |
| M59 | Loose ends | a root with a fixed address in its own `/etc/net.conf`; over ssh to it a cut connection ends the job in the foreground and the stopped one, and leaves the one started with `nohup`, in `make loose-ends-demo-smoke` (done 2026-12-31; E70; `waves/WAVE-59-loose-ends.md`) | W59 |
| M60 | Chat and calls | a chat page as a window of its own; music and a call at once; the call taken on a USB headset with a webcam, the screen shown, the headset pulled out and the call going on, in `make calls-demo-smoke` (done 2026-12-31; E58, E71; `waves/WAVE-60-chat-and-calls.md`) | W60 |
| M61 | The PC's own hardware | a game and a WebGL page drawn by a real Intel graphics chip while music plays on real speakers and a microphone hears it, in `make real-demo-smoke` on the test box; the same in windows on virtio-gpu in the suite, `make graphics-demo-smoke` (done 2027-01-01, the E73's own graphics still to be tried; E41, E72; `waves/WAVE-61-bare-metal.md`) | W61 |

```mermaid
flowchart TB
    subgraph boot["Boot chain"]
        direction LR
        W0["W0<br/>foundations"] --> W1["W1<br/>stage1"] --> W2["W2<br/>stage2"] --> W3["W3<br/>C loader"]
    end
    subgraph core["Nucleus and Go kernel"]
        direction LR
        W4["W4<br/>higher half"] --> W5["W5<br/>nucleus core"] --> W6["W6<br/>Go runtime"] --> W7["W7<br/>Go drivers"] --> W8["W8<br/>VFS + fb"]
    end
    subgraph unix["User space"]
        direction LR
        W9["W9<br/>processes"] --> W10["W10<br/>POSIX + shell"] --> W11["W11<br/>DOOM"] --> W12["W12<br/>ports"] --> W13["W13<br/>workbench"]
    end
    subgraph desk["Desktop"]
        direction LR
        W14["W14<br/>desktop groundwork"] --> W15["W15<br/>Qt"] --> W16["W16<br/>X11 desktop"] --> W17["W17<br/>networking"] --> W18["W18<br/>foundations"] --> W19["W19<br/>a multi-user Unix"] --> W20["W20<br/>many CPUs, hardened"] --> W21["W21<br/>firmware framebuffer"] --> W22["W22<br/>sound, a tablet"] --> W23["W23<br/>/proc, virtio"] --> W24["W24<br/>ssh, a browser"] --> W25["W25<br/>speed"] --> W26["W26<br/>UEFI"] --> W27["W27<br/>a real PC's devices"] --> W28["W28<br/>more of a real PC"] --> W29["W29<br/>Python"] --> W30["W30<br/>GCC"] --> W31["W31<br/>Node.js"] --> W32["W32<br/>GTK"] --> W33["W33<br/>file cache"] --> W34["W34<br/>dev tools"] --> W35["W35<br/>debugging"] --> W36["W36<br/>bare metal, speed"] --> W37["W37<br/>audit"] --> W38["W38<br/>sandboxing"] --> W39["W39<br/>jails"] --> W40["W40<br/>SDL, emulators"] --> W41["W41<br/>OCI, podman"] --> W42["W42<br/>USB tethering"] --> W43["W43<br/>Go on Burrow"] --> W44["W44<br/>runtime groundwork"] --> W45["W45<br/>Java"] --> W46["W46<br/>bash, GNU"] --> W47["W47<br/>ext2 speed"] --> W48["W48<br/>.NET"] --> W49["W49<br/>RDP"] --> W50["W50<br/>everyday basics"] --> W51["W51<br/>quality of life"] --> W52["W52<br/>Alpine in a container"] --> W53["W53<br/>programs from Alpine"] --> W54["W54<br/>Rust"] --> W55["W55<br/>fewer requests"] --> W56["W56<br/>everyday pieces"] --> W57["W57<br/>ext4"] --> W58["W58<br/>the manual"] --> W59["W59<br/>loose ends"] --> W60["W60<br/>chat and calls"] --> W61["W61<br/>bare metal, Intel"] --> X["later: QEMU, KVM"]
    end
    boot --> core --> unix --> desk
    classDef done fill:#2e7d32,color:#fff;
    classDef next fill:#f9a825,color:#000;
    classDef later fill:#e6eaee,color:#333,stroke-dasharray: 4 3;
    class W0,W1,W2,W3,W4,W5,W6,W7,W8,W9,W10,W11,W12,W13,W14,W15,W16,W17,W18,W19,W20,W21,W22,W23,W24,W25,W26,W27,W28,W29,W30,W31,W32,W33,W34,W35,W36,W37,W38,W39,W40,W41,W42,W43,W44,W45,W46,W47,W48,W49,W50,W51,W52,W53,W54,W55,W56,W57,W58,W59,W60,W61 done;
    class W61 next;
    class X later;
```

Green = done, yellow = next, grey = planned.

## Critical path and risk

The critical path was **W5 -> W6**: Go could not run until the nucleus had threads, futexes and a reserve/commit VM, and W6 held the riskiest spike (ADR-0003); both are done. Everything since has been "normal" OS work with many reference implementations. W14 laid the desktop groundwork (more RAM, a mouse, the start-up calls, a clock, file mappings, Unix sockets with descriptor passing, the console's graphics modes); W15 put Qt widget programs on `/dev/fb0`; W16 an X11 desktop with dwm. W17 put it on the network: an e1000 driver, gVisor's TCP/IP stack in the kernel, `AF_INET` sockets, names, servers inside Burrow and HTTPS from a Go program. W18 laid the foundations bigger programs want: copy-on-write fork, lazy `execve`, shared memory with MIT-SHM, dynamic linking. W19 made it a multi-user Unix: ext2 read and written, users and groups, permissions, links, and an ext2 root disk that boots to `login:`. W20 hardened it and put it on every CPU: SMEP, SMAP, XSAVE and ACPI, application processors behind per-CPU GS, one run queue, TLB shootdown, and the Go kernel with a P per CPU. W21 (E02.F04, E07.F04) took the framebuffer from the firmware: VBE in stage2, a boot_info descriptor, any geometry and pixel format, write-combining, the bring-up step real hardware needs that QEMU's DISPI device let us skip. W22 (E18.F05-F07) added sound (AC'97, OSS's `/dev/dsp`, Doom's effects) and an absolute pointer (virtio-input over a virtio transport that block and network devices can use later), on shared interrupt lines. W23 (E20) gave Burrow `/proc` and CPU time, so the tools that look inside a Unix work, and virtio-blk, virtio-net and DHCP on W22's transport, now the run targets' default. W24 (E21) put ssh in and out (dropbear), TLS for C programs (mbedTLS, curl) and NetSurf, a graphical browser, on the X desktop, and measured what a system call costs. W25 (E22) measured the round trip step by step, put the clocks in a vDSO, halved a call that cannot block and let burrow run the desktop; a blocking call's goroutine hand-off is what is left (R-09). W26 (E23) added a UEFI loader beside the BIOS chain, sharing its back half: the machine described by the firmware, the screen from GOP, every demo on OVMF and a USB-stick image (ADR-0013). W27 (E24) gave Burrow the devices a modern PC has (the I/O APIC and MSI, AHCI, NVMe, xHCI with USB keyboards, mice and storage) and one stick that boots `q35` with no legacy device, with a hardware report for a tester (ADR-0014). W28 (E25) took E24's "later" list that QEMU can prove: the e1000e, USB hubs, HD Audio, and ACPI power-off and restart that hold on firmware that is not QEMU's; `q35` with its own devices now has a driver for everything a desktop needs. W29 (E26) is next: CPython 3.14 as a port, its system calls from a census on the host, its own regression tests on Burrow beside the same build on Linux, sockets and TLS, venv and pip. After it come the ports that lay the groundwork: W30 (E27) a native toolchain, GCC, binutils and make on Burrow, so ports and C extensions are built in place; W31 (E28) Node.js and npm, V8's JIT and native addons built by W30's compiler; W32 (E29) GTK on the newer X server (XKB, XInput 2), with Qt's `xcb` platform beside it if it costs a slice or two. Then a secure server (E30, `docs/research/SECURITY_AND_SERVER.md`), whose first wave is W37: audit records kept by the kernel over a random generator fit for cryptography; W38 is sandboxing: capabilities, seccomp, Landlock, pledge and unveil, ASLR and W^X, a service supervisor; W39 jails with namespaces and cgroups; then W40 is a gap wave off the server track (the user, 2026-11-29): SDL2 with the emulators on it (E40); then, wave by wave, OCI containers with podman, a trusted boot chain. Firefox, which needs GTK3, is a long-term goal; so are SDL2 with the emulators on it (an Amiga, DOS, old PCs), QEMU on Burrow, and a hypervisor serving `/dev/kvm`; a real PC's report (R-06) can come in at any point. See [RISKS.md](../living/RISKS.md).

## Rough effort (part-time, one person)

| Waves | Estimate | Note |
|---|---|---|
| W0-W3 | done | re-typing them for learning: 1-2 weekends |
| W4-W5 | 3-5 weekends | lots of new concepts; budget debugging time |
| W6 | 2-6 weekends | widest uncertainty |
| W7-W8 | 3-4 weekends | |
| W9-W10 | 5-8 weekends | processes are the second big hump |
| W11 | 1-3 weekends | mostly fbdev/evdev/mmap glue if W10 is solid |
| W12 | open-ended | |
