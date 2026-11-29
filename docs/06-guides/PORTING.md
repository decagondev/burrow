# Porting software to Burrow

Burrow runs **static Linux x86-64 programs unchanged** ([ADR-0006](../03-decisions/ADR-0006-linux-abi-userland.md)): the Go kernel answers their Linux system calls. Porting is therefore mostly *building* (static, for x86-64 Linux) and, when a program needs a call Burrow lacks, *adding that call's Linux semantics* to `kernel/proc`. This guide is written as ports land (W10-W12); [WORKBENCH.md](WORKBENCH.md) is about using what is here; [POSIX_COVERAGE.md](../02-architecture/POSIX_COVERAGE.md) is the list of what exists.

## The recipe

1. **Build static for Linux.** C: `musl-gcc -static` (the Makefile builds every `user/*.c` this way; `user/doom/` and busybox show bigger builds driven by a script). Go: `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build` (every `user/go/<name>/main.go` becomes `/bin/<name>`). Programs that include Linux headers (`<linux/fb.h>`, `<linux/input.h>`) get them from `build/uapi`, which links to the host's kernel UAPI headers and nothing of glibc.
2. **Put it in the initrd** (`/bin` comes from `user/`), or, if it needs a download or is big, on its own image the way `go-busybox.img` and `go-doom.img` are made: the usual initrd plus the program, data on a FAT disk at `/mnt`.
3. **Run it from the console** (`run /bin/prog args`) and read the serial log. An unknown call prints `[proc] WARN: pid N (prog): unimplemented syscall NR` once; a crash prints `killed: page fault at ... (rip ...)`.
4. **Implement what is missing**, with Linux's semantics: the man page, then what the program actually relies on. Add a host test in `kernel/proc` against `proctest.Fake` and a row in POSIX_COVERAGE.md. Compare with Linux by running the same static binary there under `strace -f`. Since W35 the same strace runs on Burrow too (`/opt/dev/bin/strace` on DEVDATA): `strace -f -o trace prog` there beside `strace -f -o trace prog` on the host shows where the two part, and `gdb` finds a crash's place ([DEBUGGING.md](DEBUGGING.md)). A census still comes first (`tests/regression/census-*.sh`, the host's strace), since it finds a missing call before the first boot; strace on Burrow then shows how a call answered differently, which a census cannot.
5. **Keep it running**: a keys file and an expect file under `tests/smoke/` (the port prints a line that says it worked), wired into `make test`; anything downloaded is pinned by sha256 and the check skips without it.

## What ports have needed so far

| Port | Missing piece it found | Wave |
|---|---|---|
| musl C programs | nothing beyond W9's 25 calls | W9 |
| our shell and tools | fork, exec, pipes, signals, a TTY | W10 |
| busybox ash | `poll` (its line editor), `prctl` | W10 |
| Doom | `readv` (musl's `fread`), then only devices: fbdev, evdev | W11 |
| musl pthreads | threads (`clone`, `futex`, per-thread signals), `mprotect` for thread stacks | W12 |
| a Go program | `epoll`, `eventfd`, `sigaltstack` + `SA_ONSTACK`, `madvise`, rlimits, and demand-zero `mmap` (the runtime reserves hundreds of MiB it never touches) | W12 |
| Lua 5.4 | nothing | W12 |
| C++ (libstdc++: exceptions, `std::thread`) | nothing beyond the threads above | W12 |
| TinyCC, compiling on Burrow | nothing in the kernel; its last release mislinks modern musl objects, so a newer snapshot | W12 |

## Toolchains

- **C:** `musl-gcc` (Debian/Ubuntu `musl-tools`) for programs in the tree; `scripts/ports.sh` uses musl.cc's `x86_64-linux-musl-cross` for C and C++ (it carries a complete musl sysroot and libstdc++).
- **C++:** that toolchain's `x86_64-linux-musl-g++ -static`. Exceptions and threads work unchanged.
- **Go:** the host's Go, `GOOS=linux CGO_ENABLED=0`.
- **On Burrow:** `tcc -static` with the musl headers and `libc.a` under `/usr` (`make ports`). Use `-static`: Burrow has no dynamic loader. `tcc -run` is not available in a static `tcc`.
- **When a ported binary crashes, run the same binary on Linux first.** A crash at the same address on both is the program's (or its toolchain's) bug; TinyCC 0.9.27 was such a case. Burrow aims to fail exactly where Linux fails.

## The vDSO (W25)

Every process has a vDSO, as on Linux (`AT_SYSINFO_EHDR`, `[vdso]` in `/proc/self/maps`): `clock_gettime` for the realtime, monotonic and boot-time clocks, `gettimeofday`, `time` and `getcpu` run in the program, at about 85 ns on TCG instead of a 110 us round trip. musl and Go use it without being asked; a port that calls `syscall(SYS_clock_gettime, ...)` itself still gets the system call, which reads the same clock. `user/vdsotest` checks the two agree.

## Things that bite

- **Implement the contract, not the call.** The Go runtime needs `MADV_DONTNEED` to zero (BUG-0009), lazy `mmap` reservations, signals on the alternate stack, and `FUTEX_WAIT` to fail with `EAGAIN` when the word changed. A call that returns 0 but does not do what Linux does fails later and far away.
- **Signals and threads.** Masks and alternate stacks are per thread; `tgkill` targets one thread (Go preempts goroutines that way). A process-directed signal goes to the first thread that does not block it.
- **Headers from two worlds.** `<linux/input.h>` and Doom's `doomkeys.h` both define `KEY_ENTER` (BUG-0004): capture one before including the other.
- **A Windows-backed checkout** cannot hold files whose names differ only in case (the Linux UAPI headers have such pairs): link to such trees instead of copying them.
- **Smoke waits** match the serial log, which also holds the echo of what was typed: wait for output the command line does not contain.

## Drawing on /dev/fb0 (W21)

The framebuffer's mode is the firmware's, not a constant: read `xres`, `yres`, `bits_per_pixel` and the colour fields with `FBIOGET_VSCREENINFO`, and step from one row to the next by `line_length` from `FBIOGET_FSCREENINFO`, never by the width times four (a padded scanline is normal on real hardware; `make fb-smoke` boots one). The mapping is write-combining: writes are fast, reads back from the framebuffer are slow, so draw into memory and copy rows out. `user/fbtest.c`, `user/paint.c` and the Doom backend show the pattern; Xfbdev and Qt's linuxfb already follow it.

## Sound and the pointer (W22)

**Sound** is OSS's `/dev/dsp`, as Linux's OSS emulation offers it: open it write-only, set the format with `SNDCTL_DSP_SETFMT` (`AFMT_S16_LE` or `AFMT_U8`), `SNDCTL_DSP_CHANNELS` (1 or 2) and `SNDCTL_DSP_SPEED` (8000-48000 Hz), then `write` samples; `write` blocks while the card's ring is full, `O_NONBLOCK` and `poll`'s `POLLOUT` work, and `SNDCTL_DSP_GETOSPACE` says how much fits now (keep the queue short for low latency, as Doom does). Ask for what you want and use what the ioctl answers: the card's native format is 16-bit stereo, the rest is converted. One program at a time (`EBUSY`); no recording, no `/dev/mixer`, no ALSA. `user/tone.c` is the small example, `user/doom/i_burrowsound.c` the mixing one; POSIX_COVERAGE.md lists the ioctls.

**The pointer**, when QEMU has its tablet, is `/dev/input/event2`: `EV_ABS` `ABS_X`/`ABS_Y` (ranges from `EVIOCGABS`, 0-32767) and `EV_KEY` buttons, no relative axes. Scale a value to the screen by its share of the range, `(v - min) * size / (max - min + 1)`, as paint does. A toolkit that classifies input by `EVIOCGBIT` sees an absolute pointer; Qt needs to be told (`qt.env`: `QT_QPA_EVDEV_MOUSE_PARAMETERS=/dev/input/event1:/dev/input/event2:abs`). Programs that read the PS/2 stream (`/dev/input/mice`) get the tablet as relative moves already; turn their acceleration off (X: `xaccel`).

## TLS for C ports (W24)

`make net-ports` builds mbedTLS 3.6 static for musl into `build/net-root`, which becomes the `NETDATA` disk at `/opt/net`: link a C port against `/opt/net/lib/libmbedtls.a`, `libmbedx509.a` and `libmbedcrypto.a` (in that order) with `-I/opt/net/include`, on the host with the ports' cross compiler or on Burrow with `tcc`. The CA bundle (Mozilla's, from curl.se) is `/opt/net/etc/ssl/certs/ca-certificates.crt`, and `SSL_CERT_FILE` names it in every program's environment. `curl` on the disk is built against them; busybox's `wget` speaks HTTPS with its own TLS, which checks no certificate.

