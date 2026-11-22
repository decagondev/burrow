# W30 GCC  (M30)  — status: in progress
Goal: Burrow compiles C and C++ with GCC, binutils and GNU make running on Burrow, against musl, so ports and extensions can be built in place instead of only on the host. Demo: burrow logs in on go-unix.img, builds a real port (Lua, then busybox) with `make -j4` on four CPUs, runs what it built, compiles a C++ program against libstdc++, and builds a Python C extension that a dynamic `python3` imports.

Where we start (after W29): Burrow runs static and dynamic musl programs with the Linux system-call ABI, `fork` (copy-on-write), `execve`, pipes, signals, `/dev/shm`, ext2 with owners and links, and CPython 3.14 with venv and pip; CPython's own tests found most of W29's kernel bugs. TinyCC compiles C on Burrow (W13) but nothing else does: every port is cross-built on the host with musl.cc's GCC 11.2 cross toolchain (`scripts/ports.sh`). The static `python3` has no `dlopen`, so packages with C code cannot be installed (E26's later list).

Design (a port, and the kernel only where the port shows a gap):
- **A native toolchain, cross-built.** binutils, GMP, MPFR, MPC and GCC built on the host with the ports' cross toolchain as a cross-native toolchain (`--build=x86_64-linux-gnu --host=x86_64-linux-musl --target=x86_64-linux-musl`), static, with musl's headers and libraries for the target, and GNU make. Versions are the mature lines, pinned by sha256 in `~/.cache/burrow-gcc` and fetched only after the user says yes (as every wave's first download).
- **A disk of its own.** `build/gcc-root` becomes `gcc-data.img` (ext2: GCC's tree has links, and pip and `make` want permissions; label `GCCDATA`) at `/opt/gcc`, with `gcc.env` (no `PATH`, as `net.env`; `/etc/profile` adds `/opt/gcc/bin`).
- **The census first.** The static `gcc`, `cc1`, `as`, `ld` and `make` run on the host under `strace -f` compiling and linking a test tree (`tests/gcc/`) and building Lua with `make -j4`; the calls are compared with `kernel/proc` (`TestCensusGcc`) before the first boot.
- **Its own tests where they are cheap.** GCC's and binutils' test suites need DejaGnu and Tcl; the wave runs a compile-and-run list of its own (C, C++, link-time cases, `-O2` and `-g`) on the host and on Burrow and compares outputs byte for byte, and records GCC's own suite as later work.

### [x] W30-S01 GCC cross-built for musl, and its census (E27.F01)
`scripts/gcc.sh` (`make gcc`): binutils, GMP, MPFR, MPC, GCC (C and C++) and GNU make built static as a cross-native toolchain into `build/gcc-root`, with musl's sysroot; `gcc-data.img` (ext2, `GCCDATA`) mounted at `/opt/gcc`. `make gcc-census`: the toolchain under strace on the host compiling `tests/gcc/` and building Lua, against `tests/regression/census-gcc.txt` (`TestCensusGcc`).

As built: GCC 14.3.0, binutils 2.44, GMP 6.3.0, MPFR 4.2.1, MPC 1.3.1 and make 4.4.1 from ftp.gnu.org, their signatures checked against `gnu-keyring.gpg` once and their sha256 pinned in `scripts/gcc.sh`. The ports' musl.cc toolchain is GCC 11, which cannot build GCC 14's target libraries, so a cross binutils and GCC 14 come first (`~/.cache/burrow-gcc/build/cross`), then the native toolchain built by them with `--host=--target=x86_64-linux-musl`, `--prefix=/opt/gcc` and `--with-sysroot=/opt/gcc/sysroot` (musl's headers and libraries from the ports' toolchain); no LTO, plugins, sanitizers or libgomp. binutils needs `-all-static` after `make configure-host` (libtool drops `-static`, PIT-116). The tree (229 MiB) lives in `~/.cache/burrow-gcc/root` and `build/gcc-root` links to it, as `/mnt/c` cannot hold Linux's headers that differ only in case (PIT-120); `scripts/mkext2.py` makes the 512 MiB ext2 `GCCDATA` disk with modes by content; the kernel mounts it at `/opt/gcc` (`disks.go`), `/etc/profile` reads `gcc.env` (`TMPDIR=/tmp`) and adds `/opt/gcc/bin`. GCC relocates itself, so the host runs the tree where it is. `tests/gcc/list.sh` (POSIX sh, for the host and for busybox on Burrow): hello, a static library with `ar` and `ranlib`, `-O2 -g -pthread` read back by `nm`, `objdump` and `readelf`, a dynamic hello, C++ with libstdc++, Lua 5.4.9 with `make -j4`. The census (`census-gcc.sh`; `census-own.py` now counts every program under a directory, even when the host's `/bin/sh` started it) saw 39 calls, all served already (`TestCensusGcc`). A first boot compiled and ran C and C++ on Burrow (0.65 s for a static hello); its dynamic hello found BUG-0068 (a missing loader was ENOEXEC) and that the ext2 root has no `/lib/ld-musl-x86_64.so.1` (S02).

### [x] W30-S02 Compiling C on Burrow (E27.F01)
`make gcc-smoke` (in `make test`): burrow on go-unix.img with the GCCDATA disk compiles a hello world, a multi-file program with a static library (`ar`, `ranlib`), `-O2 -g` with `objdump` and `nm`, a program linked dynamically against musl's loader, and runs each; outputs compared with the host's run of the same list.

As built: a fresh 256 MiB ext2 root, `GCCDATA` and `GCCTESTS` (a FAT disk of `tests/gcc`, at `/mnt`) on virtio-blk, 2 GiB (`GCC_MEM`); the host runs `list.sh` with the same tree first (`build/gcc-list-host.txt`) and `tests/gcc/compare.py` compares its `gcc:`/`g++:` lines with the serial log's; e2fsck afterwards. Every root `mkroot.py` makes has musl's loader in `/lib` (`ROOT_LIB`, `--extra build/root-lib`). The list takes 16 s under KVM; no kernel change was needed.

### [ ] W30-S03 make on every CPU: a port built on Burrow (E27.F02)
GNU make with `-j4` builds Lua and then busybox on Burrow from their source trees on the ext2 home; the built programs run their own checks; the build's fork, exec, pipe and file storms on four CPUs. Times beside the host's.

### [ ] W30-S04 C++ on Burrow (E27.F01)
`g++` with libstdc++ (exceptions, threads, `std::filesystem`, iostreams) compiles and runs the C++ list; `cxxtest` rebuilt on Burrow.

### [ ] W30-S05 A dynamic python3 and a C extension (E27.F03)
A second CPython build linked dynamically against musl's loader, with `dlopen` and its extension modules as shared objects; pip builds a package with C code (a small extension of the wave's own, then a real one) with Burrow's GCC and imports it.

