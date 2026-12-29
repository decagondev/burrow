# Burrow

[![ci](https://github.com/decagondev/burrow/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/decagondev/burrow/actions/workflows/ci.yml)
[![licence: MIT](https://img.shields.io/badge/licence-MIT-blue.svg)](LICENSE)

Burrow is an x86-64 operating system written from the boot sector up: a NASM boot loader, a C loader and nucleus, and a kernel written in Go. The Go kernel is a stock `linux/amd64` Go binary. The nucleus answers the Go runtime's system calls as a tiny Linux would, and user programs use the same Linux system-call ABI through musl, so Linux programs built against musl, static or dynamic, run in ring 3. Burrow has an X11 desktop with dwm, st and Freedoom in a window; ssh with dropbear, TLS with curl and mbedTLS, and the NetSurf browser; busybox, bash and GNU's tools; Lua, Python, GCC, Node.js and Java; podman containers in its own namespaces and cgroups; and a Go toolchain that rebuilds the Burrow kernel byte for byte. Every one of those is checked by a test that boots it in QEMU. It also boots from a USB stick through UEFI on a real PC ([REAL_HARDWARE.md](docs/06-guides/REAL_HARDWARE.md)). Documentation and the project site are at [burrow.vortixwave.com](https://burrow.vortixwave.com/).

![Burrow's X11 desktop: dwm with two st terminals running busybox sh, and Freedoom in a window](docs/gallery/desktop-doom.png)

*The X11 desktop: dwm tiling two st terminals, with Doom (doomgeneric and Freedoom) started from dmenu. This frame comes from `make desktop-smoke`, which drives the session with keys and checks its pixels.*

## Boot it in QEMU

Build on Linux or WSL. You need Go 1.27.3 and:

```sh
sudo apt install build-essential nasm qemu-system-x86 python3 musl-tools ovmf dosfstools mtools e2fsprogs
```

```sh
make run-go                     # boot to the Go kernel's console; type help, lspci, run /bin/musl-hello
make busybox ports doom x11     # once: pinned sources into ~/.cache, built static for musl
make run-desktop                # then type: run /opt/x11/bin/startx
make run                        # just the boot chain, serial on stdio (Ctrl-A X quits)
```

The other images (`make run-unix` for a multi-user login on ext2, `make run-net`, `make run-usb`) are explained in the guides in `docs/06-guides` (start at [docs/README.md](docs/README.md)).

## Architecture in three lines

1. **Assembly boots it:** a 512-byte MBR loads stage2, which enables A20, reads the E820 map, enters long mode and checks the loader's CRC (`boot/`). A UEFI loader is the other way in (`loader/efi/`).
2. **C prepares it:** the loader maps the nucleus into the higher half. The nucleus (`nucleus/`) owns the mechanism: traps, physical and virtual memory, an SMP scheduler, futexes, address spaces and ring-3 threads.
3. **The Go kernel runs on top:** policy lives in Go (`kernel/`): drivers, the VFS with ext2, FAT32 and overlayfs, processes, signals, TTYs, sockets, gVisor's TCP/IP stack, namespaces and cgroups. Linux programs' system calls are served there ([ADR-0003](docs/03-decisions/ADR-0003-go-runtime-hosting.md), [ARCHITECTURE.md](docs/02-architecture/ARCHITECTURE.md)).

## Tests

```sh
make test-unit       # C unit tests (ASan+UBSan) and go vet + go test, no QEMU
make smoke go-smoke  # boot headless and check ordered serial markers
make ktest regress   # in-kernel test suites on 1 and 4 CPUs; deliberately broken images must fail loudly
make test            # the whole suite (ports skip until built); make ACCEL=kvm test-par runs it in parallel
```

There are 901 Go test functions, 121 C unit tests (3,734 checks), 87 in-kernel ktests and 14 regression cases. On top of those, 162 smoke expectations hold about 3,000 ordered serial markers and about 660 screen-pixel checks. Each smoke boots an image in QEMU, types into it and checks what comes back. The ports' own test suites (CPython's, Node's, OpenJDK's jtreg, git's, bash's and coreutils') also run on Burrow, and their results are compared case by case with the host's. CI runs the fast gate on every push: unit tests, census, interop, the boot smokes, ktests and regressions. The full `make test`, which builds the ports from pinned sources, runs locally under KVM ([PARALLEL_SUITE.md](docs/05-testing/PARALLEL_SUITE.md)).

## Repository map

```text
boot/          stage1.asm (MBR), stage2.asm (real→protected→long), shared .inc files
include/burrow cross-language contracts: boot_info.h, manifest.h
common/        freestanding C shared by loader and nucleus: kprintf, string, CRC, serial
loader/        freestanding C loader: serial, kprintf, CRC, manifest, ELF64, ATA PIO,
               frame allocator, page tables, nucleus hand-off
nucleus/       higher-half C nucleus: GDT/IDT/traps, PMM, VMM, LAPIC, time, threads,
               futexes, SSE, and the ktest in-kernel test runner
kernel/        Go module: the Go kernel (cmd/kernel), driver registry, drivers (uart, ps2,
               pci, pit, bga, ata), vfs + fs/{memfs,tarfs,devfs,fat}, block, gfx,
               console, hostsim, selftest, hal + haltest fakes, klog, mkfat (cmd),
               arch/amd64 (tag burrow: port I/O, IRQ lines, nucleus calls)
tools/mkimage  Go host tool that builds disk.img (+ tests)
tools/census   the Go runtime syscall census workload (tests/regression/census.sh)
initrd/        the initial file tree, packed into build/initrd.tar (mounted at /)
datadisk/      files for build/data.img, the FAT32 second disk (mounted at /mnt)
user/          user programs (asm, C with musl: sh and tools), installed in the initrd's /bin
tools/doccheck Mermaid diagram validator (Node)
tests/         unit/c (host C tests), smoke/ (QEMU markers), ktest/ (in-kernel suites),
               regression/ (broken images)
snippets/      compile-checked reference code for future waves (nucleus, Go IRQ, Doom backend)
scripts/       gdbinit, sizes.sh
docs/          vision, research, architecture, ADRs, plan, testing, guides, living docs
```

## Documentation

Start at [docs/README.md](docs/README.md). The living documents you update every session are [DEVLOG](docs/living/DEVLOG.md), [BUGS_AND_MITIGATIONS](docs/living/BUGS_AND_MITIGATIONS.md) and [RISKS](docs/living/RISKS.md).

## Licence

Burrow's own code is under the [MIT licence](LICENSE). Code that Burrow ports or vendors keeps its own licence: the Go modules in `kernel/vendor` keep theirs (gVisor is Apache-2.0), Doom's engine (doomgeneric, downloaded by `make doom`) is GPL-2.0 and the Freedoom assets are BSD-3-Clause, and MuPDF, linked into the print filter (`make cups`), is AGPL-3.0, so that built filter is too. Each port is built from its own pinned upstream sources under its own licence.