Python's `ssl` and `_hashlib` (W29-S04) use OpenSSL 3.5.9, built static by `make python` (`scripts/python.sh`, `no-shared no-dso`) and linked into `python3`. Its default roots are `/opt/python/ssl/cert.pem` on the PYDATA disk (`--openssldir=/opt/python/ssl`), the same curl.se bundle, so `ssl.create_default_context()` and `urllib` verify servers with no setting; when the NETDATA disk is attached too, its `SSL_CERT_FILE` takes precedence, as OpenSSL reads it first. `make python-net-smoke` checks both refusals (another name, an unknown CA) as `tls-smoke` does for curl.

A program that draws a full-screen or line-editing interface without curses (Python 3.14's REPL, W29-S05) reads terminfo itself: ship the entries it needs on its disk (`linux` for the screen console, `st-256color` for st, `xterm-256color` for ssh sessions) and point `TERMINFO_DIRS` there from the disk's `.env` file, as `python.env` does. The screen console speaks the subset `kernel/gfx/vt.go` lists, which since W29-S05 includes the `linux` entry's insert, delete and erase character. Packages that unpack or create files by the thousand (pip, venv) want an ext2 disk on virtio-blk: FAT has no links (venv links `lib64` even with `--copies`, and vfat refuses it on Linux too), and each command to the IDE disk costs milliseconds (BUG-0066). pip works offline with `--no-index --find-links` pointing at a directory or at a web server's listing (over plain HTTP only with `--trusted-host`, unless the server is localhost); a pure-Python wheel needs nothing else.

NetSurf (W24-S04, `make browser`, `scripts/browser.sh`) is the model for a port with its own build system and many libraries: build each library into a prefix of its own over the X sysroot, keep pkg-config inside the prefixes (`PKG_CONFIG_LIBDIR`), and look for the places a static link loses a library (here `pkg-config` without `--static`: an `xcb.pc` ahead of the sysroot's names libxcb's own). Its host tools want the build machine's zlib and libpng, built from the same pinned sources. Take the census on the host's Xvfb first (`make browser-census`).

What the censuses found (W24): curl and busybox `wget` needed nothing new; dropbear needed `set_robust_list` (musl's `fork` calls it in every child) and `execveat` (it runs itself again from its own descriptor), and its sessions needed owned pseudo-terminals; NetSurf needed nothing. Programs that read every component of a path (musl's `realpath`) found BUG-0032 on an ext2 root. Take each census before the first boot: `make net-census`, `ssh-census`, `browser-census`.

## /proc, CPU time and datagram sockets (W23)

`/proc` has what the common tools read: each process's `stat` (52 fields, CPU times included), `statm`, `status`, `cmdline`, `environ`, `comm`, `fd/` and `fdinfo/`, `exe`, `cwd`, `root`, `maps`, `mounts` and `task/<tid>/`, and the system's `self`, `stat`, `uptime`, `loadavg`, `meminfo`, `cpuinfo`, `version`, `filesystems`, `mounts` and `sys/kernel/`. It has no `/sys`, no writable `/proc/sys`, no `<pid>/mem` and no `ptrace`; `/proc/<pid>/fd`, `exe` and `cwd` are readable by the process's own user and root only. `ttyname` (musl reads `/proc/self/fd`), Go's `os.Executable` and `sysconf(_SC_NPROCESSORS_ONLN)` work.

CPU time is counted: `times`, `getrusage` (`RUSAGE_SELF`, `CHILDREN`, `THREAD`), `wait4`'s and `waitid`'s `rusage`, in ticks of 100 Hz where Linux uses them. A program's system time is small: the time the Go kernel spends serving its calls is not charged to it.

Named datagram Unix sockets work as on Linux: bind a path or an abstract name, `sendto` by name, or `connect` to set a default peer; `recvfrom` names the sender (length 0 for an unnamed one). SysV semaphores (`semget`, `semop`, `semtimedop`, `semctl`, `SEM_UNDO`) are there beside the shared-memory segments; busybox `syslogd -C` and `logread` use both.

## Python (W29)

`make python` builds CPython 3.14 the way any big C program with a build-time interpreter is cross-built for Burrow (`scripts/python.sh`, `python-cpython.sh`):

- **A build Python first.** CPython cross-compiles only with a host `python3` of exactly its version, so the script builds one for the host into the cache before the musl build (`--with-build-python`).
- **Configure's run-time checks answered.** A cross build cannot run its test programs, so `user/python/config.site` answers them (`CONFIG_SITE`); a wrong answer builds and misbehaves later (PIT-111). Change it and the build reruns.
- **Every module static.** `MODULE_BUILDTYPE=static` links every extension module into `python3`, so no `Setup.local` is needed and nothing is loaded at run time (a static program has no `dlopen`, so `ctypes` is left out). SQLite, zlib, OpenSSL, libmpdec and expat are built static beside it.
- **The library in a zip.** `scripts/python-zip.py` packs the standard library into `lib/python314.zip` (one open file instead of thousands of small ones on FAT) but leaves `ensurepip` and `venv` as directories (its `UNZIPPED`), since pip opens its bundled wheel as a file.
- **The census, then the tests.** `make python-census` runs `tests/py/census.py` under `strace` on the host and writes `tests/regression/census-python.txt`; `TestCensusPython` in `kernel/proc` fails for any call there that Burrow does not serve. Then CPython's own tests: `tests/py/regrtest-list.txt` names the files run (`make python-host-tests` on the host, `make python-tests` on Burrow, hours under TCG), `regrtest-compare.py` compares them case by case, `tests/py/skips.txt` names every case that passes on the host and not on Burrow with its reason, and `regrtest-ignore.txt` lists the cases that hang their file.

On Burrow, `python3` is `/opt/python/bin/python3`, in a login's `PATH` (`/etc/profile`) when the disk is mounted. `make run-unix` attaches it when it is built; `make python-demo-smoke` is the whole M29 session and `make python-bench` its speed beside the host's.

## Building on Burrow (W30)

Since W30 a port can also be built on Burrow itself: `make gcc` builds GCC 14.3 (C and C++), binutils 2.44 and make 4.4.1 static for musl onto the ext2 `GCCDATA` disk, which the kernel mounts at `/opt/gcc` (`/opt/gcc/bin` is in a login's `PATH`; `make run-unix` attaches it). `gcc` and `g++` build static or dynamic programs against musl (`/lib/ld-musl-x86_64.so.1` is on every root), `ar`, `nm`, `objdump` and `readelf` work, and `make -j` uses every CPU. The tools a build calls are busybox's applets (`awk`, `sed`, `diff`, `patch`, `install`, `tar`, `find`, `mktemp` and more; `user/busybox.config`), so autoconf-free makefiles and Kbuild work; a configure script that wants bash or Perl does not yet. Building is slower than the host's (`make gcc-bench`: four to nine times under KVM), and unpacking a big tarball is slow on ext2 (RISKS R-11). Python C extensions: the PYDYN disk's `/opt/pydyn/bin/python3` (`make python-dyn`) is dynamic, its sysconfig names `gcc`, and pip builds an extension in a venv (`tests/gcc/pyext` has a build backend of its own, since setuptools is not on Burrow yet).

## Node.js (W31)

`make node` builds Node 24 LTS for Burrow (`scripts/node.sh`) with W30's cross GCC 14, onto the ext2 `NODEDATA` disk at `/opt/node` (`node`, `npm`, `npx`, `corepack` and the headers for addons; `/opt/node/bin` is in a login's `PATH`, and `make run-unix` attaches the disk):

- **One toolset.** Host and target are both x86-64, so the build's own tools (`mksnapshot`, `torque`) are musl programs too and run on the host: configure with `--no-cross-compiling`, and gyp's make files rather than ninja (V8's inspector headers list both toolsets, which ninja refuses).
- **Partly static.** `--partly-static` links libstdc++ and libgcc in and leaves musl dynamic, so `node` can `dlopen` native addons; a `--fully-static` node cannot ("Dynamic loading not supported").
- **The census, then the tests.** `make node-census` (`tests/node/census.js` under strace, `--jitless` and with the JIT; `TestCensusNode`), then Node's own `test/parallel` files: `tests/node/test-list.txt` (what passes on the host, `make node-host-tests`), `make node-tests` on Burrow (about 35 minutes under KVM), `tests/node/compare.py` against `tests/node/skips.txt`.
- **npm without the internet.** `make npm-packages` fetches pinned tarballs once; `tests/smoke/npm-registry.py` serves any directory of `<name>-<version>.tgz` as a registry (package documents with `dist.integrity`), and Burrow points `npm_config_registry` at it. For addons, node-gyp wants `npm_config_nodedir=/opt/node` (it would download Node's headers otherwise), `python3` (the PYDATA disk) and `g++`/`make` (GCCDATA); `tests/node/addon` is the example.

What Burrow's `g++` links dynamically needs `libstdc++.so.6` from `/opt/gcc/lib64`: the ext2 root's `/etc/ld-musl-x86_64.path` names it, so nothing needs `LD_LIBRARY_PATH` there (an initrd boot has no such file). `make node-demo-smoke` is the whole M31 session and `make node-bench` its speed beside the host's.

## Dynamic linking (W18)

Burrow runs dynamically linked programs since W18: `execve` loads the program and the interpreter its `PT_INTERP` names, starts the interpreter with `AT_BASE` in the auxiliary vector, and musl's loader does the rest. The initrd's `/lib` holds musl's loader, `/lib/ld-musl-x86_64.so.1` (the `libc.so` of the host's `musl-gcc`, `MUSL_LOADER` in the Makefile), and the libraries; `/lib` is on the loader's default path, so nothing needs `LD_LIBRARY_PATH`. To port a dynamic program: build it with `musl-gcc` without `-static` (shared libraries with `-shared -fPIC`), check it on the host's Linux first with `LD_LIBRARY_PATH` at the build's libraries, and put its libraries in the initrd's `/lib`; `user/dyn/` (`dynhello`, a library it links against and a plug-in it opens with `dlopen`) is the example. Everything that existed before W18 is still static, and static stays the simpler way to ship one program; dynamic linking is for sharing code between several and for plug-ins. Shared Qt and X libraries are later work.

## Qt (W15)

Qt widget programs run on Burrow with no X server: Qt's `linuxfb` platform draws on `/dev/fb0` and its own evdev handlers read the keyboard and mouse. `scripts/qt.sh` (`make qt`) builds qtbase 6.12.0 twice: for the host, because a Qt cross build runs the host's `moc`, `rcc` and `uic` (`-qt-host-path`), and statically for Burrow with musl.cc's GCC 11.2.1. The Burrow configure line, beyond `-static -release -nomake examples -nomake tests`:

```
-qpa linuxfb -no-opengl -no-feature-vulkan -no-xcb -no-dbus -no-glib -no-icu -no-fontconfig
-no-feature-sql -no-openssl -no-libjpeg -no-libinput -no-libudev -no-feature-inotify
-no-tslib -no-mtdev -no-xkbcommon -no-feature-gtk3
-qt-zlib -qt-libpng -qt-freetype -qt-harfbuzz -qt-pcre
```

Off, and why: OpenGL and Vulkan (no GPU), xcb and GTK (no X server), D-Bus and GLib (no session bus or GLib event loop), ICU (Qt's own Unicode tables are enough), fontconfig (fonts are named by directory instead), libinput, libudev, tslib, mtdev and xkbcommon (Qt's built-in evdev handlers and keymap need none of them), inotify (Burrow has none: `QFileSystemWatcher` falls back to polling), SQL, OpenSSL and JPEG (not needed yet). Every library Qt does use is bundled, so the cross build never looks at the host's; `PKG_CONFIG_LIBDIR=/nonexistent` makes sure. Programs build with Qt's own `lib/cmake/Qt6/qt.toolchain.cmake`, and a static program links only the platform plugins its CMake file names (`qt_import_plugins`: linuxfb, and offscreen for host checks).

The environment Qt finds its devices and fonts in, instead of udev and fontconfig (`user/qt/qt.env`, on the Qt disk; the kernel adds it to every program's environment):

```
QT_QPA_PLATFORM=linuxfb:fb=/dev/fb0
QT_QPA_EVDEV_KEYBOARD_PARAMETERS=/dev/input/event0:grab=1
QT_QPA_EVDEV_MOUSE_PARAMETERS=/dev/input/event1
QT_QPA_FONTDIR=/opt/qt/fonts
XDG_RUNTIME_DIR=/tmp
```

What Qt needed from Burrow that nothing else had: `waitid` (QProcess) and `FIONREAD` on pipes (BUG-0016); the census of its system calls on Linux (`make qt-census`, `tests/regression/census-qt.txt`) found everything else already there, but a census counts calls, not ioctl requests. Qt is LGPLv3/GPL: a static program must come with what lets you relink it, which here is Qt's pinned source download and `scripts/qt.sh`.

**Qt over xcb (W32-S05).** The same static binaries draw in X windows too: `scripts/qt-xcb.sh` builds what Qt's xcb platform links, static, with the ports' toolchain over W16's X sysroot (the xcb-util libraries, -image, -keysyms, -wm, -renderutil and -cursor, which Qt 6.5 and later want, and libxkbcommon with its X11 half, reading Xorg's keymaps in `/opt/x11/share/X11/xkb`; bison for the host for its grammar), and gathers them with libxcb into one sysroot whose pkg-config files name it as `/`: the toolchain file's `CMAKE_FIND_ROOT_PATH` and `PKG_CONFIG_SYSROOT_DIR` point at it, as CMake looks for every path under its roots (a root of `/` found the host's `/usr/include/X11`). Qt's `FindXCB` links only `libxcb.a`, so libXau's and libXdmcp's objects go into that copy of it. qtdemo and qtpad import `QXcbIntegrationPlugin` beside linuxfb; `startx` gives its session `QT_QPA_PLATFORM=xcb` (the Qt disk's `qt.env` says linuxfb for the console), and both show an ordinary window there rather than a full-screen one, which dwm would keep the focus on. What Burrow needed: a `recvmsg` into more than 1 MiB is a short read (BUG-0102: Xorg reads Qt's 3 MB image request at once and dropped the client). Qt's MIT-SHM check fails on Burrow (`xcb_shm_attach() failed`, not looked into yet), so it sends its images whole, slower but correct. `make qt-x11-smoke`; `make qt-census` also runs qtpad over xcb.

## X11 (W16)

The desktop is an X server and its clients built static for musl: `scripts/x11.sh` (`make x11`) fetches pinned sources once into `~/.cache/burrow-x11`, builds each library into a sysroot there with the ports' musl cross compiler, and puts the programs into `build/x11-root`, the tree that becomes the X disk at `/opt/x11` ([DESKTOP.md](DESKTOP.md) is how to use it). The libraries, in build order: zlib 1.3.1, expat 2.6.4, FreeType 2.13.3, xorgproto 2024.1, xtrans 1.5.2, libXau 1.0.12, libXdmcp 1.1.5, libpthread-stubs 0.5, xcb-proto and libxcb 1.17.0, libX11 1.8.12, libXext 1.3.6, libXrender 0.9.12, libXinerama 1.1.5, fontconfig 2.15.0, libXft 2.3.9, and for the server libfontenc 1.1.8 and libXfont 1.5.4 (version 1: TinyX predates libXfont2). Then TinyX (`Xfbdev`, a 2024 commit of tinycorelinux/tinyx), dwm 6.5, st 0.9.2 and dmenu 5.3 with `user/x11/*-config.h`, and Doom's engine with an X backend of ours (`scripts/x11-doom.sh`).

Every autotools package is configured the same way, so nothing probes the host's libraries:

```
--host=x86_64-linux-musl --prefix=<sysroot> --disable-shared --enable-static
CC=x86_64-linux-musl-gcc PKG_CONFIG_LIBDIR=<sysroot>/lib/pkgconfig:<sysroot>/share/pkgconfig PKG_CONFIG_PATH=
CC_FOR_BUILD=gcc            (libX11's makekeys runs on the host; xcb-proto needs the host's python3)
```

Beyond that, per package: `--enable-malloc0returnsnull` for libX11, libXext, libXrender and libXinerama (it cannot be probed when cross compiling); FreeType with zlib only (`--with-png=no --with-bzip2=no --with-harfbuzz=no --with-brotli=no`); libX11 `--disable-xf86bigfont`; libXfont `--disable-fc --disable-snfformat --enable-freetype`; fontconfig `--sysconfdir=/opt/x11/etc --with-default-fonts=/opt/x11/fonts/ttf --with-cache-dir=/tmp/fontconfig --disable-cache-build`, installed into a staging tree because its configuration belongs on the X disk, not in the sysroot. TinyX is `autoreconf`ed in a copy, patched (`user/x11/patches/`, each patch says why) and configured `--disable-xvesa --enable-xfbdev --disable-xdmcp --disable-xdm-auth-1 --with-default-font-path=/opt/x11/fonts/misc`, then linked `-all-static`. The suckless programs use their own Makefiles with `LIBS="-static <the X libraries>"`; static linking needs the whole chain spelled out: `-lXft -lfontconfig -lexpat -lfreetype -lz -lXrender -lXinerama -lXext -lX11 -lxcb -lXau -lXdmcp`.

Fonts: the server needs the core fonts `fixed` and `cursor`, made from font-misc-misc and font-cursor-misc's BDF files with the host's `bdftopcf` and `mkfontdir`; their aliases are rewritten from ISO 8859-1 to ISO 10646-1 names, because upstream derives the 8859 sets with `ucs2any` and the build does not. Xft's fonts are DejaVu (W15's download), found through `user/x11/fonts.conf`. Xlib's locale database goes on the disk too (`XLOCALEDIR`): without it `XOpenIM` fails, which dmenu does not survive, and UTF-8 window titles cannot be set.