### [ ] W30-S06 M30
The demo in one boot (`make gcc-demo-smoke`, in `make test`), `make gcc-bench` (compile times on one and four CPUs beside the host's), ARCHITECTURE.md §7.15, PORTING.md (building on Burrow), WORKBENCH.md, POSIX_COVERAGE.md for the calls added, RISKS.md, the DEVLOG wave entry.

Exit: **M30 demo — a native toolchain.** GCC, binutils and make on Burrow build a port with `make -j` on every CPU, C++ programs against libstdc++, and a Python C extension; `make gcc-smoke` and `make gcc-demo-smoke` in `make test`, green on four CPUs and on one; `make gcc-bench` printed; DEVLOG wave entry.

Not in this wave: GDB, building GCC itself on Burrow, GCC's and binutils' DejaGnu test suites, Rust, LLVM, cross-compilers on Burrow, a dynamic toolchain (the compiler itself linked dynamically).

Risks and pitfalls (PIT-NN entries go into BUGS_AND_MITIGATIONS.md when the wave starts):
- **Cross-native builds.** GCC's configure runs target programs during the build; with `--host` set it must be told what it cannot test, and a wrong answer builds a compiler that misbehaves later (as PIT-111 for CPython).
- **Big processes and many of them.** `cc1plus` maps hundreds of MiB, and `make -j4` forks thousands of short processes: memory, copy-on-write and the nucleus's thread and address-space limits (BUG-0050) are tried at once.
- **Temporary files and pipes.** `gcc -pipe`, `@file` response files, `/tmp` on memfs filling up with objects; `ar` and `ld` rename and truncate in place.
- **Timestamps.** `make` compares modification times to the nanosecond; ext2 keeps seconds, FAT two seconds, so a build on FAT rebuilds or skips the wrong files.
- **TCG is slow.** A Lua build takes seconds on the host and may take many minutes under TCG; budgets measured before they are set, the long builds out of `make test`.
