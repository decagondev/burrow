# W51 Quality of life  (M51)  — status: done

Goal: a real PC that is pleasant to use and test on. The screen uses the monitor's own resolution with a font scaled to it. A boot log that scrolled away can be scrolled back, and the last five boots' logs are on the root. Doom in X keeps the keyboard. `burrowfetch` sums the machine up, and btop shows what it is doing.

Why now (the user, 2026-12-16): a short wave after W50 and before choosing between Rust (E42) and the short backlog groups (E50, E55, E56, E62, E65). It takes the open items of E32, Quality of life and faster tests. E32.F04 (`TERM=linux` on the console) was done in W34-S04 and is closed here. About 5 slices.

Where we start (after W50):
- **The console:** `gfx.Console` keeps a grid of cells and redraws changed rows from a copy in memory (BUG-0112). Its VT100 subset is in `gfx/vt.go`. The font is the hand-drawn 5x8 in a 6x10 cell (`gfx/font.go`, with a C copy in `common/font5x8.c` checked by `cfont_test.go`), drawn at scale 2 below the 96-pixel title band: 12x20-pixel cells, 85x33 of them at 1024x768. ASCII only: each byte of a UTF-8 character draws as the box glyph. There is no scrollback.
- **The screen:** the Go images ask for `VIDEO ?= 1024x768x32`. The UEFI loader sets the first GOP mode that fits (`loader/efi/gop.c`, with the pure part in `gopmode.c`). Without a fitting mode, the firmware's mode stays. On a 1920x1080 monitor the E73 draws 1024x768, scaled and blurred by the monitor.
- **The kernel's log:** `klog.Ring` keeps the last 512 lines for `dmesg` and the boot report (BUG-0077). Nothing is written to disk. `/var/log` exists on every ext2 root, and the hardware report already writes `/var/log/hw.txt`.
- **Doom in X:** `user/x11/doom/doomgeneric_x11.c` never grabs the keyboard (BUG-0083).
- **Process viewers:** busybox `top`. `/proc` has each process's `stat`, `statm`, `status` and `io`, plus `/proc/net/dev` (W48-S05), `/proc/diskstats` (W47-S01) and `/sys/devices/system/cpu` (W44-S04). There is no `/sys/class/hwmon`.

