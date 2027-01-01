# Backlog: Epics, Features, User Stories

Story format: *As a <role>, I want <capability>, so that <benefit>.* Roles: **learner** (you, reading/typing), **kernel dev** (you, building on lower layers), **user** (someone running Burrow), **porter** (someone bringing software over).

Status: `[x]` done · `[ ]` open. Waves in brackets show where stories are scheduled.

---

## E00 Project Foundations & Living Docs
*Exit: one command builds and tests everything; docs explain every decision.*

- **E00.F01 Build system** [W0]
  - [x] E00.F01.S01 As a learner, I want `make` / `make run` / `make test`, so that I never memorise toolchain flags.
  - [x] E00.F01.S02 As a learner, I want `make sizes`, so that I see fixed-size budgets before they overflow.
  - [x] E00.F01.S03 As a kernel dev, I want a CI workflow (GitHub Actions running `make test`), so that regressions are caught on every push. [W4]
  - [ ] E00.F01.S04 As the owner, I want the Alienware laptop (i9-8950HK, 32 GB, Fedora) as a self-hosted GitHub Actions runner that runs `make ACCEL=kvm test-par` on each slice's pull request, so that the suite runs on quiet bare-metal KVM instead of the busy desktop. Decided 2026-12-17; ready to start once the GitHub project board is loaded. Parts:
    - `docs/06-guides/CI_RUNNER.md`: Fedora packages, `/dev/kvm`, OVMF in `/usr/share/edk2/ovmf/`, the runner registered as a systemd service (the user fetches the token), `~/.cache/burrow-*` copied from WSL, no user ROMs on it, `PAR_JOBS`/`PAR_VCPUS` for 12 threads, the multi-drive boot-loader check.
    - A workflow job for the self-hosted runner (labels `self-hosted,linux,kvm,burrow`) beside the GitHub-hosted one. It must never run fork PRs on a public repo: `head.repo.full_name == github.repository`, least-privilege `permissions`, outside collaborators need approval. Failed jobs' `build/par` logs are uploaded as artifacts.
    - `docs/06-guides/WORKFLOW.md`: a slice is a branch and a PR, the runner's check passes, and merging closes its board issue.
- **E00.F02 Test harness** [W0, every wave]
  - [x] E00.F02.S01 Host C unit tests with sanitizers.
  - [x] E00.F02.S02 QEMU smoke test with ordered markers and debug-exit status.
  - [x] E00.F02.S03 Regression runner that boots mutated images.
  - [x] E00.F02.S04 In-kernel test runner (`ktest`) selected by boot flag, for nucleus and Go code that cannot run on the host. [W5]
  - [x] E00.F02.S05 Go runtime syscall census as a regression test. [W6]
- **E00.F03 Living documentation** [W0, every wave]
  - [x] E00.F03.S01 DEVLOG, BUGS_AND_MITIGATIONS, RISKS, ADRs, architecture with Mermaid.
  - [x] E00.F03.S02 Mermaid diagrams validated in CI. [W4]

## E01 Boot Sector (stage1)
*Exit: BIOS loads us, we load stage2 reliably and fail loudly otherwise.* — all done in W1.
- [x] E01.F01.S01 As a learner, I want to see text from my own 512 bytes, so that I know the machine runs my code.
- [x] E01.F01.S02 As a kernel dev, I want stage2 loaded with LBA reads, so that disk geometry never matters.
- [x] E01.F01.S03 As a kernel dev, I want one-letter failure codes plus a test exit, so that boot failures are diagnosable.

## E02 Stage2 & CPU Modes
*Exit: 64-bit code is running with a verified loader and a complete boot_info.* — done in W2.
- **E02.F01 Real-mode services**: [x] A20 (3 methods) · [x] E820 map · [x] manifest read · [x] chunked loader load.
- **E02.F02 Mode switches**: [x] GDT + protected mode · [x] identity paging 1 GiB · [x] long mode + call C.
- **E02.F03 Safety**: [x] CPUID long-mode check · [x] CRC-verify loader before executing (BUG-0003).
- [x] E02.F04.S01 As a user, I want a VBE graphics mode set in stage2, so that real hardware without Bochs-VBE still gets a framebuffer. [W21-S01; the kernel uses it from S03]

## E03 C Loader
*Exit: the loader loads, verifies and starts the nucleus and stages the Go kernel + initrd.*
- **E03.F01 Freestanding C runtime**: [x] entry/BSS · [x] string · [x] kprintf on char_sink · [x] serial.
- **E03.F02 Input verification**: [x] boot_info · [x] memory map · [x] manifest · [x] self-CRC · [x] ATA cross-check.
- **E03.F03 Image loading** [W4]
  - [x] S01 As a kernel dev, I want a physical frame allocator for the loader (bump allocator over E820), so that images land in free RAM.
  - [x] S02 As a kernel dev, I want to read a manifest entry into RAM through `block_device` and verify its CRC.
  - [x] S03 As a kernel dev, I want ELF64 PT_LOAD segments copied to their physical addresses with .bss zeroed.
- **E03.F04 Higher half hand-off** [W4]
  - [x] S01 Page-table builder (4 KiB + 2 MiB pages) as a pure module with host tests.
  - [x] S02 Map identity (temporary), physmap at `0xFFFF800000000000`, nucleus at `0xFFFFFFFF80000000`.
  - [x] S03 boot_info v2: module list (nucleus, kernel, initrd physical ranges), physmap base.
  - [x] S04 Jump to nucleus; nucleus prints `BURROW:NUCLEUS:OK`.

## E04 Nucleus Core (C + asm mechanisms)
*Exit: robust ring-0 base with exceptions, memory, threads, time, futexes.* [W5]
- **E04.F01 CPU tables**: GDT with TSS (IST1 interrupts, IST2 double fault, IST3 NMI); IDT with 256 stubs; exception handler with full register dump and decoded page-fault error code.
- **E04.F02 Physical memory**: free-list/bitmap PMM from E820 minus everything used (unit-tested on host with synthetic maps).
- **E04.F03 Virtual memory**: map/unmap/protect/translate API over 4-level tables via physmap; reserve/commit regions (needed by Go, PIT-05).
- **E04.F04 Time**: PIT for calibration, LAPIC timer for ticks, TSC-based monotonic ns.
- **E04.F05 Threads**: thread struct, kernel stacks, context switch in asm, round-robin preemptive scheduler, sleep, idle `hlt`.
- **E04.F06 Sync**: spinlocks (IRQ-safe), futex wait/wake with timeouts.
- **E04.F07 Self-tests**: `ktest` suite: PMM exhaustion, page-fault on guard page, two threads ping-pong 10k times.

## E05 Go Runtime Hosting
*Exit: unmodified Go binary runs in ring 0 with goroutines, channels, timers, GC.* [W6]
- **E05.F01 Spike** [spike]: census with pinned Go; high-address link; mmap-hint behaviour. Output: ADR-0003/0004 confirmed or plan B.
- **E05.F02 Loading**: loader stages `kernel.elf`; nucleus maps it (supervisor), records text range, builds Linux initial stack, enables SSE.
- **E05.F03 Syscall gate**: LSTAR/STAR/FMASK setup; gate with stack switch; IRETQ return; shim table with census-on-failure.
- **E05.F04 Shim, in discovery order**: write → arch_prctl → mmap/munmap/madvise (reserve/commit) → signals stubs → fcntl/openat/getrlimit/affinity → clone → futex → nanosleep/yield/clock_gettime → pipe2/epoll minimal.
- **E05.F05 Proof**: `BURROW:GO:OK`; goroutine ping-pong; GC stress (allocate 10x RAM over time); timers (`time.Sleep` accuracy within 10%).

## E06 Go Kernel Framework & Drivers
*Exit: Go kernel structure that new drivers plug into without edits elsewhere.* [W7]
- E06.F01 HAL + `arch/amd64` (ports, MMIO via physmap, nucleus call wrappers).
- E06.F02 Driver registry: `Driver` interface (`Name`, `Probe`, `Start`), registered in `init()` (Open/Closed).
- E06.F03 IRQ lines as goroutines (ADR-0005) + PS/2 keyboard driver.
- E06.F04 Console: line editor on serial + keyboard; kernel log levels.
- E06.F05 Panic path: Go panic output + goroutine dump to serial, then debug-exit failure.
- E06.F06 `hostsim` build tag: run kernel subsystems as a normal Linux process with fake HAL for fast tests.
- E06.F07 PCI enumeration (config space via ports 0xCF8/0xCFC).

## E07 Storage, VFS & Devices
*Exit: a file tree from initrd + device files, framebuffer drawing.* [W8]
- E07.F01 initrd (ustar) staged by loader; `tarfs` read-only FS.
- E07.F02 VFS interfaces (`FS`, `Node`, `File`), mount table, path walk, ramfs (writable `/tmp`).
- E07.F03 devfs: `/dev/console`, `/dev/null`, `/dev/zero`, `/dev/fb0`, `/dev/input/event0`.
- E07.F04 Framebuffer: Bochs/QEMU BGA mode set (ports 0x1CE/0x1CF), linear FB via PCI BAR; text console on it. [W8]
  - [x] E07.F04.S01 As a kernel dev, I want the firmware's framebuffer (address, geometry, pitch, pixel format) in boot_info, so that nothing above stage2 needs to know how the mode was set. [W21-S02]
  - [x] E07.F04.S02 As a user, I want the console and `/dev/fb0` to work at whatever geometry and pixel format the firmware gave, so that a screen that is not 1024x768 XRGB still shows Burrow. [W21-S03]
  - [x] E07.F04.S03 As a user, I want the framebuffer mapped write-combining, so that drawing on real hardware is not one bus transaction per pixel. [W21-S04]
  - [x] E07.F04.S04 As a porter, I want a smoke test at an odd resolution with a padded pitch, so that a program assuming `pitch == width*4` or 1024x768 fails in the emulator. [W21-S05]
- E07.F05 Block layer + Go ATA PIO driver; conformance tests shared with a RAM disk (Liskov).
- E07.F06 FAT32 read-only (then ext2 later) for a data partition.

## E08 Processes & Syscall Layer
*Exit: static musl programs run in ring 3 with a growing Linux syscall subset.* [W9]
- E08.F01 Address spaces: Go policy (VMAs) + nucleus mechanism (`nu_as_*`), physmap copyin/copyout with fault handling.
- E08.F02 User ELF loader (static, then static-PIE); initial stack (reuse `go_initial_stack.c` logic in Go).
- E08.F03 Ring 3: user GDT entries, TSS RSP0, SYSRET/IRET paths, user page faults → kill process with message.
- E08.F04 Syscall ring + dispatcher goroutines (diagram 7.3).
- E08.F05 First syscalls: `write, read, open, close, lseek, fstat, brk, mmap(anon), munmap, exit, exit_group, getpid, clock_gettime, nanosleep, ioctl(TCGETS->ENOTTY), writev, arch_prctl, set_tid_address, rt_sigprocmask(stub)` (musl start-up needs most of these).
- E08.F06 `POSIX_COVERAGE.md`: living table of every syscall, status and deviations.

## E09 POSIX Userland
*Exit: an interactive busybox shell with pipes.* [W10]
- E09.F01 fork (copy-on-write), execve, wait4, exit status.
- E09.F02 File descriptors: dup/dup2/pipe/fcntl, cwd, openat family.
- E09.F03 Signals: kill, sigaction, default actions, SIGINT from TTY, SIGCHLD.
- E09.F04 TTY line discipline (canonical mode, echo, ^C), `termios` subset.
- E09.F05 busybox static build; `/bin/sh` as PID 1's child; init in Go.

## E10 DOOM
*Exit: Freedoom playable in QEMU at a usable frame rate.* [W11]
- E10.F01 fbdev subset: `FBIOGET_VSCREENINFO`, `FBIOGET_FSCREENINFO`, `mmap` of `/dev/fb0` (MAP_SHARED of device memory).
- E10.F02 evdev subset: `struct input_event` from the PS/2 driver, `O_NONBLOCK` reads.
- E10.F03 Build: doomgeneric + `doomgeneric_burrow.c` + musl, verified on Linux first (fbdev console VM).
- E10.F04 Assets: Freedoom WAD in initrd (or FAT data disk).
- E10.F05 Performance: measure FPS, fix hot spots (likely syscall ring latency, fb copy).
- E10.F06 Stretch: sound via Sound Blaster 16 or AC'97 (`FEATURE_SOUND`).