Off, and why: shared libraries (Burrow has no dynamic loader), XKB (TinyX has none; doomgeneric's own Xlib backend needs it, so Doom has ours), GLX and Xvideo (not in TinyX's build), while MIT-SHM, which TinyX builds, works since W18 (Burrow's SysV shared memory; Doom's X backend uses it, linking `-lXext`), xvesa (no VESA BIOS calls in a 64-bit kernel), XDMCP and its authentication (no network, no display manager), fontconfig's cache build (it would run the target's `fc-cache` on the host), and the libraries' documentation.

The environment (`user/x11/x11.env`, on the X disk; the kernel adds it to every program's environment, replacing a default of the same name):

```
DISPLAY=:0
PATH=/opt/x11/bin:/bin
XLOCALEDIR=/opt/x11/share/X11/locale
FONTCONFIG_FILE=/opt/x11/etc/fonts/fonts.conf
```

What X needed from Burrow: interval timers and `SIGALRM` (the server's scheduler), `KDGKBENT` (the server reads the keymap from the console), a mousedev-exact `/dev/input/mice` (BUG-0018), `statfs`, `fadvise64`, `mremap` and `link` answering `-EPERM` (fontconfig), pseudo-terminals with controlling terminals (st), ioctl requests read as 32 bits (BUG-0019), and `#!` scripts in `execve` (dmenu_run). `make x11-census` runs the clients against the host's Xvfb under strace and compares their calls with `tests/regression/census-x11.txt`; the server cannot run on WSL's console, so Burrow's own unimplemented-call log is its census. Licences: the X libraries are MIT-style, TinyX's changes GPLv3 on an MIT base, dwm, st and dmenu MIT/X; the pinned downloads and the scripts are what lets you rebuild them.

### Xorg (W32)

Since W32-S01 the server is Xorg 21.1, built by `scripts/xorg.sh` (`make xorg`, after `make x11 gcc python`) with W30's cross GCC 14 into the same X tree: `bin/Xorg` (a dynamic program: it loads `fbdev_drv.so`, `evdev_drv.so`, `libfbdevhw.so` and `libshadow.so` with `dlopen` through musl's loader), `bin/xkbcomp`, `share/X11/xkb` (xkeyboard-config, copied whole: its `X11/xkb` link is absolute), `etc/X11/xorg.conf`. The libraries it needs are linked in static and `-fPIC` (meson with `-Dprefer_static=true`, so pkg-config's private libraries come along; libxcvt makes only a shared library, so its one file is built by hand), and the build checks that Xorg needs nothing but `libc.so`. Meson's options leave out GL, DRM, udev, logind, XDMCP and `int10`; PCI access stays on, because xf86-video-fbdev's maintained path assumes it (with no `/sys/bus/pci` it finds no devices and opens `/dev/fb0` by name), and DGA is on because the driver includes its header. evdev needs libudev and mtdev to build: libudev is `user/x11/xorg/udevstub.c` (`udev_new` is NULL, which evdev takes as "not virtual"), and mtdev came from Debian's mirror, its sha256 checked against Debian's source package, because its own site's certificate had expired.

What Xorg needed from Burrow: `/sys/class/graphics/fb0/device/subsystem`, a link to the platform bus (`kernel/cmd/kernel/sysfs.go`; fbdevhw refuses a framebuffer it cannot place), whole-event writes to `/dev/input/event*` (BUG-0095), and nothing else from the kernel: no system call went unanswered. From its configuration: `AutoAddDevices` on although nothing hotplugs (BUG-0094), and `-retro` for the root weave the screen checks expect.

## GTK (W32)

GTK 3 is the first port built as shared libraries on purpose: `scripts/gtk.sh` (`make gtk`) installs glib, pango, cairo, gdk-pixbuf, atk, GTK and the X client libraries with prefix `/opt/gtk` into a staging tree, and every library and program carries the rpath `/opt/gtk/lib`, so musl's loader finds them on the `GTKDATA` disk with no `LD_LIBRARY_PATH` and no `/etc/ld-musl-x86_64.path` entry. HarfBuzz is C++, so `libstdc++.so.6` and `libgcc_s.so.1` from W30's cross toolchain ship in the same directory; the build ends by checking that every `NEEDED` name is in the tree or is musl's `libc.so`.

Cross-building with meson: a cross file with `sys_root` (pkg-config's sysroot, so `-I` and `-L` point into the staging tree), `needs_exe_wrapper = true` and an exe wrapper that sets `LD_LIBRARY_PATH` for that one program (the build machine runs musl programs through its own `/lib/ld-musl-x86_64.so.1`, so meson's checks and the census run there); `--wrap-mode=nodownload`. glib's generators (`glib-compile-resources`, `glib-mkenums`, ...) come from a host build of the same glib, symlinked over the staged copies, because later builds find them through glib's pkg-config file. Packages that bit: libffi installs into `lib64` unless told `--libdir`; pango 1.58 wants fontconfig 2.17 or newer (fontconfig publishes those through its GitLab, not its old release page) and fontconfig 2.18 wants meson 1.11; gdk-pixbuf wants shared-mime-info unless `-Dgio_sniffing=false`; at-spi2-core wants libxml2 even for atk alone; GTK's X11 backend wants atk-bridge (D-Bus), made optional by `user/gtk/patches/gtk3-no-atk-bridge.patch`, and libepoxy's GLX header (`-Dglx=yes`; libGL is loaded only if a program asks for OpenGL).

The environment (`user/gtk/gtk.env`): `XDG_DATA_DIRS=/opt/gtk/share` (GSettings schemas compiled at build time), `GSETTINGS_BACKEND=memory`, `NO_AT_BRIDGE=1`, `GDK_BACKEND=x11`, `FONTCONFIG_FILE=/opt/gtk/etc/fonts/fonts.conf` (DejaVu on the GTK disk and the X disk's fonts, its cache in `/tmp`). `make gtk-census` runs the widget factory and the demo on the host's Xvfb under strace: all 64 calls were already served.

**gedit (W32-S04)** builds on the same staging tree (`scripts/gtk-gedit.sh`): ICU, enchant, gspell, libhandy, gsettings-desktop-schemas, libpeas 1 and gedit's own libgedit-gfls, -amtk, -gtksourceview and -tepl, then gedit 51 with its C plugins (no Python or Lua: `-Dpython3=false -Dlua51=false` for libpeas). What bit: ICU cross-builds from a host build of itself (`--with-cross-build`) and builds its 31 MB of data only when its tools are built too (`--disable-tools` leaves a 12 KB stub); enchant's Makefile runs `groff -Thtml` for its manual (a stub `groff` on `PATH`) and its install changes into a providers directory none of the providers made; gedit always generates GObject introspection data, which only its Python plugins read (`user/gtk/patches/gedit-no-gir.patch` makes it an option); the link of a program over ICU needs `-rpath-link` to libstdc++'s directory; meson's i18n module wants the host's `msgfmt` (gettext built for the host). gedit's own libraries publish no tarballs, so their GitLab tag archives are pinned. **Icons:** Adwaita 51 is SVG and Burrow has no SVG loader (librsvg is Rust; the user chose PNGs, 2026-11-25), so `scripts/gtk-icons.sh` runs the host's `gtk-encode-symbolic-svg` over its symbolic icons into GTK 3's `.symbolic.png` at 16, 24, 32 and 48 pixels with an `index.theme` of its own and a cache from `gtk-update-icon-cache`; hicolor gets no index, which would hide the icons GTK keeps in its resources (the widget factory aborted on `image-missing` with a two-directory one). gedit's census found `dup`, `fchmod`, `fchown` and `fsync` (its save), all served; on Burrow glib's `faccessat2` with `AT_SYMLINK_NOFOLLOW` was refused (BUG-0100). The GTK disk grew to 256 MB.

**Your own GTK program (W32-S06).** A `.c` file in `user/gtk/` is built by `make gtk` into `/opt/gtk/bin` with the same cross compiler, flags and `pkg-config --cflags --libs gtk+-3.0` as the stack (`scripts/gtk-stack.sh`); `user/gtk/gtkbench.c` is the example `make gtk-bench` runs. What to expect: a GTK program's start on Burrow is eight to ten times the host's (2 s to a first frame under KVM, gedit 4 s), almost all of it musl's loader reading and relocating the shared libraries from ext2 at every start (PIT-127), while drawing is under twice the host's.

## SDL and the emulators (W40)

SDL2 and everything built on it go on the ext2 `EMUDATA` disk at `/opt/emu` (`build/emu-root`, `user/emu/emu.env`), shared libraries with the rpath `/opt/emu/lib` as GTK's are under `/opt/gtk`. `scripts/sdl.sh` (`make sdl`) pins SDL's tarballs and reuses the X cache's and the GTK cache's pinned sources for the X client libraries, zlib, libpng and FreeType, which it builds again under `/opt/emu` so the disk needs no other; `scripts/emu-build.sh` holds the build steps the later ports share (`auto` for autotools, `cmk` for CMake with a toolchain file whose `CMAKE_FIND_ROOT_PATH` is the staging tree).

**SDL2 (W40-S01)** is 2.32 with its X11 driver linked, not loaded (`SDL_X11_SHARED=OFF`: SDL would `dlopen` `libX11.so.6`, and musl's `dlopen` searches the program's rpath rather than SDL's), its OSS driver (`/dev/dsp`, the only sound driver, so `emu.env` names it) and OpenGL loaded on demand; no D-Bus, IBus, udev, Wayland or kmsdrm. SDL builds its test programs only against its static library, so that is built too, and nine tests ship (`share/sdl-tests`: `testsprite2`, `testgamecontroller`, `testgl2` ...) with the pictures they load. CMake gives installed programs no rpath of their own unless `CMAKE_BUILD_WITH_INSTALL_RPATH` is set; a program built by hand should not use `pkg-config --libs sdl2`, whose `-Wl,-rpath` names the staging tree. SDL2_mixer uses its built-in decoders (stb_vorbis, dr_flac, minimp3, Timidity) and SDL2_ttf FreeType without HarfBuzz. `make sdl-census` (sdltest and testsprite2 on the host's Xvfb) found 44 calls, all served. Under a bare environment SDL's windows have no `WM_NAME`, only their class: look them up by class (`xdotool search --class`; `xfocus` takes either), and dwm floats them because SDL fixes their size.

**SDL on the console (W40-S02)** is a video driver of Burrow's, `burrowfb` (`user/emu/sdl/SDL_burrowfb.c`, copied into SDL's tree; `user/emu/sdl/burrowfb.patch` registers it after X11, so a program with no `DISPLAY` gets it, or with `SDL_VIDEODRIVER=burrowfb`). It maps `/dev/fb0` (32 bits a pixel, either colour order) and puts a window at the screen's top-left corner, unscaled and clipped, so window and screen coordinates agree for the tablet; a fullscreen window is the mode's size. Frames are SDL's window surface copied row by row for each changed rectangle, never read back from the write-combining framebuffer. Input is SDL's own evdev code, which without udev found no devices: the patch scans `/dev/input/event0..31` and classes each by its `EVIOCGBIT` answers as udev would. Opening `/dev/fb0` and `event0` is all the console needs to stand aside; it takes its screen and keyboard back when the program exits, even by SIGKILL. A program rebuilt against this SDL needs nothing else; one that wants a scaled picture asks SDL's renderer for a logical size in a fullscreen window.

**Gamepads (W40-S03)** are Linux's: a USB gamepad or joystick (a HID interface whose report descriptor is one, `kernel/usb/report.go`, mapped as Linux's hid-input maps it, `padmap.go`) or a device a program makes through `/dev/uinput` is `/dev/input/eventN` (from 3 up) and `/dev/input/jsN`, made and removed at run time with IN_CREATE and IN_DELETE on `/dev/input` for inotify readers (`cmd/kernel/inputs.go`). SDL's joystick code needs no udev: it watches `/dev/input` with inotify and maps a pad with its built-in controller database, or by its evdev codes when the pad is not in it. `user/padtest` makes a test pad (Xbox 360 ids, so SDL names it "X360 Controller"); `padtest play` plays a few presses, which is how a smoke has a gamepad, since QEMU has none to emulate. Two Linux details that matter: joydev's INIT events describe the state at the first read, not at the open, and a removed device's readers get ENODEV even with events still queued.

## Developer tools (W34)

Everything here lands on the ext2 `DEVDATA` disk at `/opt/dev` (`build/dev-root`, `scripts/mkext2.py`); `scripts/git.sh` empties its `bin/`, `libexec/` and `share/` first, so `make git` comes before `make nvim tmux fzf rust-tools`. [DEVELOPING.md](DEVELOPING.md) is how to use them.

**git (W34-S01, S02)** is static for musl (`scripts/git.sh`) with HTTPS through the net ports' `libcurl.a` over mbedTLS, given to git's Makefile through `CURLDIR` (its other branch clears `CURL_CFLAGS`); `NO_PERL`, `NO_PYTHON`, `NO_TCLTK`, `NO_GETTEXT`, `NO_EXPAT` (no dumb-HTTP push), `NO_OPENSSL` (git's own hashes), `NO_RUST`, `SKIP_DASHED_BUILT_INS`. The disk carries curl.se's CA bundle and `dev.env` points `GIT_SSL_CAINFO` at it. git's own tests run on Burrow (`scripts/git-suite.sh`, `make git-tests`) with `PERL_PATH` empty in `GIT-BUILD-OPTIONS`, or the host's Perl helpers would be used.

**Neovim (W34-S03, S04)** builds its bundled dependencies (LuaJIT, libuv, luv, lpeg, unibilium, utf8proc, tree-sitter) static with the ports' toolchain (`scripts/nvim.sh`), but nvim itself runs on musl's loader so it can `dlopen` its parsers. CMake found iconv's header in the host's `/usr/include`, which broke the build; the script names musl's. On the screen console it needed `TERM=linux` to mean what Linux's console means: answers to `ESC [ 5 n`, `6 n` and `ESC [ c`, DCS strings swallowed (BUG-0113), and console writes that do not wait for the serial line (PIT-141), or nvim waits out its background-colour query and shows E1568.

**Geany (W34-S05)** shares the GTK stack (`scripts/gtk-geany.sh`, sourced by `gtk-stack.sh`): Geany 2.1 with its own Scintilla and Lexilla, no VTE, no translations or documentation builds. It finds its data by binreloc, which looks up the address of one of its own strings in `/proc/self/maps`: `user/gtk/patches/geany-binreloc-rodata.patch` accepts any mapped file's line (string literals sit in an `r--p` segment now), and Burrow's `maps` had to name file mappings (BUG-0115). GLib 2.90 reaps children with `waitid(P_PIDFD)` and no fallback (BUG-0116).

**tmux, less, fzf, ripgrep and fd (W34-S06, S07).** `scripts/tmux.sh` builds libevent and a wide, static ncurses (no programs, terminfo looked up in `/opt/dev/share/terminfo` first, then PYDATA's), tmux over them (the release ships `cmd-parse.c`, so `YACC=true` only satisfies configure) and GNU less (git pages through `less` on a terminal, and busybox has none: BUG-0118); the host's `tic` compiles the terminfo entries from ncurses' own `terminfo.src`. tmux's server needed a kernel change: after `setsid` a process has no controlling terminal, so it reads the terminals its clients pass it (BUG-0117). `scripts/fzf.sh` builds fzf with the host's Go (`CGO_ENABLED=0`). `scripts/rust-tools.sh` builds ripgrep and fd with rustup's stable Rust in WSL for `x86_64-unknown-linux-musl`, `cargo build --locked` from sha256-pinned tarballs; fd's jemalloc feature is off (musl's malloc, no C build). `make tmux-census` drives tmux, fzf and less on ptys (`tests/tmux/pty.py`) and rg and fd on a tree (`tests/tmux/search.sh`).

**strace (W35-S04).** `scripts/strace.sh` builds strace 7.3 static with the ports' musl cross toolchain, `--enable-mpers=no` (Burrow runs only x86-64 programs) and without libunwind, libdw or SELinux, after `make git`. It needed no configure tricks and no kernel change of its own: W35-S02 and S03's `ptrace` was all it asked for (`make strace-census`: 29 calls). To check a tracer, trace one fixed program on both sides with the same tracer binary and compare lines (`tests/strace/compare.py`), naming only what may differ: addresses, pids, uids, times.

**gdb (W35-S05).** `scripts/gdb.sh` builds gdb 16.3 and gdbserver over GMP and MPFR (W30's cache), gdb's own readline and tmux's wide ncurses for the TUI, without Python, Guile, debuginfod or expat (native gdb reads no XML target description; gdbserver sends its own). Two things to know: libtool drops `-static` from LDFLAGS and from the compiler command alike when it links gdb, so the compilers are `-static-pie` (which it passes on), and `--prefix=/opt/dev` is where gdb looks for its data directory (`share/gdb`). The census (`make gdb-census`) runs gdb alone under strace, since an outer `strace -f` would take gdb's inferior from it; Burrow lacked only `personality`. On Burrow (W35-S06) gdb also needed what a census cannot see because gdb opens files rather than calling: `/proc/<pid>/task/<tid>/mem` (it never falls back to `PTRACE_PEEKDATA`), `/proc/<lwp>/status` for each thread, and the debug registers for `watch`.