Design (proposed, and taken with the user's answers at the end):
- **Kernel and loader changes are small and host-tested:** the console's scrollback and font scaling in `kernel/gfx` with table tests, and the mode choice in the pure `gopmode.c` with C unit tests.
- **New programs:** `burrowfetch` is Burrow's own C program, in the initrd's `/bin` so every image has it. btop is ported static with W30's cross GCC onto DEVDATA (`scripts/btop.sh`, `make btop`), pinned by sha256 like the other ports.
- **Tests as before:** host tests first, then smokes typed into a boot with pixel checks, on four CPUs and on one.

### [x] W51-S01 Scrollback on the screen console (E32.F02)
- **The history:** `gfx.Console` keeps the lines that scroll off the top, 2,000 rows of cells by default, set by kargs `scrollback=<rows>` with 0 to turn it off. Memory is cells, not pixels: 2,000 rows of 85 cells is about 1.4 MB.
- **Keys:** Shift+PageUp and Shift+PageDown move half a screen, as on Linux. The kernel takes them in the screen console's key path, so they never reach the terminal or the program. Any other key, or new output, returns to the bottom.
- **Not while a program owns the screen:** with `KD_GRAPHICS`, an open `/dev/fb0`, or X running, the keys pass through untouched. Only lines that scroll off the top of the main screen are kept: a scrolling region, deleted lines and the alternate screen (vi, nvim, less) are not.
- **Proof:**
  - `gfx` table tests: lines kept in order, the limit honoured, the view moving and returning, a clear-screen (`ESC [ 2 J`) kept, a resize.
  - A smoke on go-busybox.img: 300 numbered lines printed; Shift+PageUp brings back line 1's screen, checked by pixel; a key returns to the bottom.

- **Done 2026-12-16:** `kernel/gfx/scrollback.go` (a ring of rows of cells, `SetScrollback`, `ScrollView`; a line feed at the screen's bottom keeps the top row, nothing else does; output returns the view first) with `scrollback_test.go` (order, limit, the view's pixels against a console that printed the same rows, returning, the alternate screen and regions left out); `kernel/vt/scrollkeys.go` picks Shift+PageUp/PageDown out of scancodes; `vtKeys` hands them to `screenOut.scrollView` (`cmd/kernel/screenscroll.go`), which queues a page for a goroutine of its own and declines while a program holds the screen; kargs `scrollback=`. The decoder now types PageUp, PageDown and Insert as Linux's console does (`ESC [5~`, `6~`, `2~`); before, they typed nothing. `make scrollback-smoke` (in `make test`; `keys/scrollback.keys`, `expect/scrollback.txt` and `.screen`) passes on four CPUs and one. The history starts again when a program that held the screen lets go (the console is made afresh, as before).

### [x] W51-S02 The monitor's native resolution (E32.F03)
- **The mode:** a video request of `native` (`mkimage -video native`). The UEFI loader asks GOP's EDID protocols (`EFI_EDID_ACTIVE_PROTOCOL`, else `EFI_EDID_DISCOVERED_PROTOCOL`) for the preferred timing. It sets the GOP mode of that size if the firmware lists one. Otherwise it takes the largest listed mode no bigger than the EDID's size, and failing that keeps the firmware's mode. The choice is in the pure `gopmode.c`, with unit tests over made-up mode lists and EDID blocks. The BIOS path keeps its fixed VBE mode.
- **`VIDEO_UEFI ?= native`** for the UEFI images and the sticks (`usb-all`, `usb-mine`, `usb-initrd`). The BIOS images and every smoke keep their fixed modes, so the expect files and pixel checks are unchanged.
- **A scaled font:** the console keeps its scale of 2 up to 2,559 pixels wide (1920x1080 gives 160x49 cells below the band) and takes the width divided by 1,280 above that (3 at 3840 wide). kargs `fontscale=N` overrides it. The loader's and the nucleus's lines (`common/textgrid.c`) use the same rule, so the early boot is readable too.
- **Programs follow on their own:** `/dev/fb0`, Xorg's fbdev driver, Qt's linuxfb and SDL's burrowfb read the mode they are given. `fb-smoke` already checks an odd mode and pitch.
- **Proof:**
  - C unit tests of the choice.
  - `make uefi-smoke` gains a half booting go-uefi-native.img under OVMF with QEMU's `-device VGA,edid=on,xres=1600,yres=900`: the console at 1600x900 and scale 2, checked by pixel, and `/dev/fb0` reporting 1600x900.
  - The E73 is the user's to check by hand, as in W49.

- **Done 2026-12-16:** `mkimage -video native` (a request of 0x0x32, refused for BIOS images); `loader/efi/edid.c` (pure: header, checksum, the first detailed timing's active size; `tests/unit/c/test_edid.c`) and `gop.c`'s `set_native_mode` over the EDID protocols (`efi.h`'s GUIDs and `struct efi_edid`), else the firmware's mode stays. Found while testing: OVMF installs no EDID protocol but sets QEMU's EDID size itself (1600x900 with `xres=1600,yres=900`, 1280x800 without), so the firmware's mode is the monitor's size there as on real firmware, and the EDID path is proved by the unit tests only. `VIDEO_STICK ?= native` for `burrow-initrd-usb.img` and `go-all-uefi.img` (usb-all, usb-mine); their smokes add `STICK_EDID` (QEMU's VGA saying 1024x768), so their pixels are unchanged. `burrow-usb.img` keeps go-unix-uefi's fixed mode. `gfx.ConsoleScale` (2 up to 2,559 pixels, then width/1,280) and kargs `fontscale=`; the loader's and the nucleus's lines (`common/textgrid.c`) already scaled by width. `uefi-smoke` boots `go-uefi-native.img` at 1600x900 (`expect/boot_to_go_uefi_native.txt`, `.screen`).

### [x] W51-S03 Boot logs, Doom's keyboard and burrowfetch (E32.F05, F06, F07)
- **Boot logs:** the Go kernel keeps every line of this boot in memory, not just the ring's last 512. That includes the nucleus's lines, which it hands over through a new call if they are cheap to keep (`golog.c` already keeps its tail). Once a writable root is mounted, the boot rotates `/var/log/boot.log` to `boot.log.1` through `.4`, keeping five boots, and writes the lines so far. New lines are appended as they come, and the syncer flushes them. Without a writable root it uses `/tmp/boot.log`, as the hardware report does. kargs `bootlog=off` turns it off.
- **Doom in X:** Doom's X front end grabs the keyboard when its window gets the focus and lets go when it loses it, so keys no longer reach st behind it (BUG-0083, closed with a test: x11-smoke types into Doom started from st and checks that st's line is unchanged).
- **`burrowfetch`:** a static C program (`user/burrowfetch.c`) prints a burrow logo in ANSI colours beside the OS and version (`uname`), the kernel's wave and commit, uptime, CPU model and count, memory used with the page cache apart, each mounted disk's use, the screen's mode (`/dev/fb0`), the shell, and the number of processes. With `--no-logo` or a pipe it prints plain lines.
- **Proof:**
  - `user/burrowfetch` in `make ports-smoke`, its fields checked against `/proc` and `uname`.
  - `make unix-smoke`'s second boot finds boot 1's log as `boot.log.1` and this boot's as `boot.log`, each with its markers.
  - x11-smoke's Doom check.

- **Done 2026-12-16:** `klog.BootLog` (every line in memory up to 4 MiB, written only by `Flush`, so a file system that logs cannot deadlock it; `RotateBootLogs` keeps five) behind `cmd/kernel/bootlog.go`, started after `mountData` and flushed by the syncer and before every restart and power-off (now logged before the sync, so they are the file's last lines); the nucleus keeps its lines in `nucleus/nulog.c` (32 KiB, under kprintf's guard) for `nu_klog_read` 0x1039, read once at the start; ext2 files are written at their end through `OpenBlocks`, others whole. `tests/smoke/bootlog-check.sh` in `unix-smoke`. Doom's grab as BUG-0083 says, proved by a marker in x11-smoke (the bug left open for the E73). `user/burrowfetch.c` with `--no-logo` and `--check` (uname, sysinfo, sysconf), in `make ports-smoke` and on the host first.

### [x] W51-S04 btop (E32.F08)
- **The port:** btop 1.4 (C++20, no ncurses) static with W30's cross GCC onto DEVDATA by `scripts/btop.sh` (`make btop`, after `make git`), with its themes in `/opt/dev/share/btop`. Its census runs on the host under strace (`make btop-census`, `TestCensusBtop`), and every call it makes is served or named.
- **What it reads:** CPU use, frequency and cache sizes from `/proc/stat`, `/proc/cpuinfo` and `/sys/devices/system/cpu`; memory from `/proc/meminfo`, with the page cache; each disk's use and I/O from `statfs` and `/proc/diskstats`; network rates from `/proc/net/dev`; processes from `/proc/<pid>/` (sorting, a tree, `k` sending signals). Temperatures need `/sys/class/hwmon`, which Burrow lacks, so that panel stays empty. Any file it wants that is missing is added to procfs or named.
- **The console:** btop draws boxes and graphs in UTF-8, which the console shows as box glyphs. The console learns UTF-8: it decodes characters and draws Unicode's box-drawing (U+2500-257F), block-element (U+2580-259F) and braille (U+2800-28FF) characters as lines, blocks and dots built from the cell rather than from font data. Every other character outside ASCII draws as one box glyph instead of one per byte. This also helps tmux's and nvim's borders on the console. btop runs on the console with its `--tty_on` 16-colour mode and in st under dwm.
- **Proof:**
  - `gfx` tests of the decoder and the drawn characters.
  - `make btop-smoke`: burrow on go-unix.img with DEVDATA runs btop on the console, then in st under dwm. Each time a busy loop (`yes > /dev/null`) appears at the top of the process list and is killed from btop with `k`, checked by pixel. e2fsck.

- **Done 2026-12-16:** `scripts/btop.sh` builds btop 1.4.8 (`STATIC=true GPU_SUPPORT=false`, W30's cross GCC 14) into DEVDATA's `bin` with its themes in `share/btop/themes`. `make btop-census` runs `tests/btop/pty.py` (btop filtered to a busy loop, which it kills, on a pty in tty and UTF-8 modes) under the host's strace: 41 calls, all served, no file missing (`TestCensusBtop`). The console decodes UTF-8 (`gfx/utf8.go`; a cell holds a rune) and draws box drawing, block elements and braille from the cell (`gfx/cellchars.go`); anything else outside ASCII is one hollow box. `make btop-smoke` (`keys/btop.keys`, `expect/btop.txt`, `btop.screen`, 10 pixel checks) kills the loop from btop on the console (`-t`) and in st. Three kernel bugs stood in the way, none of them btop's: BUG-0218 (the serial drainer yielded the CPU every 16 bytes), BUG-0220 (a key's escape sequence reached a raw reader in pieces, so btop took Down for Escape) and BUG-0221 (every console byte waited for COM1, so a full-screen program drew a frame every few seconds and btop's menus never showed). The console also learned `ESC [ s` and `ESC [ u` (save and restore the cursor, as Linux's console), which btop's dialogs are drawn from. The smoke's busy loop is bash spinning in user space under the name `yes`: a real `yes` spends its time in write calls, whose service Burrow does not bill to the caller (W23-S02), so btop showed it at 0% and on one CPU the top row could be btop itself. btop's temperature panel stays empty: Burrow has no `/sys/class/hwmon`.

### [x] W51-S05 M51
- **The demo:** `make qol-demo-smoke` (in `make test`). go-unix-uefi.img under OVMF on q35 at a native 1600x900 from QEMU's EDID, with DEVDATA and the X disk:
  - burrowfetch after login;
  - 300 lines scrolled back with Shift+PageUp;
  - btop on the console, then startx and btop in st;
  - Doom from st holding the keyboard;
  - a restart, after which `/var/log/boot.log.1` holds the first boot's log;
  - e2fsck.
- **Docs:** ARCHITECTURE.md §7.36, REAL_HARDWARE.md (native resolution, scrollback, boot logs), DESKTOP.md (btop), and RISKS if anything is found. E32 is closed in BACKLOG except F03's later part (mode setting goes to E41).
- **The owner's stick:** `make usb-mine` rebuilt at the wave's end, so the E73 gets the native screen.

Proof: the demo on four and one CPUs, and the suite at the wave's end (`PAR_JOBS=2`).

- **Done 2026-12-17:** `make qol-demo-smoke` boots `go-unix-native-uefi.img` (go-unix's payloads, `-video native`) under OVMF on q35 with QEMU's `VGA,edid=on,xres=1600,yres=900`, a fresh copy of the test root and DEVDATA and the X disk on virtio-blk (`tests/smoke/keys/qol-demo.keys`, `expect/qol-demo.txt`, `.screen` with 23 pixel checks). Burrow logs in; burrowfetch says `Screen: 1600x900, 32 bits`: with `/dev/fb0` in the `video` group burrow cannot open it, so burrowfetch reads the mode from `/sys/class/graphics/fb0/virtual_size` and `bits_per_pixel`, which `cmd/kernel/sysfs.go` now writes from `bga.Current()`; burrowfetch is on every ext2 root (`ROOT_BURROWFETCH`). 300 lines are scrolled back with Shift+PageUp and forward again; btop on the console and in st under dwm each kill a busy loop; Doom from st takes the keyboard and quits; `su -c reboot`; after the restart `boot.log.1` starts with the nucleus's first line and ends with the restart, checked on Burrow and again by debugfs with `boot.log` ending in the power-off. e2fsck. It passed on four CPUs and on one.
- **Found:** BUG-0222, in the harness: after btop's frames (lines of tens of KB with no newline) each of `sendkeys`' waits ran a backtracking regex over the log, 43 s a poll, so the keys after the restart came after login had given up. It looked for a while like a lost keyboard interrupt in the second boot; time stamps on the monitor's answers showed the keys were sent late, not lost.
- **Open:** BUG-0223: on one CPU, one run in three, btop on the 1600x900 console beside the busy loop quit with "Runner thread stalled for 30s".
- **Docs:** ARCHITECTURE.md §7.36, REAL_HARDWARE.md (the screen's size, scrollback, boot logs, burrowfetch), DESKTOP.md (btop and burrowfetch), BACKLOG (E32 closed but F03's mode setting while running, left to E41). No new risk.

Later: htop (the user chose btop only) · temperatures through `/sys/class/hwmon` (the CPU's own sensors read through MSRs, coretemp's way) · a font with more than ASCII and box-drawing · native resolution on the BIOS path through VBE's DDC · screen modes changed while running (E41).

Decided 2026-12-16 (the user's answers):
1. The monitor's native resolution is part of W51 (E32.F03), not left for E41.
2. btop only. No htop.
3. `/var/log/boot.log` keeps the last five boots.