## E11 Toolchains & Ports
*Exit: we can bring software over quickly.* [W12]
- Lua 5.4 REPL (pure C, easiest first port) · C++ hello with exceptions + `std::thread` (static libstdc++/libc++) · Go user programs (`GOOS=linux`, needs clone/futex in user mode — reuse nucleus) · TinyCC or a C compiler running *on* Burrow · porting guide `docs/06-guides/PORTING.md`.

## E13 A Workbench
*Exit: code can be written, saved and built inside Burrow.* [W13]
- An editor (busybox `vi`; kilo optional) · the screen console as a VT100-subset terminal · ATA writes · writable FAT32 checked by `fsck.fat` · a persistent `/home` and `make run-dev`.

## E14 Desktop Groundwork
*Exit: graphical programs find the kernel interfaces they expect below a toolkit.* [W14]
- [x] E14.F01 As a user, I want more than 128 MiB of RAM, so that toolkits and their fonts fit.
- [x] E14.F02 As a user, I want a mouse (`/dev/input/event1`, `/dev/input/mice`), so that I can point and click.
- [x] E14.F03 As a porter, I want `select`, `getrandom`, `/dev/urandom`, `statx` and the other start-up calls, so that toolkits start without patches.
- [x] E14.F04 As a user, I want a real-time clock, so that files and programs see the real date.
- [x] E14.F05 As a porter, I want `mmap` of regular files, so that fonts map and a dynamic loader becomes possible.
- [x] E14.F06 As a porter, I want `AF_UNIX` sockets (pairs, names, abstract names, `SCM_RIGHTS`), so that an X server and its clients can talk.
- [x] E14.F08 As a porter, I want named datagram Unix sockets (`bind`, `connect` and `sendto` with an address on `SOCK_DGRAM`), so that `syslog` and other datagram clients reach their servers (W14-S07 left them `-EOPNOTSUPP`). [W23]
- [x] E14.F07 As a porter, I want the `KD*`/`VT_*` terminal calls, so that graphics programs can take and give back the screen.

## E15 Qt
*Exit: Qt widget programs run on `/dev/fb0` with keyboard and mouse.* [W15]
- [x] Static qtbase (Core, Gui, Widgets) for musl with `linuxfb` · [x] a syscall census of Qt on Linux · [x] QtCore, then pixels, then input on Burrow · [x] performance budgets · [x] `qtpad`, an editor for `/home`, and `make run-qt`.

## E16 X11 and GTK
*Exit: an X server with a window manager, then GTK programs.* [W16, then later]
- [x] E16.F01 As a user, I want an X server on the framebuffer (TinyX `Xfbdev`) with the console's keyboard and mouse, so that many programs can share the screen. [W16]
- [x] E16.F02 As a porter, I want the X libraries (Xlib, xcb, Xft, fontconfig, core fonts) static for musl, so that X programs build like the other ports. [W16]
- [x] E16.F03 As a user, I want pseudo-terminals (`/dev/ptmx`, `/dev/pts`), so that terminal emulators can run a shell. [W16]
- [x] E16.F04 As a user, I want dwm, st and dmenu started by `startx`, so that I have a tiling desktop. [W16]
- [x] E16.F05 As a user, I want Doom in an X window, so that games and the desktop mix. [W16]
- Later: the 1.20-branch kdrive `Xfbdev` (XKB, XInput 2: GTK3 needs XInput 2) · GTK3 · Qt's `xcb` platform (all three done in E29, W32: Xorg 21.1 in place of kdrive) · MIT-SHM (needs E18).

## E17 Networking
*Exit: user programs on Burrow talk TCP/IP to the host and the internet.* [W17]
- [x] E17.F01 As a user, I want a network card (e1000) driven from Go, so that Burrow can send and receive frames. [W17]
- [x] E17.F02 As a user, I want TCP/IP in the kernel (gVisor's `tcpip`, pinned), so that Burrow speaks IPv4 and IPv6. [W17]
- [x] E17.F03 As a porter, I want `AF_INET`/`AF_INET6` sockets with Linux semantics, so that wget, Go's `net/http` and servers work unchanged. [W17]
- [x] E17.F04 As a user, I want names (`/etc/resolv.conf`, `/etc/hosts`) and DNS, so that programs reach hosts by name. [W17]
- Later: DHCP (W23) · virtio-net (W23) · a browser, ssh (dropbear) and TLS for C programs (mbedTLS): E21, W24.

## E18 Foundations for bigger programs
*Exit: big programs start fast, share memory, and share code.* [W18]

- [x] E18.F01 As a user, I want fork to share memory until a write (copy-on-write), so that forking a big program is cheap. [W18]
- [x] E18.F02 As a user, I want `execve` to read a program's pages as they are touched, so that big programs start fast. [W18]
- [x] E18.F03 As a porter, I want shared memory (`MAP_SHARED`, `/dev/shm`, `memfd_create`, SysV `shm*`), so that programs and the X server share buffers. [W18]
- [x] E18.F04 As a porter, I want dynamic linking (`PT_INTERP`, musl's loader, `dlopen`), so that programs share code and load plugins. [W18]
- [x] E18.F05 As a user, I want sound: an AC'97 card, `/dev/dsp` with OSS's interface, and Doom's sound effects, so that programs and games are heard. [W22-S02, S03]
- [x] E18.F06 As a user, I want an absolute pointer (QEMU's virtio tablet) that X, Qt and paint follow, so that the pointer is where the host's is, with no grab (PIT-32). [W22]
- [x] E18.F07 As a kernel dev, I want a virtio 1.0 PCI transport (capabilities, feature negotiation, split virtqueues) and shared interrupt lines, so that virtio devices (input now, block and network later) share one tested driver core. [W22]
- Later: shared Qt and X libraries · music (Doom's MIDI through an OPL emulator) · recording · `/dev/mixer`.

## E19 A multi-user Unix
*Exit: people log in, files have owners and permissions, links work, and a Unix file system keeps it all.* [W19]

- [x] E19.F01 As a user, I want ext2 disks read and written (checked by `e2fsck`), so that files keep owners, modes and links across reboots. [W19]
- [x] E19.F02 As a porter, I want user and group ids with the `set*id` calls and set-user-id programs, so that `su`, `login` and servers that drop privileges work. [W19]
- [x] E19.F03 As a user, I want permissions checked on every path, `open` and `execve`, so that one user cannot change another's files. [W19]
- [x] E19.F04 As a porter, I want symbolic and hard links with Linux's path rules (`ELOOP`, `O_NOFOLLOW`, `..` after a link), so that install scripts and build tools work unchanged. [W19]
- [x] E19.F05 As a user, I want to boot from an ext2 root disk to a `login:` prompt and manage users with `passwd` and `adduser`, so that Burrow is a multi-user system. [W19]
- Later: ext3/ext4 (journal, extents) · ACLs and extended attributes · capabilities · `/proc` (W23) · ssh (dropbear, with E17).

## E20 /proc and virtio devices
*Exit: the tools that look inside a Unix work, and disks and the network run on virtio.* [W23]

- [x] E20.F01 As a user, I want `/proc` (processes, their descriptors, maps and links, memory, CPUs, mounts), so that busybox `ps`, `free`, `tty`, `df` and `mount` and Go's `os.Executable` work unchanged. [W23]
- [x] E20.F02 As a user, I want CPU time counted per thread (`times`, `getrusage`, `/proc/stat`), so that `top` and `time` show where the CPUs went. [W23]
- [x] E20.F03 As a user, I want virtio-blk disks behind `block.Device`, so that the root and home disks use QEMU's paravirtual bus. [W23]
- [x] E20.F04 As a user, I want a virtio-net card behind `netdev.Device`, so that the network uses QEMU's paravirtual card. [W23]
- [x] E20.F05 As a user, I want DHCP in the kernel (`eth0 dhcp` in `/etc/net.conf`), so that Burrow takes its address from the network. [W23]
- [x] E20.F06 As a porter, I want named datagram Unix sockets and SysV semaphores, so that `syslogd` and `logger` work (E14.F08). [W23]
- Later: `/sys` · `AF_PACKET` (`udhcpc`, `tcpdump`) · network offloads and multiqueue · MSI-X · `ptrace` and `/proc/<pid>/mem`.

## E21 Remote access and the web
*Exit: Burrow is reached and worked from over the network: ssh in and out, TLS for C programs, a graphical browser.* [W24, done: M24]

- [x] E21.F01 As a porter, I want TLS for C programs (mbedTLS, a CA bundle; busybox `wget` and `curl` over HTTPS), so that C ports fetch `https://` and check certificates. [W24]
- [x] E21.F02 As a user, I want an ssh server (dropbear) with passwords, keys, interactive sessions and `scp`, so that I log in to Burrow from the host. [W24]
- [x] E21.F03 As a user, I want an ssh client (`dbclient`) on Burrow, so that I log in from Burrow to other machines. [W24]
- [x] E21.F04 As a user, I want a graphical browser (NetSurf on X) that renders HTML, CSS and images and follows links, so that I read the web on the desktop. [W24]
- [x] E21.F05 As a user, I want the browser to load `https://` pages and refuse bad certificates, so that it is safe to point at real sites. [W24]
- Later: OpenSSH and SFTP · ssh port and X forwarding · NetSurf on `/dev/fb0` without X · JavaScript · a CA store kept current.

## E22 Cheaper round trips
*Exit: a system call and a wake-up cost a fraction of what they did in W24, measured step by step; clock reads need no call.* [W25, done: M25 (the blocking paths not twice as fast: R-09)]

- [x] E22.F01 As a kernel dev, I want each step of a system call's round trip timed (a latency program on Linux and Burrow, TSC stamps along one request), so that every change says which step it shortened. [W25-S01]
- [x] E22.F02 As a porter, I want a vDSO (`clock_gettime`, `gettimeofday`, `time`, `getcpu` from a page the kernel keeps current), so that programs read the clock without a system call. [W25-S02]
- [x] E22.F03 As a user, I want the dispatcher's path short (answer and wait in one crossing, a goroutine per thread, non-blocking calls answered at once), so that every program's calls are cheaper. [W25-S03]
- [x] E22.F04 As a user, I want a blocked call woken at once (no tick's wait, no costly select), so that pipes, sockets and ssh are fast and background jobs progress (BUG-0033). [W25-S04]
- [x] E22.F05 As a user, I want to run the desktop as myself on the ext2 root (a set-user-id X server, the disks' environment in login sessions), so that the desktop is not root's alone. [W25-S05]
- Later: per-CPU run queues · an I/O APIC · a tickless timer · KVM numbers beside TCG's.

## E23 Booting from UEFI
*Exit: Burrow boots from UEFI firmware as well as from a BIOS, with the screen from GOP and the machine described by the firmware.* [W26]

- [x] E23.F01 As a user, I want a Burrow disk that UEFI firmware boots (a GPT disk with an EFI system partition and a loader the firmware runs), so that machines without a BIOS can start it. [W26-S01]
- [x] E23.F02 As a kernel dev, I want the memory map and the ACPI tables from the firmware, and the payloads read from the boot partition with their CRCs, so that the nucleus gets the same `boot_info` on both paths. [W26-S02]
- [x] E23.F03 As a kernel dev, I want the loader to leave the firmware's boot services and start the nucleus on any CPU count, so that everything above the loader is unchanged. [W26-S03]
- [x] E23.F04 As a user, I want the screen GOP sets, at the size the image asks for, so that the console, Doom and X draw under UEFI. [W26-S04]
- [x] E23.F05 As a user, I want the demos on UEFI and an image to write to a USB stick, with a guide to what a real PC still lacks, so that I can try Burrow outside QEMU. [W26-S05]
- Later: the devices of a real PC (E24, W27) · Secure Boot · runtime services · a boot menu.

## E24 A real PC's devices
*Exit: Burrow boots from a USB stick on a machine with no legacy devices and runs the desktop with USB input and modern disks.* [W27]

- [x] E24.F01 As a kernel dev, I want interrupts through the I/O APIC and MSI, so that devices interrupt on machines without a usable 8259 path. [W27-S01]
- [x] E24.F02 As a user, I want SATA (AHCI) and NVMe disks, and partitions found on every disk, so that Burrow reads the disks a real PC has. [W27-S02]
- [x] E24.F03 As a user, I want USB keyboards and mice (xHCI, HID), so that I can use a PC with no PS/2 ports. [W27-S03]
- [x] E24.F04 As a user, I want USB storage, so that the stick Burrow boots from also holds its root and data volumes. [W27-S04]
- [x] E24.F05 As a tester, I want one stick image that boots q35 and a real PC, a smaller initrd-only image, and a report of what the kernel found, so that a real machine's result comes back as one photo or file. [W27-S05]
- Later: more of a real PC (E25, W28) · Realtek and newer Intel network cards · an AML interpreter · Wi-Fi.

## E25 More of a real PC
*Exit: on `q35` with its own devices, Burrow boots from a stick behind a USB hub, is on the network over the e1000e, plays sound through HD Audio, and reboots and powers off by ACPI.* [W28]

- [x] E25.F01 As a user, I want the Intel 82574L (e1000e) network card, so that `q35` and PCs with that card are on the network. [W28-S01]
- [x] E25.F02 As a user, I want USB hubs, so that keyboards, mice and sticks plugged into a hub, a monitor or a dock are found. [W28-S02]
- [x] E25.F03 As a user, I want Intel HD Audio, so that Doom and `/dev/dsp` play sound on a PC without an AC'97. [W28-S03]
- [x] E25.F04 As a user, I want power-off and reboot to work on firmware that is not QEMU's (ACPI mode, `\_S5` in an SSDT, the FADT's reset register), so that Burrow can turn a real PC off and restart it. [W28-S04]
- [x] E25.F05 As a tester, I want one `q35` boot with every one of these devices and a report with no desktop device left without a driver, so that the next real machine has the best chance. [W28-S05]
- Later: Realtek r8169 and Intel I210/I219 cards · EHCI/OHCI/UHCI · USB audio · HDMI audio and microphones · suspend.

## E26 Python
*Exit: CPython runs scripts, its REPL, threads and processes, sockets and TLS, venv and pip on Burrow, and passes its own regression tests for what Burrow serves.* [W29]

- [x] E26.F01 As a user, I want CPython 3.14 on a disk of its own, with its system calls taken on the host first, so that Python scripts and the interpreter run on Burrow. [W29-S01, S02]
- [x] E26.F02 As a kernel dev, I want CPython's own regression tests run on Burrow against the same build on Linux, so that every difference is a bug found or a gap named. [W29-S03]
- [x] E26.F03 As a user, I want Python's sockets, servers, `asyncio` and `ssl`, so that Python programs fetch and serve over TCP and TLS. [W29-S04]
- [x] E26.F04 As a user, I want Python's full REPL, `multiprocessing` on every CPU, and `venv` with pip installing a wheel offline, so that I work in Python on Burrow as on Linux. [W29-S05]
- [x] E26.F05 As a user, I want one session that shows all of it and benchmarks beside the host's, so that Python on Burrow is a demo with numbers. [W29-S06]
- Later: `ctypes` and C extensions through a dynamic build · building extensions on Burrow (E27) · `tkinter` · `curses` and `readline` · pip from PyPI · numpy.

## E27 A native toolchain
*Exit: GCC, binutils and make run on Burrow and build C and C++ programs against musl, so ports and extensions can be built in place.* [W30, done]

- [x] E27.F01 As a porter, I want GCC, binutils and make on a disk of their own, with their system calls taken on the host first, so that C and C++ programs are compiled on Burrow. [W30]
- [x] E27.F02 As a porter, I want a port built on Burrow with `make -j` on every CPU, so that the compiler's fork, exec and file storms are proved. [W30]
- [x] E27.F03 As a user, I want Python C extensions built on Burrow, so that pip can install packages with C code (E26's later list). [W30]
- Later: GDB · a dynamic toolchain · Rust.

## E28 Node.js and npm
*Exit: Node.js runs with its JIT, serves and fetches over HTTP and TLS, passes its own tests for what Burrow serves, and npm installs packages, native addons included.* [W31, done]

- [x] E28.F01 As a user, I want Node.js on a disk of its own, with its system calls taken on the host first (`--jitless` before the JIT), so that JavaScript runs on Burrow. [W31]
- [x] E28.F02 As a kernel dev, I want V8's JIT pages (`mprotect` to and from `PROT_EXEC`) and large `PROT_NONE` reservations served, so that Node runs at full speed. [W31]
- [x] E28.F03 As a kernel dev, I want Node's own tests run on Burrow against the same build on Linux, so that every difference is a bug found or a gap named. [W31]
- [x] E28.F04 As a user, I want `http`/`https` servers and `fetch` with a CA bundle, so that Node programs serve the host and fetch over TLS. [W31]
- [x] E28.F05 As a user, I want npm installing from a local registry, native addons built by node-gyp with E27's compiler, so that npm works as on Linux. [W31]
- Later: npm from the public registry.

## E29 GTK
*Exit: the newer X server, the GTK3 stack, and GTK programs in dwm windows.* [W32, done]

- [x] E29.F01 As a user, I want the 1.20-branch kdrive `Xfbdev` (done as Xorg 21.1: kdrive has no `Xfbdev` after 1.2) with XKB and XInput 2, so that toolkits that need them run, with dwm, st, NetSurf and Doom in X as before. [W32]
- [x] E29.F02 As a porter, I want glib, freetype, fontconfig, harfbuzz, cairo, pango and gdk-pixbuf for musl, each with its census, so that GTK and other ports build on them. [W32]
- [x] E29.F03 As a user, I want GTK3 programs in dwm windows, a code editor among them, so that GTK applications port to Burrow. [W32]
- [x] E29.F04 As a user, I want Qt's `xcb` platform beside GTK, so that Qt programs run in X windows too (optional; E16's later list). [W32]
- Later: Geany is E34.F03 (the user's pick of the small GTK programs, 2026-11-25; others such as Mousepad, Galculator, LXTerminal or mtPaint only if wanted) · Firefox (needs GTK3) · GTK4 · SDL2 and the emulators on it are E40 (W40) · QEMU on Burrow (glib from E29, TCG's code pages as V8's in E28; Burrow booting inside Burrow).

## E33 A file cache
*Exit: files read from the disk once and shared by every process that maps them, writes reaching the disk in the background in blocks, and a cache that yields to programs under memory pressure.* [W33, done]

Why: GTK programs start eight to ten times slower than on the host because their shared libraries are read and copied from ext2 at every start (PIT-127, RISKS R-13; Node and Python the same, PIT-112), and every write rewrites a whole file from a copy in the kernel's memory, capped at 256 MiB (R-11, BUG-0040).

- [x] E33.F01 As a user, I want a file's pages read once and kept in memory, so that the second start of a program reads nothing from the disk. [W33]
- [x] E33.F02 As a user, I want programs and libraries mapped from the cache's pages, shared by every process, so that starting a program costs mappings, not copies. [W33]
- [x] E33.F03 As a user, I want writes to go into the cache and reach ext2 in blocks in the background (FAT whole files, as now; decided 2026-11-25), so that writing many or big files is fast and has no size cap but the disk's (R-11 step 1). [W33]
- [x] E33.F04 As a user, I want the cache to give its memory back when programs need it, so that a big program runs beside a full cache and the out-of-memory killer comes last. [W33]
- Later: writable shared file mappings (`MAP_SHARED` with `PROT_WRITE`, `msync`; decided 2026-11-25: when a census or a port asks) · block-level writes on FAT, and FAT's table waiting for the 5 s sync as ext2's metadata does (measured 2026-11-25 on an Athlon 200GE from a USB stick: 64 MiB written at 0.5 MiB/s, 2000 small files created in 324 s and removed in 263 s; a low priority, ext2 is the file system to use) · a journal (E31) · swap · `O_DIRECT`.

## E34 Developer tools
*Exit: git, Neovim and Geany on Burrow, and a change cloned, edited, built, committed and pushed in one boot.* [W34, done]

- [x] E34.F01 As a developer, I want git over HTTPS and ssh, so that I clone, commit and push from Burrow. [W34]
- [x] E34.F02 As a developer, I want Neovim on the console and in st, so that I edit as I do on Linux. [W34]
- [x] E34.F03 As a developer, I want Geany building and running C with Burrow's GCC, so that there is a graphical IDE. [W34]
- [x] E34.F04 As a developer, I want tmux, fzf, ripgrep and fd, so that the terminal works as mine does on Linux. [W34]
- Later: Emacs · LSP servers · lazygit · universal-ctags · the user's own Deca Editor (a C code editor with Win32 and GTK front ends, a cut-down Cursor-like editor) over the GTK stack, once its source is in version control (the user, 2026-11-25) · the user's own C3 Code (c3code.vortixwave.com), an agentic coding harness in C: its Linux server and its TUI first (a terminal program over ssh or in st), the GTK front end when it exists (the user, 2026-11-25).

## E35 Debugging and building on Burrow
*Exit: strace and gdb (a milestone of its own) on Burrow over a real `ptrace`, and cmake, ninja and pkgconf building C and C++ projects in place.* [W35, planned (the user, 2026-11-26): ptrace, strace, then gdb as M35; cmake, ninja and pkgconf may follow]

Why: a port that fails on Burrow is debugged today by reproducing it on the host; `strace` and `gdb` on Burrow would serve every later port. The nucleus already hands Go a stopped thread's registers (`nu_uthread_regs`), so `ptrace` starts from there.

- [x] E35.F01 As a kernel dev, I want `ptrace` (attach, stop, registers, memory, system-call stops, single step), so that debuggers and tracers run on Burrow.
- [x] E35.F02 As a developer, I want strace on Burrow, so that a failing program's system calls are traced where it fails.
- [x] E35.F03 As a developer, I want gdb on Burrow: break, single-step, backtrace and inspect a C program and a threaded one (registers with the FPU and AVX state, another process's memory, threads appearing and leaving, `-g` builds from Burrow's GCC), so that native programs are debugged in place. (A milestone of its own: the base for later debugging and reverse-engineering work; the user, 2026-11-25.)
- [ ] E35.F04 As a porter, I want cmake, ninja and pkgconf on Burrow, so that projects that do not use plain make build in place.


## E36 Managed runtimes: Java and .NET
*Exit: a JVM and .NET run, compile and serve on Burrow, from the official musl builds.* [pencilled in (the user, 2026-12-05): F01 in W44's groundwork (done), Java (F02) as W45 (planned 2026-12-06: `docs/04-plan/waves/WAVE-45-java.md`; done 2026-12-08), .NET (F03) as W47 after E45's bash wave (the user, 2026-12-07), W48 after E46's ext2 wave (the user, 2026-12-10; planned 2026-12-11); F04 done as W43]

Why: two more languages people use, and both shapes are known: OpenJDK has supported musl since JDK 16 (Alpine; Adoptium ships musl builds), .NET is MIT-licensed with an official `linux-musl-x64` target, and Burrow runs dynamic musl programs (W18) with a JIT, many threads and big reservations proved by Node (W31). The prebuilt tarballs on a disk of their own, not built from source.

- [x] E36.F01 As a kernel dev, I want a page fault delivered to a program's SIGSEGV handler with the fault address and registers it may change before resuming, so that runtimes that use faults (HotSpot's null checks and safepoint polls, CoreCLR's NullReferenceException) work. (The shared hard part: whichever runtime comes first does it.) [moved into E43, W44]
- [x] E36.F02 As a developer, I want the full JDK 25 (Temurin for musl) running, `javac`, `jshell` and Maven building offline on Burrow, every collector, HTTPS out and a server the host fetches from, a Swing program in dwm, and OpenJDK's own jtreg tests from a list chosen for kernel reach compared case by case with the host, so that Java programs run and the JVM tests the kernel. (Decided 2026-12-06: Temurin binaries with Adoptium's test image, not an OpenJDK build; Maven, not Gradle; Swing in the wave's last slices.) [W45, done 2026-12-08]
- [x] E36.F03 As a developer, I want the .NET SDK running `dotnet new`, `build` and `run` on Burrow with packages from a local NuGet folder, and a Kestrel server the host fetches from, so that C# programs run. (Needs a shared OpenSSL 3 for HTTPS, ICU or invariant globalization, telemetry off; W^X double mapping over memfd, or `DOTNET_EnableWriteXorExecute=0`. Decided 2026-12-11: dotnet/runtime's library tests built from the release tag and compared with the host's, ICU on the disk, PowerShell, F# and an Avalonia program in dwm in the wave.) [W48, planned 2026-12-11: `docs/04-plan/waves/WAVE-48-dotnet.md`]
- [x] E36.F04 As a developer, I want the Go toolchain on Burrow (the official linux-amd64 release, static Go binaries, on a `GODATA` disk at `/opt/go`, `CGO_ENABLED=0`), its census, and `go build`, `go test` and `go vet` on a small module compared with the host's, so that Go programs are built on Burrow; then Burrow's own Go kernel (`kernel/cmd/kernel`, vendored) built on Burrow and matching the host's build byte for byte. About one to three slices, the cheapest language here: nothing to build, no C toolchain. (Watch: `flock` is granted, not kept, so two `go` commands sharing the build cache may need real locks; modules offline with `-mod=vendor` or from a local proxy on the host, like W31's npm registry; BUG-0104's fault cost slows builds. Added 2026-11-26.) [W43]
- Later: Maven or Gradle offline · building either runtime from source.

## E37 Reverse engineering
*Exit: binaries taken apart on Burrow with the tools a reverser uses on Linux: radare2 and a graphical front end, Ghidra, binwalk, a debugger with reversing plugins, the disassembly and emulation libraries under them, and the kernel help they want (core dumps, `/proc/<pid>/mem`).* [later, unscheduled (the user, 2026-11-25); needs E35 (`ptrace`, gdb) for the live parts and E36 (Java) for Ghidra]

Why: after gdb (E35.F03) this is the next use of debugging on Burrow; and reversing Burrow's own programs, the ports and the firmware images of the real PCs it runs on is a good test of the system. Ordered by what each needs, cheapest first:

- [ ] E37.F01 As a reverser, I want the static toolkit (binutils' `objdump`/`readelf`/`nm` from GCCDATA, `file` with libmagic, `strings`, `xxd`, hexyl; capstone, keystone and unicorn as libraries; YARA; checksec and UPX), so that a binary is identified, disassembled and scanned without running it. (Small: plain C, and Rust cross-built on the host.)
- [ ] E37.F02 As a reverser, I want radare2 (C, few dependencies): analysis, visual mode and graphs in the terminal, and its debugger once `ptrace` is in (E35.F01), so that one tool does static and live work on the console or over ssh.
- [ ] E37.F03 As a reverser, I want a graphical front end over it: Cutter (Qt over rizin) or Iaito (Qt over radare2) on the static Qt with its xcb platform (W32-S05), with Qt's SVG module added, so that graphs and the decompiler view run in dwm windows.
- [ ] E37.F04 As a reverser, I want binwalk (version 3, Rust, cross-built static) with its extractors (`unsquashfs`, `7z`, `cpio`, `lzop`, `sasquatch`), so that firmware images (the real PCs' UEFI images among them) are scanned and unpacked on Burrow.
- [ ] E37.F05 As a reverser, I want gdb with reversing plugins (GEF or pwndbg over gdb's Python), plus `ltrace` and pwntools and ROPgadget in a venv (PYDYN, E27), so that exploitation-style debugging works as on Linux. (After E35.)
- [ ] E37.F06 As a reverser, I want Ghidra on Burrow: headless analysis first, then its Swing interface on Xorg (AWT over the X client libraries the GTK stack built), with its decompiler's native helper rebuilt for musl, so that the main free decompiler runs here. (After E36's JDK; it wants about 4 GiB of RAM.)
- [x] E37.F07 As a kernel dev, I want core dumps (an ELF core file of a process killed by a signal, `RLIMIT_CORE`, `/proc/sys/kernel/core_pattern`) and `/proc/<pid>/mem`, so that a crash on Burrow, a real PC's above all, is examined afterwards in gdb or radare2.
- Later: Java and Android reversing after E36 (jadx, Recaf, Bytecode Viewer) · .NET reversing (ILSpy over Avalonia) · angr (Python with z3 and unicorn) · Frida · RetDec (LLVM, heavy) · ImHex (needs OpenGL, which Burrow lacks).

## E38 Screen recording
*Exit: videos of Burrow's screen made on Burrow, of the console, of X sessions and of terminals, on QEMU and on a real PC.* [later, unscheduled (the user, 2026-11-25)]

Why: demos and bug reports from a real PC, where QEMU's screendumps do not reach; and a heavy, real workload (reading the framebuffer, encoding video, writing big files) for the scheduler, the page cache and ext2's writes.

- [ ] E38.F01 As a user, I want FFmpeg on Burrow (static for musl; its built-in encoders, and libvpx for WebM), with its `fbdev` and `x11grab` inputs (MIT-SHM, W18), so that the screen is recorded to a file and videos are converted.
- [ ] E38.F02 As a user, I want `burrowrec`, a small recorder of `/dev/fb0` (mapped, so the console and fbdev programs like Doom are recorded too) at a chosen rate into a raw or Y4M file FFmpeg encodes afterwards, so that a recording costs little while it runs, which a real PC without a fast encoder needs.
- [ ] E38.F03 As a user, I want a graphical recorder in X (SimpleScreenRecorder, Qt, over the xcb Qt of W32-S05), with a region or window chosen and a hotkey to start and stop, so that desktop demos are recorded from dwm.
- [ ] E38.F04 As a user, I want terminal sessions recorded as text (asciinema over Python and a pty, or ttyrec), so that console and ssh work is replayed or shared small.
- Later: sound in recordings (needs capture on the AC'97 and HD Audio cards, which Burrow only plays on) · GIFs for the docs · streaming over the network.

## E39 USB phone tethering
*Exit: a real PC with no network cable gets online through a phone plugged into USB, with DHCP from the phone, as on Windows and Linux.* [W42, next after W41 (the user, 2026-12-01); added 2026-11-25 (the user: the test PCs have onboard Ethernet but no cables, only Wi-Fi; tethering is the middle ground before real Wi-Fi)]

Why: the real PCs' onboard Ethernet has no cable to plug into, and a Wi-Fi driver is two waves or more (by chip). A phone sharing its connection over USB looks to Burrow like a USB network card, on the xHCI and USB stack W27 and W28 built (bulk transfers, hubs, hot-plug), with DHCP from W23.

- [x] E39.F01 As a user, I want the USB CDC network classes (CDC-ECM and CDC-NCM) as `ethN` in `kernel/netdev`, so that phones and adapters that use the standard classes work. QEMU's `usb-net` device tests it.
- [x] E39.F02 As a user, I want RNDIS (Microsoft's protocol over USB, what most Android phones use for tethering; the user's phone is Android, 2026-11-25, so this is the feature that matters most), so that an Android phone shares its connection.
- [x] E39.F03 As a user, I want the phone plugged in and pulled out while Burrow runs (hot-plug, a new lease on each plug), and `net` and the hardware report to show it, so that it behaves as on a laptop.
- [ ] E39.F04 As a user, I want it proved on a real PC (an E73 or the AMD A10) with the user's own phone: ssh in, wget and git over HTTPS, pip and npm, so that the real PCs are online.
- Later: iPhone tethering (Apple's own protocol, `ipheth`, needing the phone's trust pairing) · USB Ethernet adapters (Realtek RTL8153) · real Wi-Fi by chip (a TP-Link dongle: AR9271 is the open, easier one; Realtek ones are harder) with WPA2 through `wpa_supplicant`.

## E40 SDL and emulators
*Exit: SDL2 in X windows and on the console with sound, gamepads and software OpenGL, and DOSBox Staging, ScummVM, Amiberry and 86Box running free content on it.* [W40, done 2026-12-01 (the user, 2026-11-29: a gap wave off the server track; SDL2 on X11 and a Burrow console driver, all four emulators, free content only in the tests, USB gamepads, Mesa's software OpenGL and an SDL game or two); `docs/04-plan/waves/WAVE-40-sdl-emulators.md`]

Why: E29's later list named SDL2 and the emulators; they are the programs people run for fun on a small OS, and a hard workload of their own (timing paced by audio, recompilers under W^X, large surfaces drawn every frame).

- [x] E40.F01 As a porter, I want SDL2 and its satellite libraries in X11 and on the console (`/dev/fb0`, evdev), with OSS sound, so that SDL programs run in dwm and full-screen.
- [x] E40.F02 As a player, I want USB gamepads as Linux's evdev and joydev devices, and `/dev/uinput`, so that SDL's controllers and the emulators' joysticks work and tests can make a pad.
- [x] E40.F03 As a player, I want OpenGL in software (Mesa's llvmpipe and softpipe over GLX), so that programs and emulator outputs that want GL run.
- [x] E40.F04 As a player, I want SDL games (Chocolate Doom with its music, OpenTyrian), so that SDL's first users play on Burrow.
- [x] E40.F05 As a player, I want DOSBox Staging, ScummVM, Amiberry with AROS and 86Box with a free BIOS, so that DOS, adventure, Amiga and old-PC software runs on Burrow.
- Later: SDL3 · MAME, VICE, RetroArch · FluidSynth and Munt with their sound fonts and ROMs · force feedback · a user's own ROM disk for interactive runs · GPU acceleration (virtio-gpu, virgl).

## E41 Intel graphics
*Exit: OpenGL drawn by the GPU on a real PC: Mesa's own driver for the ThinkCentre E73's Intel graphics running on Burrow over Linux's DRM interface.* [(the user, 2026-12-01); planned for W61 with E72 (the owner, 2026-12-31): `docs/04-plan/waves/WAVE-61-bare-metal.md`, eleven slices, tried on a real Gen9 chip in the test box before the E73]

Why: every pixel Burrow draws today is the CPU's (Mesa's llvmpipe since W40), so OpenGL programs, the emulators' GL output and anything composited are slow on a real PC. Of the test PCs' GPUs, the E73's Intel graphics (Haswell, Gen7.5; to be confirmed from its hardware report) is the easiest real driver: Intel publishes its programming manuals, it needs no firmware blobs, and Mesa's `crocus` already drives it from user space, so Burrow writes only the kernel half. The A10 PRO's and Athlon's Radeons (Mesa's `radeonsi`) need signed firmware and a far larger kernel driver; NVIDIA's (none in the test bed) is harder still.

- [x] E41.F01 (W61-S03, S04) As a kernel dev, I want Linux's DRM device and its common ioctls (`/dev/dri/card0` and `renderD128`, version, capabilities, GEM buffer objects, mmap of them, dumb buffers, PRIME descriptors), so that libdrm and Mesa find a GPU the Linux way.
- [ ] E41.F02 (W61-S06, S07, S08; written, the Gen7.5 half not run on the chip yet) As a kernel dev, I want the i915 kernel half for Gen9 and Gen7.5 (the GTT, buffer placement and caching, the render ring, `execbuffer2` with relocations, fences and waits, context creation), so that Mesa's `iris` and `crocus` submit work and it runs. (The bulk. QEMU has no Intel GPU model: Gen9 is tested on the test box's own chip lent to QEMU, Gen7.5 on the E73 itself, with careful logging.)
- [ ] E41.F03 (W61-S03, S05, S09) As a kernel dev, I want kernel mode setting (KMS: connectors, CRTCs, planes, the native mode from the EDID through E32.F03's parser, page flips, modes changed while running, a second monitor), so that the screen is driven by the GPU and not by GOP's framebuffer. Intel's screen in W61-S09: the firmware's mode taken over with page flips; setting a mode there, a monitor plugged in later and a second picture stay open.
- [ ] E41.F04 (W61-S05, S07, S10; done on virtio-gpu and on the test box's Gen9 chip, the E73 itself waits for the owner's second sitting) As a user, I want glxgears, the emulators' OpenGL and Xorg's modesetting driver with glamor running on the E73's GPU, with numbers against llvmpipe, so that acceleration is measured.
- Later: the Radeons on the same DRM interface (`amdgpu` with its firmware) · modes set from nothing and a second monitor on Intel · video decoded by the chip · Vulkan.

## E43 Runtime groundwork
*Exit: the kernel work Java, .NET and Rust need, done once before any is ported: faults reported to handlers as Linux reports them, the three runtimes' census calls served or named, core dumps, and C programs doing each runtime's tricks passing on Burrow as on Linux.* [W44, done 2026-12-06 (the user, 2026-12-05: groundwork first, then W45 Java, W46 .NET, W47 Rust, pencilled in); `waves/WAVE-44-runtime-groundwork.md`]

Why: each big port so far found its kernel gaps one at a time in the middle of the port (Python 13 bugs, Node about 10). Finding the three runtimes' gaps together, from censuses on the host and small programs that copy their tricks, does the risky kernel work once and tested alone, and leaves the port waves shorter.

- [x] E43.F01 As a kernel dev, I want faults reported to a program's handler with Linux's `si_code`, `sigcontext` and the registers it changes taken on resuming (E36.F01), stack overflow onto `sigaltstack`, so that HotSpot, CoreCLR and Rust's runtime handle their own faults. [W44-S01]
- [x] E43.F02 As a kernel dev, I want the JDK, the .NET SDK and `rustc`/`cargo` censused on the host, so that every call they make is served or named with its wave before they arrive. [W44-S02]
- [x] E43.F03 As a kernel dev, I want what they ask of memory and threads (`membarrier`, huge `PROT_NONE` reservations, `madvise`, W^X double mappings, `getcpu`, cgroup limits read their way), so that they start and run. [W44-S03, S04]
- [x] E43.F04 As a kernel dev, I want core dumps gdb reads (E37.F07's cores, brought forward), so that a crashed runtime is examined afterwards, not rerun. [W44-S05]
- [x] E43.F05 As a kernel dev, I want `user/rtpatterns` and a trimmed JDK's `java -version` and Hello on Burrow, so that the groundwork is shown before W45. [W44-S06]

## E42 Rust on Burrow
*Exit: `rustc` and `cargo` run on Burrow, build real crates offline on every CPU, and run their tests against the host's results.* [W54 (the user, 2026-12-23), done: `docs/04-plan/waves/WAVE-54-rust.md`; before that after W52 (the user, 2026-12-18: E53 went first; Rust is still the next candidate); after W51, chosen then against the short groups (the user, 2026-12-16); first pencilled in (the user, 2026-12-05; renumbered 2026-12-07, 2026-12-10, 2026-12-13 and 2026-12-15): after W44 groundwork, W45 Java, W46 bash, W47 ext2 speed and W48 .NET]

Why: Rust is how much of today's command-line and systems software is written, and so far Burrow only runs Rust programs the host cross-built (ripgrep and fd in W34, netavark and aardvark-dns in W41). Building them on Burrow follows W43's shape for Go: an official release on its own disk, a pinned offline source of packages, and the host's results as the reference. It is a heavy workload too: `rustc` is a small program over a large shared driver library and LLVM, with many threads and much memory. About 6 slices:

- [x] E42.F01 As a developer, I want the official Rust release for `x86_64-unknown-linux-musl` (`rustc`, `cargo`, the standard library; pinned) on an ext2 `RUSTDATA` disk at `/opt/rust`, linking through GCCDATA's gcc, with its census under strace on the host, so that the toolchain starts on Burrow and every call it makes is served.
- [x] E42.F02 As a developer, I want `cargo new`, `build`, `run` and `test` working offline (`CARGO_HOME` in the home, `--offline`, `-j` on every CPU), so that small programs and their tests build on Burrow.
- [x] E42.F03 As a developer, I want crates from a pinned local registry the host serves (a sparse-index mirror, as W43's module proxy and W31's npm registry are) and from `cargo vendor`, so that projects with dependencies build without the internet.
- [x] E42.F04 As a developer, I want a real project (ripgrep or fd) built from source on Burrow, byte for byte the host's where `--remap-path-prefix` and the same flags allow, so that a large build proves the file system and the scheduler as W43's did.
- [x] E42.F05 As a developer, I want that project's own test suite run on Burrow against the host's results (a compare script and a skips file), so that differences are named, not guessed.
- [x] E42.F06 As a developer, I want a demo (the project built cold and warm, its tests, a crate from the registry, a program with a C dependency through `cc`) and a bench against the host's build times, so that the milestone is shown and held to a budget.
- Later: rust-analyzer in Neovim · building binwalk 3 and the server track's Rust tools on Burrow · building Rust itself from source on Burrow. Note: Rust programs report a stack overflow from their own SIGSEGV handler on the guard page, which E36.F01's fault delivery makes work; without it they still run, but an overflow is killed without the message.

## E44 Remote desktop (RDP)
*Exit: Burrow opens a Windows desktop over RDP, in a dwm window and full-screen on the console, or single Windows programs as their own windows (RemoteApp), with the clipboard, a shared folder and the remote sound.* [W49 (the user, 2026-12-13: the next wave after W48, before Rust: a browser over the network sooner than Firefox on Burrow; about 4-5 slices)]

Why: an RDP client lets Burrow reach any Windows machine and work on it, and with the console front end a Burrow stick becomes a thin client. It is cheap: FreeRDP 3 needs what earlier waves built (W29's OpenSSL, the X client libraries of `make x11` and the Xorg, GTK and SDL stacks, W40's SDL2 and `burrowfb`) and has OSS backends for sound out and in, and as a network client it should need little or nothing new from the kernel. It is also the stopgap for programs that only run on Windows, Microsoft Teams among them (Teams on Burrow itself waits for a modern browser and calls: Firefox ESR on GTK3, sound capture, a camera). About 4 slices:

- [x] E44.F01 As a user, I want FreeRDP (pinned; `xfreerdp` and `sdl-freerdp`) built against W29's OpenSSL and the existing X and SDL libraries onto the EMUDATA disk at `/opt/emu` (the user, 2026-12-14; `waves/WAVE-49-rdp.md`), with its census under strace on the host's Xvfb against FreeRDP's own server (`TestCensusRdp`), so that the client starts on Burrow and every call it makes is served.
- [x] E44.F02 As a user, I want `xfreerdp` in dwm to log in to an RDP server (a test server on the host in the smoke: FreeRDP's shadow server on Xvfb, or `xrdp` in WSL) with NLA, keys and clicks reaching it and its picture checked by pixel, a wrong password and an unknown certificate refused, so that I can use a Windows machine from Burrow.
- [x] E44.F03 As a user, I want the clipboard both ways, a Burrow folder shown as a drive (`/drive:`), the remote sound through OSS (recorded and checked with `checkwav.py`) and the window resized with the session, so that working remotely feels local.
- [~] E44.F04 As a user, I want `sdl-freerdp` full-screen on the console through `burrowfb` with no X, a bench of frame rate and input latency, `rdp` on `make run-unix` and the USB sticks, and a manual proof from the E73 to one of my Windows machines on the LAN (I sign in myself), so that the milestone is shown on real hardware.
- [x] E44.F05 As a user, I want single Windows programs through RemoteApp (`xfreerdp /app:`), each remote window its own X window that dwm tiles, focuses and tags, with floating rules for Windows' menus and dialogs, proved by hand against my own Windows Server (Session Host) or Windows Pro VM with unlisted programs allowed, so that a Windows program runs on the Burrow desktop as an app (as WinApps does on Linux). About half a slice on top of F01-F04; no open server speaks RemoteApp for an automated smoke. [the user, 2026-12-05]
- Later: H.264 through FFmpeg (Windows 10/11 prefers it; without it RemoteFX and FreeRDP's other codecs serve) · the microphone redirected (needs sound capture in the AC'97 and HD Audio drivers, shared with a calls wave) · USB headsets · an RDP server on Burrow (FreeRDP's shadow server on Xorg) so Windows connects to Burrow · a gateway (RD Gateway) for machines outside the LAN. Notes: only Windows Pro, Enterprise and Education accept RDP connections; an account set up for Windows Hello only must get a password for RDP; the smokes never connect to the host's own Windows session.

## E45 Bash and a GNU userland
*Exit: burrow logs in to bash, with GNU's tools ahead of busybox on `PATH`, and bash's and the GNU tools' own test suites pass on Burrow as on the host; busybox stays `/bin/sh` and the rescue toolkit.* [W46, pencilled in (the user, 2026-12-07: after W45 Java, before .NET and Rust; about 2-3 slices); planned 2026-12-08 in six slices (`docs/04-plan/waves/WAVE-46-bash-gnu.md`; the user: bash as the ext2 root's `/bin/bash`, the six GNU packages with tar, gzip and patch on DEVDATA, every package's own suite compared with the host's); done 2026-12-10]

Why: more functionality than busybox's applets give (bash's arrays, `[[ ]]`, process substitution and completion; `sort -V`, `find -printf`, `sed -z`, `grep -P`), scripts written for Linux that assume bash run unchanged (OpenJDK's DestroyTest wants `/bin/bash`, W45-S03), and bash's own test suite is a heavy test of the kernel's process handling: signals, process groups, job control, descriptor juggling, here-documents, `wait`. Cheap: the kernel already has job control and stops (W35), controlling terminals (W10, BUG-0117), `/dev/fd`-style links (BUG-0086), FIFOs (W29) and waits with signal masks (BUG-0069); the build reuses the ports' musl cross toolchain and W34's ncurses.

- [x] E45.F01 As a user, I want bash (pinned, static for musl, its bundled readline over W34's ncurses) on the ext2 root or DEVDATA, its census under strace on the host (`TestCensusBash`), a smoke (job control, `<(...)`, completion on the console and in st) and burrow's login shell set to it while `/bin/sh` stays busybox ash (every smoke's keys are typed against ash), so that I work in bash on Burrow. [W46-S01: on every ext2 root]
- [x] E45.F02 As a kernel dev, I want bash's own test suite (`tests/run-all`) on Burrow compared case by case with the host's run, the differences named or fixed, so that bash tests the kernel as git's and Node's suites did.
- [x] E45.F03 As a user, I want GNU coreutils, findutils, grep, sed, gawk and diffutils, and tar, gzip and patch (static for musl) in `/opt/dev/bin` ahead of busybox, with their own test suites compared with the host's, so that Linux scripts and habits work unchanged.
- Later: zsh · fish 4 (Rust, with the rustup toolchain of E42) · `chsh` and `/etc/shells` for other users' choices.

## E46 Fast small files on ext2
*Exit: creating, changing and removing small files on ext2 costs about what Burrow's memory file system costs, and every ext2 test still ends `e2fsck`-clean.* [W47 (the user, 2026-12-10: before .NET); planned the same day: `docs/04-plan/waves/WAVE-47-ext2-speed.md`; done 2026-12-11 (M47)]

Why: measured 2026-12-10 under KVM, about 90% of a small file's time on ext2 is synchronous metadata writes, three to five per file at about 2.3 ms each: 500 unlinks take 9.4 s on ext2 and 1.4 s in `/tmp`. Unpacks, builds, package installs and every port's test suite pay it (RISKS R-11).

- [x] E46.F01 As a kernel dev, I want each disk's commands counted in `/sys/block/<dev>/stat` and `/proc/diskstats` as Linux counts them, and `make fs-bench` timing small-file steps on ext2, `/tmp` and the host, so that a file system's cost is measured, not guessed. [W47-S01]
- [x] E46.F02 As a user, I want ext2's inode and directory blocks to wait in memory for the sync and reach the disk in sorted runs, so that small files are fast. [W47-S02]
- [x] E46.F03 As a kernel dev, I want the cost of one virtio-blk command explained and Burrow's share of it removed, so that every disk read and write is cheaper. [W47-S03]
- Later: a journal (E31.F03) · delayed allocation of file blocks · FAT's metadata the same way (E33's Later).

## E47 Burrow's manual: man pages for Burrow
*Exit: `man` works on the console and in st, every page reads as Burrow's (no stray mention of Linux), every system call the kernel serves has a section 2 page saying what Burrow does, and each page credits the text it was adapted from.* [W58: `docs/04-plan/waves/WAVE-58-manual.md`, eight slices; after W57 (the owner, 2026-12-29); first asked for on 2026-12-12]

Why: Burrow ships Linux programs and serves Linux's system calls, but where it differs (its own flags and errors, `pledge`, `unveil`, the NAT call, `/dev/audit`, svc, jails, kargs) nothing on the system says so; Linux's pages describe Linux. The licences of the Linux man-pages project, GNU's pages and the ports' own pages allow changed copies if the copyright and permission notices stay and the page says it was changed.

- [x] E47.F01 (W58-S01) As a user, I want `man`, `apropos` and `whatis` (mandoc, static for musl, its database built at image time), so that pages read on the console and in st without groff.
- [x] E47.F02 (W58-S07) As a user, I want the shipped programs' own pages (bash, GNU's tools, git, gcc, nvim, tmux, strace, gdb, podman, busybox's applets) on their disks with Burrow's header, footer and section names, a "BURROW NOTES" section where Burrow differs, and a colophon crediting the original page and its licence, so that every page is Burrow's and honest about its source.
- [x] E47.F03 (W58-S02 to S05) As a porter, I want a section 2 page for every system call in the kernel's tables, its skeleton generated from them (as `scripts/audit-tables.py` makes audit's) and its Burrow text written by hand (flags served, errors, how it differs, Burrow's own calls 0x4010-0x4012), and a check that fails when a call has no page, so that the manual follows the kernel.
- [x] E47.F04 (W58-S06) As a user, I want sections 4, 5, 7 and 8 for Burrow's own pieces (devices such as `/dev/fb0`, `/dev/audit`, `/dev/lattrace`; files such as `/etc/net.conf`, svc's and audit's; overviews such as `burrow(7)`, `audit(7)`, `jails(7)`; `svc`, `jail`, `auditctl`, `burrow-oci`, the console's commands, kargs), converted from `docs/06-guides` and the architecture docs by a script, so that the docs stay the one source.
- [x] E47.F05 (W58-S02, S08) As a kernel dev, I want a lint (as `keyslint`) that fails on "Linux" or "GNU/Linux" outside an allowlist with a reason per entry (the Linux ABI Burrow follows, programs that report `linux` themselves such as Python's `sys.platform` and Go's `GOOS`), and a smoke that renders `man 2 pledge` and `man 8 svc`, so that no unbranded page slips in with a port.
- Later: localised pages · an HTML copy of the manual on the docs site.

The ten epics E48-E57 below were added together (the user, 2026-12-13: "add all ten"), from a list of what would make Burrow a better daily driver. None has a wave yet; the slice counts are estimates.

## E48 Local time
*Exit: the clock shows the right local time from the network at every boot, in a time zone the user chose.* [W50 (the user, 2026-12-15: one "everyday basics" wave with E64 and E49, before Rust); about half a slice]

Why: Burrow's local time is UTC today (.NET's tests showed it in W48), and the clock comes only from the CMOS.

- [x] E48.F01 As a user, I want `/etc/localtime` and IANA's zoneinfo on every ext2 root (the tzdata W48 ships on DOTNETDATA), a zone chosen by `mkroot.py --tz` and changed by root with a small `tzset` tool, so that `date`, the desktop's clock and every runtime agree on local time.
- [x] E48.F02 As a user, I want busybox `ntpd` as an svc service that steps the clock at boot once the network is up and keeps it, and writes the CMOS clock back, so that a real PC's clock stays right.

## E49 Desktop basics for dwm
*Exit: a dwm session has copy and paste between programs, screenshots, a screen lock, notifications, a status bar and screen modes.* [W50 (the user, 2026-12-15, with E48 and E64); about 1-2 slices]

Why: small C programs over the X libraries `make x11` already builds, each a thing people reach for every day.

- [x] E49.F01 As a user, I want `xclip` and `xsel`, `maim` (screenshots of the screen, a window or a region) and `slock` (the screen locked until burrow's password, through `/etc/shadow`), bound to keys in dwm, so that I can copy, capture and lock. (W50-S03: `xshot` in place of maim and slop.)
- [x] E49.F02 As a user, I want `dunst` with `notify-send` (libnotify over D-Bus's session bus; dbus-daemon from the GTK stage) and `slstatus` in dwm's bar (clock, CPU, memory, network, volume), so that the desktop tells me what is happening.
- [x] E49.F03 As a user, I want `xrandr` against Xorg's fbdev driver (the modes the framebuffer offers) and `xset` for the keyboard's repeat, so that the screen and keys are set from the session.

## E50 Documents, pictures and files
*Exit: PDFs, images and a file manager on the desktop.* [W53 (E68) runs these programs from Alpine instead of porting them; a native port stays unscheduled (the user, 2026-12-13); about 1-2 slices]

- [ ] E50.F01 As a user, I want MuPDF (`mupdf` on X, `mutool`) and `zathura` with its MuPDF backend on the GTK stack, so that PDFs and EPUBs read on Burrow.
- [ ] E50.F02 As a user, I want `nsxiv` (and `feh` for wallpapers), so that photos and screenshots are viewed and browsed.
- [ ] E50.F03 As a user, I want `nnn` in a terminal and PCManFM on GTK3, with files opened by type through `xdg-open`, so that files are found, moved and opened without typing paths.

## E51 Video and music
*Exit: videos and music play with picture and sound, in X and on the console.* [W53 (E68) runs these programs from Alpine instead of porting them; a native port stays unscheduled (the user, 2026-12-13); about 2 slices; shares FFmpeg with E38]

- [ ] E51.F01 As a user, I want FFmpeg's libraries (dav1d, libvpx, opus, vorbis; the same build E38 uses) and `mpv` with its X11 (XShm), DRM-less framebuffer-through-SDL and OSS outputs, so that films and music play on Burrow.
- [ ] E51.F02 As a user, I want `mpv` checked by a smoke (a short free test clip: frames by pixel, its sound by `checkwav.py`) and benched (frames dropped at 720p under KVM), so that playback is known to keep up.

## E52 Office documents
*Exit: spreadsheets and word-processor documents open, change and save on Burrow, Microsoft's formats included.* [W53 (E68) runs these programs from Alpine instead of porting them; a native port stays unscheduled (the user, 2026-12-13); about 2 slices; LibreOffice stays later]

- [ ] E52.F01 As a user, I want Gnumeric (GTK3, goffice, libgsf) opening and saving `.xlsx`, `.ods` and `.csv`, so that spreadsheets work.
- [ ] E52.F02 As a user, I want AbiWord (GTK3) opening and saving `.docx`, `.odt` and `.rtf`, and printing to PDF, so that letters and documents work.
- Later: LibreOffice (far bigger: Java optional, a huge build).

## E53 Alpine's packages in a container
*Exit: `apk add` from Alpine's repositories installs a program into a container and it runs on Burrow, a graphical one in dwm through the X socket.* [W52, done 2026-12-21 (`docs/06-guides/ALPINE.md`); chosen after W51 (the user, 2026-12-18): `docs/04-plan/waves/WAVE-52-alpine-containers.md`, about 7 slices; added 2026-12-13]

Why: Alpine's programs are built for musl, as Burrow's are, and W41 runs Alpine containers under podman. With the X socket and sound shared into a container, thousands of programs come within reach without a port each, possibly a browser long before a native Firefox. The work is the kernel gaps each program's census finds.

- [x] E53.F01 As a user, I want a `burrow-apk` helper (a podman container from a pinned Alpine image with `/tmp/.X11-unix`, `/dev/dsp`, `/dev/shm` and the home bound in, as distrobox does on Linux) that installs and runs a package, so that Alpine's programs run beside Burrow's own.
- [x] E53.F02 As a user, I want a list of Alpine programs run through it by a smoke (a terminal one, a GTK one, a Qt one, one with sound), each census on the host first and any gap fixed or named, so that the route is proved and its limits known.
- [x] E53.F03 As a user, I want Firefox ESR from Alpine tried this way, with what works and what does not written down, so that the native Firefox port's priority is decided on facts.

## E54 Files across machines
*Exit: files copied, backed up and kept in sync with other machines and cloud storage from Burrow.* [W53 (E68) runs these programs from Alpine instead of porting them; a native port stays unscheduled (the user, 2026-12-13); about 2-3 slices]

- [ ] E54.F01 As a user, I want `rsync` (over dropbear's ssh), `rclone` and `restic` (Go, cross-built as fzf is), so that files go to other machines, OneDrive, Google Drive and S3, and backups are kept and restored.
- [ ] E54.F02 As a user, I want Syncthing (Go) as an svc service with its web page, so that folders stay in step with my other PCs.
- [ ] E54.F03 As a user, I want FUSE in the kernel (`/dev/fuse`, Linux's protocol, mounts by users through `fusermount3`) and `sshfs` over it, so that a remote machine's files appear as a folder; FUSE later serves other file systems (exFAT, NTFS-3G).

## E55 Mail and chat in a terminal
*Exit: email read, written and sent, and IRC and Matrix chat, from Burrow.* [W53 (E68) runs these programs from Alpine instead of porting them; a native port stays unscheduled (the user, 2026-12-13); about 1-2 slices]

- [ ] E55.F01 As a user, I want `aerc` (Go) or `neomutt` with `isync` and `msmtp` over the TLS libraries already ported, so that IMAP mail is read and SMTP mail sent.
- [ ] E55.F02 As a user, I want WeeChat with TLS and a Matrix plugin, so that chat works from st.
- Later: a graphical mail client (Claws Mail on GTK3).

## E56 Passwords and keys
*Exit: secrets kept encrypted on Burrow, and git commits signed.* [W53 (E68) runs these programs from Alpine instead of porting them; a native port stays unscheduled (the user, 2026-12-13); about 1-2 slices]

- [ ] E56.F01 As a user, I want GnuPG (gpg, gpg-agent with a curses pinentry) and `pass`, with git signing commits through gpg, so that passwords and keys are kept encrypted.
- [ ] E56.F02 As a user, I want KeePassXC on the Qt stack opening `.kdbx` databases, with its clipboard cleared after a delay, so that the same password file works on Burrow and my other machines.

## E57 Printing
*Exit: documents print from the command line and the desktop's programs to a network printer.* [W56 (the user, 2026-12-23): `docs/04-plan/waves/WAVE-56-everyday-pieces.md`; about 2 slices]

- [x] E57.F01 (W56-S07; printers by address, finding them by mDNS is later) As a user, I want CUPS as an svc service with driverless printing (IPP Everywhere and AirPrint printers found or named by address; `lp`, `lpstat`, its web page), checked against a virtual IPP printer on the host (`ippeveprinter`) that keeps what it is sent, so that printing works with no drivers.
- [x] E57.F02 As a user, I want printing from GTK programs (gedit, the E50 and E52 programs), MuPDF and Qt, so that every program's Print reaches the printer.
- Later: USB printers (the USB printer class) · scanning (SANE with eSCL).

The ten epics E58-E67 below were added together too (the user, 2026-12-13: "add all 10 to the backlog anyway"), a second list for a daily driver. None has a wave yet; the slice counts are estimates.

## E58 Sound in, USB headsets and webcams
*Exit: Burrow records sound from the AC'97 and HD Audio cards and from USB headsets, and shows a USB webcam's picture.* [(the user, 2026-12-13); W60 with E71, done 2026-12-31]

Why: three backlog items wait on capture (sound in screen recordings, E38; the microphone over RDP, E44; calls), and a headset or webcam is everyday hardware.

- [x] E58.F01 (W60-S04) As a user, I want OSS's `/dev/dsp` read side on the AC'97 and HD Audio cards (an input pin, a capture stream, `SNDCTL_DSP_*` for recording), checked by recording QEMU's audio input (a WAV the host feeds) and comparing it, so that a microphone works.
- [x] E58.F02 (W60-S06) As a user, I want the USB audio class (UAC1 and UAC2: isochronous transfers on the xHCI, a headset's playback and capture as another `/dev/dsp`), so that USB headsets work.
- [x] E58.F03 (W60-S07) As a user, I want UVC webcams as V4L2's `/dev/video0` (formats, `mmap`'d buffers, `VIDIOC_*`; MJPEG and YUYV), shown by `mpv av://v4l2:` (E51) or a small viewer, so that a camera works.

## E59 Bluetooth
*Exit: a USB Bluetooth dongle pairs keyboards, mice and headphones with Burrow.* [unscheduled (the user, 2026-12-13); about 3-4 slices]

- [ ] E59.F01 As a kernel dev, I want a USB Bluetooth adapter's HCI transport (the USB Bluetooth class: commands, events, ACL data) behind Linux's `AF_BLUETOOTH` HCI and L2CAP sockets and `/dev/rfkill`, so that BlueZ runs over it.
- [ ] E59.F02 As a user, I want BlueZ (`bluetoothd` as an svc service, `bluetoothctl`; D-Bus from the GTK stage) pairing a keyboard and a mouse through `/dev/uhid` into evdev, so that wireless input devices work.
- [ ] E59.F03 As a user, I want headphones over A2DP (BlueALSA's OSS-facing bridge or a small sink of our own feeding `/dev/dsp`'s output), so that sound plays wirelessly.

## E60 A package manager for Burrow's ports
*Exit: Burrow installs, upgrades and removes signed packages from a repository, without rebuilding disk images.* [unscheduled (the user, 2026-12-13); about 2-3 slices]

Why: each port today is a whole data disk built on the host; updating one means a new image.

- [ ] E60.F01 As a porter, I want the ports' build scripts to also emit packages (`.apk`, as Alpine's apk-tools reads them: a signed index, files with checksums, dependencies) into a repository directory, so that every port is installable on its own.
- [ ] E60.F02 As a user, I want `apk add`, `del`, `upgrade` and `search` (apk-tools, static for musl) over HTTPS from a repository the host or a web server serves, into `/opt` on the ext2 root, keys checked, so that programs come and go without a new image.
- [ ] E60.F03 As a user, I want a smoke that installs, upgrades (a newer version from the repository) and removes packages, refuses a badly signed one, and leaves `e2fsck` clean, so that the route is held.

## E61 exFAT and NTFS
*Exit: USB sticks, SD cards and Windows disks mount natively: exFAT read and write, NTFS read.* [W56 (the user, 2026-12-23): `docs/04-plan/waves/WAVE-56-everyday-pieces.md`; about 2 slices; native, not through E54's FUSE]

- [x] E61.F01 As a user, I want `kernel/fs/exfat` (allocation bitmap, up-case table, directory entry sets with their checksums, the FAT only for fragmented files) reading and writing, tested against `mkfs.exfat` and `fsck.exfat` as FAT32 is against dosfstools, and mounted by label like FAT and ext2, so that today's sticks and cards work.
- [x] E61.F02 As a user, I want `kernel/fs/ntfs` read-only (the MFT, resident and non-resident attributes, runlists, compressed files read, directories' B+ trees), tested against volumes `mkntfs` and `ntfs-3g` make, so that Windows disks can be read.

## E62 WireGuard and other VPNs
*Exit: Burrow joins a WireGuard or OpenVPN network and reaches machines behind it.* [W56 (the user, 2026-12-23): `docs/04-plan/waves/WAVE-56-everyday-pieces.md`; about 1 slice]

- [x] E62.F01 As a user, I want `wireguard-go` and `wg` (Go, cross-built) over `/dev/net/tun` (W41), configured by `wg-quick`'s file through busybox `ip`, checked against a WireGuard peer on the host in the smoke, so that my home or work network is reachable.
- [ ] E62.F02 As a user, I want OpenVPN over the ported OpenSSL on the same tun device, so that networks that only speak OpenVPN are reachable too.

## E63 Swap and zram
*Exit: when memory runs short, pages move to a swap file or are compressed in RAM, and programs carry on instead of meeting the out-of-memory killer.* [unscheduled (the user, 2026-12-13); about 3 slices]

- [ ] E63.F01 As a kernel dev, I want anonymous pages written out to a swap file on ext2 or a swap partition (`swapon`/`swapoff`, `mkswap`'s format) and read back at fault, chosen from W33's LRU under the same memory pressure that trims the page cache, so that more is running than fits in RAM.
- [ ] E63.F02 As a user, I want zram (pages compressed in memory with LZ4 or zstd, used as swap before the disk), so that small machines go further without disk writes.
- [ ] E63.F03 As a kernel dev, I want `mem-smoke` to run a load twice the guest's RAM to completion with swap on, and `/proc/meminfo`'s and `free`'s swap lines as Linux's, so that the feature is held.

## E64 Scheduled jobs and log rotation
*Exit: jobs run at set times, and logs do not grow without end.* [W50 (the user, 2026-12-15, with E48 and E49); about half a slice]

- [~] E64.F01 (`at` left for later: busybox has none) As a user, I want busybox `crond` and `crontab` as an svc service with per-user crontabs, and `at`, so that jobs run on schedule.
- [x] E64.F02 As a user, I want `logrotate` (static for musl) run daily by cron over syslogd's and the services' logs, so that the root never fills with old logs.

## E65 Fonts, Unicode and locales
*Exit: text in any script and emoji draw properly everywhere, and the keyboard types accented letters and other layouts.* [W56 (the user, 2026-12-23): `docs/04-plan/waves/WAVE-56-everyday-pieces.md`; about 1-2 slices]

- [x] E65.F01 (W56-S01) As a user, I want Noto (Sans, Serif, Mono, CJK as an option) and Noto Color Emoji on the GTK disk with fontconfig's fallbacks, and colour emoji in GTK, Qt and st (Xft with colour glyphs), so that every page and message shows its text.
- [x] E65.F02 (W56-S01) As a user, I want UTF-8 locales (musl's `LANG`, `LC_*` and its locale files for messages), set by `mkroot.py` and the login, so that programs speak UTF-8 and other languages where they can.
- [x] E65.F03 (W56-S02) As a user, I want dead keys and Compose on the console and in X, and other keyboard layouts (`loadkeys`-style maps on the console, xkb in X), so that I can type in other languages.

## E66 Remote access into Burrow
*Exit: Burrow's desktop is reached from another machine over VNC and RDP.* [W56 (the user, 2026-12-23): `docs/04-plan/waves/WAVE-56-everyday-pieces.md`; about 1-2 slices; the reverse of E44]

- [x] E66.F01 (W56-S06) As a user, I want `x11vnc` sharing the running X session, and a headless one (planned in W56 over Xvfb, in place of TigerVNC's `Xvnc`), as svc services behind a password, so that a test PC without a monitor shows its desktop.
- [x] E66.F02 (W56-S06; Windows' client still to be tried by hand) As a user, I want an RDP server (planned in W56 as FreeRDP's own shadow server, built since W49, in place of `xrdp`) serving a Burrow dwm session to Windows' Remote Desktop Connection (and to E44's FreeRDP in the smoke), so that I reach Burrow from Windows with the client I already use.

## E67 A WebKit browser
*Exit: a modern browser engine renders today's sites on Burrow's desktop, with JavaScript.* [unscheduled (the user, 2026-12-13); about 4-6 slices; an alternative to porting Firefox, needing no Rust]

- [ ] E67.F01 As a porter, I want WebKitGTK (GTK3 API, the JavaScriptCore JIT marked for W^X, its sandbox through bubblewrap over W38's and W39's calls, or off; GStreamer left out at first), cross-built with its dependencies onto the GTK disk, with its census, so that the engine starts on Burrow.
- [ ] E67.F02 As a user, I want a small browser on it (`surf`, then Epiphany) loading the test pages and real sites over HTTPS, its pictures checked by pixel in a smoke, so that I can browse on Burrow itself.
- [ ] E67.F03 As a user, I want video and sound in pages through GStreamer with FFmpeg's decoders (E51) and OSS, and a bench of page loads against the host, so that the browser is everyday-usable.

## E68 Everyday programs from Alpine
*Exit: office documents, PDFs and pictures, passwords and keys, files and backups, video, sound and drawing, mail, news and a calendar, all from Alpine's packages through `burrow-apk`, each checked by a smoke opening a real file.* [W53 (the user, 2026-12-21: chosen after W52 over Rust and the native short groups; all six groups, kernel gaps fixed in the wave): `docs/04-plan/waves/WAVE-53-alpine-programs.md`, done 2026-12-22 in 8 slices]

Why: W52 made Alpine's packages run on Burrow. The everyday programs E50, E51, E52, E54, E55 and E56 planned to port natively are in Alpine already, so testing them through `burrow-apk` gets them sooner. A native port stays possible where one is wanted later.

- [x] E68.F01 As a maintainer, I want the groups' packages in the pinned mirror and each program's census, so that every slice starts knowing its kernel gaps.
- [x] E68.F02 As a user, I want PDFs and pictures opened from Alpine (zathura with MuPDF, mutool, nsxiv, feh, Thunar with `xdg-open`), so that documents and photos open with a click.
- [x] E68.F03 As a user, I want LibreOffice Writer and Calc and Gnumeric from Alpine opening `.docx` and `.xlsx` and converting to PDF and CSV, so that office documents work on Burrow.
- [x] E68.F04 As a user, I want GnuPG, pass and KeePassXC from Alpine, and Burrow's git signing commits with gpg, so that passwords and keys live on Burrow.
- [x] E68.F05 As a user, I want rsync, restic and rclone from Alpine copying and backing up the home over ssh and sftp, so that files move between machines and are backed up.
- [x] E68.F06 As a user, I want mpv, GIMP and Inkscape from Alpine, with mpv's sound through OSS, so that video plays and pictures are edited on Burrow.
- [x] E68.F07 As a user, I want neomutt with msmtp, Thunderbird, newsboat and calcurse from Alpine, so that mail, news and a calendar work on Burrow.

## E69 Fewer requests to the kernel
*Exit: ripgrep builds on Burrow in clearly less than W54's 279 s, its bytes and every test unchanged.* [W55 (the user, 2026-12-23), done: `docs/04-plan/waves/WAVE-55-fewer-requests.md`; 220 s. A futex wait that sleeps stays the Go kernel's, being 2% of the calls.]

Why: a build makes about 25 million requests, and each is handed from the program's thread to the Go kernel's and back (BUG-0276). Half of them are first touches of memory and futex calls, which need no decision once Go has said what is allowed.

- [x] E69.F01 As a kernel dev, I want the first touch of a page in an area Go has described served by the nucleus from a pool of zeroed frames, so that a program that uses fresh memory does not wait for a hand-over a page.
- [x] E69.F02 As a kernel dev, I want private futexes' waits and wakes served by the nucleus, so that threads that share a lock do not each wait for the Go kernel.
- [x] E69.F03 As a maintainer, I want the builds' times against the host held by budgets, so that the gain stays.

## E30 A secure server
*Exit: audit records kept by the kernel, sandboxing, jails and OCI containers, and a trusted boot chain.* [after W36, planned (the user, 2026-11-26: W35 debugging, W36 bare metal and speed first); W37 is F01 with F02's random generator (the user, 2026-11-28; `docs/04-plan/waves/WAVE-37-audit.md`, done), W38 the rest of F02 (the user, 2026-11-28; `docs/04-plan/waves/WAVE-38-sandboxing.md`, done), W39 F03 (the user, 2026-11-29; `docs/04-plan/waves/WAVE-39-jails.md`), W41 F04, OCI and podman, after W40 (pencilled in by the user, 2026-11-30; planned 2026-12-01: Burrow's own runtime, rootful then rootless, podman 6.2's netavark over nftables in the kernel, a kernel overlayfs; `docs/04-plan/waves/WAVE-41-oci-podman.md`), the later waves decided one at a time; `docs/research/SECURITY_AND_SERVER.md`]

- [x] E30.F01 As an operator, I want the Go kernel to keep audit records in a hash chain that root cannot rewrite, shipped off the machine, so that security events meet compliance rules (PCI-DSS 10.2, the STIG audit rules). [W37]
- [x] E30.F02 As an operator, I want a random number generator fit for cryptography, capabilities, `no_new_privs`, seccomp, `pledge`/`unveil`, Landlock, ASLR and W^X, and a service supervisor, so that services run with only what they need. [W37 the generator; W38]
- [x] E30.F03 As an operator, I want jails with namespaces and cgroups, so that services are isolated from each other. [W39]
- [x] E30.F04 As an operator, I want OCI images run by podman through a Burrow runtime, so that containers deploy as on Linux. [W41]
- [ ] E30.F05 As an operator, I want signed boot payloads and a verified root, and the kernel fuzzed, so that "secure" is earned.
- Later: a hypervisor in the nucleus (VT-x/AMD-V, EPT) serving Linux's `/dev/kvm`, so that QEMU runs guests at full speed and microVMs stand beside jails.

## E31 ext3 and ext4
*Exit: Burrow reads and writes the ext4 volumes Linux makes, and its own root survives a power cut.* [W57 (the owner, 2026-12-29: `waves/WAVE-57-ext4.md`)]

Why (as first written: nice to have, not needed): ext4 is what Linux makes, so Burrow could read and share Linux disks, and a root that lives on an internal disk would want a journal. Nothing waits on it: the first real PC's internal disk (a ThinkCentre E73's, `incompatible features 0x2c0`: extents, 64-bit, flex_bg) is a spare NixOS install that can be wiped and given any file system, and ext2 (ADR-0010) stays the simple default.

- [x] E31.F01 (W57-S01, S02) As a user, I want ext3 and ext4 volumes mounted read-only (extents, 64-bit block numbers, flex_bg; checksums not checked; a journal that needs replaying refused or read as of its last clean state), so that Burrow reads a Linux disk. (About 2-3 slices.)
- [x] E31.F02 (W57-S03, S04) As a user, I want ext4 written without journal transactions (extents allocated, every crc32c checksum kept, `e2fsck`-clean, the random-operation tests ext2 has), so that Burrow and Linux share a volume. (About 3-4 slices.)
- [x] E31.F03 (W57-S05, S06; the root in S07; the demo in S08) As a user, I want jbd2 journaling (transactions, ordered writes, replay at mount, tested by cutting QEMU's power mid-write), so that a root on an internal disk survives a power cut. (About 3-4 slices; the hard part.)
- Later: installing Burrow onto an internal disk (an installer; ext2 or ext4 without a journal would do for a start, its own ADR).

## E32 Quality of life and faster tests
*Exit: the full suite in about an hour, and a real PC that is pleasant to test on.* [F01 next, before W31 (decided 2026-11-22: Node's many test runs gain from it at once); the rest small slices, any time; F02, F03 and F05-F08 as W51 (the user, 2026-12-16: `waves/WAVE-51-quality-of-life.md`; F08 btop only)]

Why: the full suite takes about 3.5 hours for each CPU count, and most of a slice's time is spent waiting for it, not on code; and the first real PC (W30, a ThinkCentre E73) showed what makes testing on hardware slow.

- [x] E32.F01 As a kernel dev, I want `make test`'s boots run in parallel (independent QEMU instances, each with its own copies of the images it writes, on a host with many threads; the 4-CPU and 1-CPU runs side by side), without the typed smokes losing keys under load (S03's 1-CPU run lost keys beside another QEMU), so that the full suite takes about an hour instead of seven. (1-2 slices; the biggest win here.) Done 2026-11-23: `make ACCEL=kvm test-par`, both counts in about 52 minutes (docs/05-testing/PARALLEL_SUITE.md).
- [x] E32.F02 As a user on a real PC, I want scrollback on the screen console (Shift+PageUp/PageDown), so that a boot log that scrolled away can be read. (About 1 slice.) Done in W51-S01 (2,000 rows, `gfx/scrollback.go`).
- [x] E32.F03 As a user on a real PC, I want the monitor's native resolution from GOP (the loader picks 1024x768 today) with a font scaled to it, so that the screen is sharp and a photo of it readable. (About 1 slice; kept for later beside E41, the cheap step before any GPU driver: the user, 2026-12-01.) How (2026-12-05): the monitor's EDID read through the firmware (UEFI's EDID protocols; VBE's DDC call on a BIOS boot), its preferred timing parsed by a pure, host-tested module, and the GOP or VBE mode of that size set once at boot (`-video native`, on the USB sticks; the smokes keep their fixed modes and pixel checks); tested under QEMU, whose standard VGA hands the firmware an EDID of any size. Works on any card the firmware drives, so it is the only native resolution the Radeon PCs get; full-screen RDP (E44) gives Windows the same size. Not run-time switching, a second monitor or page flips: those stay E41.F03's, which reuses the EDID module. Costs: the CPU draws 2.6 times the pixels at 1920x1080. Done in W51-S02 on the UEFI path (`mkimage -video native`, GOP's EDID; the sticks use it); VBE's DDC on a BIOS boot and run-time modes stay with E41.F03.
- [x] E32.F04 As a user, I want `TERM=linux` for logins on the screen console (it is `dumb`), so that Python's REPL, `top` and `vi` draw properly there. (Tiny.)
- [x] E32.F05 As a user on a real PC, I want each boot's kernel log saved to `/var/log/boot.log` on the root, so that the last boot can be read after a reboot, or from another machine through the stick. (Tiny.) Done in W51-S03 (the last five boots kept).
- [x] E32.F06 As a user, I want Doom in X to take the keyboard while it has focus (BUG-0083), so that it neither flickers over st nor leaks keys into it. (Tiny.) Done in W51-S03.
- [x] E32.F07 As a user, I want a fastfetch-style system summary (`burrowfetch`: a burrow logo beside the OS, kernel, uptime, CPU, memory with the page cache, disks, screen, shell and processes, from `uname`, `/proc`, `statfs` and `/dev/fb0`), so that a boot on a real PC shows what it runs on at a glance. Our own `user/burrowfetch.c`, also run on the host's Linux, about an hour; porting the real fastfetch (CMake, W30's cross GCC, a census; Burrow's `/sys` is only fb0, so its GPU and battery lines would be empty) is about half a day. (Small; added 2026-11-25.) Done in W51-S03 (our own `user/burrowfetch.c`; on every ext2 root since S05).
- [x] E32.F08 As a user, I want htop and btop, so that I can watch and kill processes and see CPU, memory, disk and network use at a glance. htop (about one slice): ncurses for musl (which Neovim and tmux will want too), then htop itself; `/proc` already serves what its default screen reads (`stat`, `meminfo`, `loadavg`, `uptime`, each process's `stat`, `statm`, `status`, `cmdline`, `io`, `task/`). btop (one to two slices): C++20 with W30's cross GCC, no ncurses; its network and disk panels want `/proc/net/dev` and `/proc/diskstats` in `kernel/procfs` (also useful to busybox and psutil), temperatures want `/sys/class/hwmon` (optional); best in st under X, the screen console wanting `--low-color` or `-t`. (Small to medium; added 2026-11-25; not in W34.) btop done in W51-S04 (the user chose btop only; htop not planned). E32 closed with W51 (2026-12-16).
- Later: a boot menu in the UEFI loader (normal, hardware report, one CPU, no login) · a Realtek RTL8111 driver for the E73 (ssh and `scp` into a real PC) · an installer to an internal disk (E31's later list).

## E70 Loose ends
*Exit: a closed terminal ends what ran in it, a machine keeps the address its disk gives it, and no wait ends for a signal that somebody else took.* [W59, done 2026-12-31: `docs/04-plan/waves/WAVE-59-loose-ends.md`, five slices (the owner, 2026-12-30)]

- [x] E70.F01 (W59-S01) As a porter, I want a call to run again when the signal that woke it is gone (BUG-0283), so that programs do not take a stray `EINTR` for an error.
- [x] E70.F02 (W59-S02) As a user, I want sessions as on Linux (a leader's controlling terminal, `SIGHUP` at its end or when the terminal closes, stopped groups left alone ended; BUG-0328), so that nothing is left behind by a closed window or a lost ssh connection.
- [x] E70.F03 (W59-S03) As a user, I want `/etc/net.conf` on the root to set the cards' addresses and DNS servers (BUG-0314), so that a PC keeps the address I gave it.
- [x] E70.F04 (W59-S04) As a porter, I want the small answers of BUG-0329 that take little, so that sockets and seccomp answer as on Linux.

## E71 Chat and calls
*Exit: the web's chat programs run in Firefox on Burrow, with a call whose sound and picture go both ways while other programs are heard.* [W60, done 2026-12-31: `docs/04-plan/waves/WAVE-60-chat-and-calls.md`, ten slices with E58 (the owner, 2026-12-31)]

- [x] E71.F01 (W60-S01) As a user, I want what a chat page needs of a browser (a connection kept open, a service worker, kept messages, notifications, files) to work in Firefox on Burrow, so that Slack and Teams do.
- [x] E71.F02 (W60-S02) As a user, I want several programs heard at once through `/dev/dsp`, so that a call and music do not shut each other out.
- [x] E71.F03 (W60-S03) As a user, I want Firefox's sound and video heard, so that web pages are not silent.
- [x] E71.F04 (W60-S05) As a user, I want a voice call in Firefox (WebRTC), so that I can talk to somebody from Burrow.
- [x] E71.F05 (W60-S08) As a user, I want a video call and my screen shown in it, so that a meeting works.
- [x] E71.F06 (W60-S09) As a user, I want a web program in a window of its own, started from dmenu, so that it is used like any other program.

## E72 Sound on real PCs
*Exit: a real PC is heard through whichever socket has something in it, whatever HD Audio controllers and codecs it has.* [planned for W61 with E41 (the owner, 2026-12-31)]

Why: HD Audio was written against QEMU's codecs, and the one real PC tried, the E73, stayed silent (`hdaudio: no codec`). PCs have a controller for the monitor's cable beside the board's own, and Burrow tries only the first.

- [x] E72.F01 (W61-S01) As a user on a real PC, I want every HD Audio controller and codec tried, so that sound does not hang on which one comes first.
- [x] E72.F02 (W61-S01) As a user, I want headphones to silence the speakers while they are plugged in, so that sound comes out where I expect it.
- [x] E72.F03 (W61-S02) As a kernel dev, I want a real sound card and a real graphics chip lent to QEMU on the test box, so that drivers without an emulator are tested without a person.
- [x] E72.F04 (W61-S09) As a user, I want sound over HDMI and DisplayPort, so that a monitor's speakers work.
- Later: laptops' sound behind a signal processor (SOF) · more than two channels.

## E12 Hardening & Evolution
*Exit: a platform worth extending.* [W20, then later]
- [x] E12.F01 As a kernel dev, I want a hang to leave evidence (every process and thread with what it waits on) and BUG-0023 found, so that races are fixed before more CPUs make them worse. [W20]
- [x] E12.F02 As a user, I want SMEP, SMAP and NX on, so that a kernel bug cannot run or quietly read user memory. [W20]
- [x] E12.F03 As a porter, I want XSAVE state and a CPU with AVX, so that programs using AVX run and keep their registers. [W20]
- [x] E12.F04 As a user, I want ACPI: the machine's CPUs from the MADT and a real poweroff, so that Burrow knows what it runs on and turns it off. [W20]
- [x] E12.F05 As a user, I want every CPU running threads (APs started, one run queue, IPIs, TLB shootdown), so that programs and the Go kernel run in parallel. [W20]
- [x] E12.F06 As a porter, I want `nproc` and the Go runtime to see every CPU (`GOMAXPROCS>1`), so that parallel programs speed up. [W20]
- Later: per-CPU run queues and balancing · an I/O APIC · a tickless timer · UEFI front-end producing boot_info · virtio-blk/virtio-net · real-hardware boot.
