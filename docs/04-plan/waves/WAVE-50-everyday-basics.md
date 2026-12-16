# W50 Everyday basics  (M50)  — status: in progress

Goal: the small things a daily machine has. The clock shows local time in a zone the user chose, set from the network and written back to the PC's clock. Jobs run on a schedule, and logs are rotated. The dwm session can copy and paste between programs, take screenshots, lock the screen, show notifications, and keep a status bar with the clock, CPU, memory, network and volume.

Why now (the user, 2026-12-15): a light wave before Rust (now W51), while the host is busy with other projects. Every port here is a small C program or a busybox applet, built in minutes, with no big toolchain. It bundles three backlog epics: E48 Local time, E64 Scheduled jobs and log rotation, and E49 Desktop basics for dwm. About 5 slices.

Where we start (after W49):
- **Time:** the CMOS clock is read once at boot (`drivers/rtc`, taken as UTC). Root can set the wall clock (W37-S05), and busybox `ntpd -q` steps it (audit-ship-smoke). IANA's tzdata is pinned and compiled by the host's `zic` for DOTNETDATA (`scripts/dotnet.sh`), but every ext2 root is UTC with no `/etc/localtime`.
- **Services:** `svc` (W38-S06) runs services sandboxed, with their output to syslogd.
- **X:** Xorg with fbdev and evdev, dwm, st, dmenu and the X client libraries (W16, W32) on X11DATA; GLib, pango, cairo and gdk-pixbuf on GTKDATA (W32). There is no D-Bus daemon yet. `xclipt` (W49-S03) is a test helper, not a user tool.
- **Sound:** `/dev/mixer` (W49-S03, BUG-0215) gives a volume to read.

Design (proposed, and taken with the user's answers at the end):
- **Light builds only.** Each port is pinned by sha256 in its script's cache and built with W30's cross GCC against libraries already built. Nothing here builds a toolchain or a large project.
- **Where things live:**
  - The time zone files, `/etc/localtime`, crond's spool, logrotate and `slock` go on every ext2 root through `scripts/mkroot.py`. `slock` is set-user-id root there, as Xorg is (W25-S05), so it can read `/etc/shadow`.
  - The X tools go on X11DATA, after `make xorg`, by a new `scripts/x11-basics.sh` (`make x11-basics`).
  - `dbus-daemon`, `dunst` and `notify-send` go on GTKDATA, which has GLib, pango, cairo and gdk-pixbuf.
- **Tests as before:** a census on the host under strace for each new program, then smokes typed into a boot with pixel checks. Each slice's smoke runs on four CPUs and on one.

### [x] W50-S01 Local time (E48)
- **Zones:** IANA's tzdata (W48's pin, shared through a small `scripts/tzdata.sh` that `dotnet.sh` also uses) compiled into every ext2 root's `/usr/share/zoneinfo`. `mkroot.py --tz <Area/City>` links `/etc/localtime` (default `UTC`, so the smokes are unchanged), and `/etc/timezone` names it.
- **`tzset <Area/City>`** (a busybox shell script on the root): root changes the zone; refused for others.
- **The clock from the network:** busybox `ntpd` as an svc service (`/etc/svc/ntpd.conf`, off by default, `CAP_SYS_TIME` only), stepping the clock once the network is up and keeping it.
- **Writing the PC's clock back:** a kernel change. `/dev/rtc0` with `RTC_RD_TIME` and `RTC_SET_TIME` (`drivers/rtc` writes the CMOS, in UTC), so busybox `hwclock -w` works and a real PC keeps the time across restarts.
- **Proof:** `make time-smoke`. `date` in a chosen zone across a daylight-saving change. Go's, Python's and Node's local time agree with musl's. ntpd sets a clock started in 2020 from the host. `hwclock -w`, then a restart reads the new time back.

- **Done 2026-12-16:** `scripts/tzdata.sh` (`dotnet.sh` uses it) fills `root-lib/usr/share/zoneinfo`; `mkroot.py --tz` (UTC by default, `USB_TZ ?= Europe/London` on `usb-all` and `usb-mine`); `tzset` and `ntp-hwclock` from `user/root/bin`; `/etc/svc/ntpd.conf` (`needs /etc/ntp.conf`, `caps sys_time`); busybox `HWCLOCK` and `FEATURE_NTPD_CONF`. Two kernel changes: `/dev/rtc0` (and the `/dev/rtc` link) in `drivers/rtc` (`dev.go`, `write.go`: the CMOS written under status B's SET bit in its own form; `RTC_SET_TIME` behind `CAP_SYS_TIME` through `proc.CapIoctler`), and `adjtimex`/`clock_adjtime` (`kernel/proc/adjtimex.go`), which busybox ntpd calls at every update and dies without: the NTP values kept and read back, offsets applied as steps, no kernel PLL. `make time-smoke` (go-svc.img, `tests/smoke/ntp-host.py`, `user/go/tzcheck` copied to the test disk only): ntpd steps a 2020 clock, ntp-hwclock writes it back, musl's `date` and Go agree on London across both 2026 changes and on New York, `tzset`, burrow refused, a restart from the CMOS clock. Python's and Node's local time are checked in the M50 demo (S05), which has their disks, so this smoke stays light.

### [x] W50-S02 Scheduled jobs and log rotation (E64)
- **Cron:** busybox `crond` and `crontab` (turned on in `user/busybox.config`) as an svc service. Per-user crontabs live in `/var/spool/cron/crontabs`, and `crontab` is set-user-id root to write there, as on Linux. busybox has no `at`, so `at` is left for later.
- **Log rotation:** `logrotate` 3.22 (with popt, static for musl) on every ext2 root. cron runs it daily over syslogd's file and the services' logs, by rules in `/etc/logrotate.d`; audit's log keeps its own rotation (W37-S04).
- **Proof:** `make cron-smoke`. A user's job and root's run at the minute they name. A crontab edited by a user and refused to another. logrotate's rotation, compression and kept count checked by the host. The root survives e2fsck.

- **Done 2026-12-16:** busybox `crond` and the set-uid `crontab` (`FEATURE_CROND_DIR` set: allnoconfig leaves busybox's strings empty, and crond looked in `/crontabs`); svc's `crond` service (`/etc/svc/crond.conf`: root keeping `setuid setgid chown fowner dac_override kill`, no `no_new_privs`, as dropbear); `/var/spool/cron/crontabs` 0700 root with root's crontab running logrotate at 03:17 (busybox crond has no `/etc/cron.d`, so the daily run is a line of root's crontab, as on Alpine); logrotate 3.22 with popt 1.19 static for musl by `scripts/logrotate.sh` into every root's `/usr/sbin` (`/etc/logrotate.conf`, `logrotate.d/syslog`: busybox syslogd opens its file again within a second of a move, so no signal is needed); `/usr/sbin` in root's `PATH`. `make cron-smoke`: root's job at the minute it names, burrow's as burrow, burrow refused root's crontab, six forced rotations kept to four with the older three gzipped, syslogd writing on into the new file; the host checks the files and e2fsck.

### [x] W50-S03 Copy, screenshots and a screen lock (E49.F01)
- **Copy and paste:** `xclip` and `xsel`.
- **Screenshots:** `maim` with `slop` (over libpng and the X libraries) for the screen, a window or a region.
- **A screen lock:** `slock`, unlocked by the user's password from `/etc/shadow`.
- **Keys in dwm:** Print saves a screenshot to `~/shots`, Shift+Print a region, Alt+Shift+L locks.
- **Proof:** the census on the host's Xvfb, and `make x11-basics-smoke`:
  - text copied from st and pasted into another program, and the clipboard set from a shell;
  - a screenshot's PNG read back and checked by pixel on the host;
  - slock covers the screen (by pixel), refuses a wrong password and opens for the right one.

- **Done 2026-12-16:** xclip 0.13 (`user/x11/patches/xclip-no-xmu.patch`: its two Xmu atom macros named with `XInternAtom`, sparing libXmu and libXt), xsel 1.2.1 and slock 1.5 (`user/x11/slock-config.h`: group `nobody`, as Burrow has no `nogroup`) built static by `scripts/x11-basics.sh` with libXrandr added to the X stage; slock set-user-id root in every ext2 root's `/usr/bin` once `make x11` built it (`ROOT_SLOCK`, mkroot's `SPECIAL`). **Changed from the plan:** maim and slop are not ported; they would bring libjpeg-turbo, glm, libpng and C++ into the X stage. `user/x11/xshot.c` does their part in one file over Xlib and zlib: the screen, the focused window (`-w`) or a dragged region (`-s`, Esc cancels) as an RGB PNG, or (`-c`) the PNG served on the CLIPBOARD as `image/png`. dwm's keys: Print, Shift+Print (`~/shots/<date>.png`) and Alt+Shift+L (the set-uid slock, else slock from `PATH`). The kernel's evdev keymap lacked Print Screen (`E0 37`, `KEY_SYSRQ` 99): X never saw the key, though USB keyboards already sent it. The census (`tests/regression/x11-linux.sh`) adds xclip and xsel both ways and xshot's file and clipboard PNGs, slock left to Burrow (it needs set-uid root for `/etc/shadow`): seven more calls, all served (`census-x11.txt`). `make x11-basics-smoke`: a row of st dragged with the tablet read back from PRIMARY by xsel and from CLIPBOARD by xclip after Ctrl+Shift+C, a clipboard set by xclip pasted into st, three screenshots the host decodes and checks (`tests/smoke/x11-basics-check.py`: the screen with dwm's bar, the 200x100 region, st's window), slock's input colour over the whole screen, red after a wrong password, the desktop back after burrow's; e2fsck. (Two QMP clicks miss st's 300 ms double-click window: the smoke drags.)

### [x] W50-S04 Notifications and a status bar (E49.F02, F03)
- **Notifications:** `dbus-daemon` (D-Bus 1.16 with expat) starts a session bus from `startx`. `dunst` and libnotify's `notify-send` run over it.
- **A status bar:** `slstatus` puts the clock (local time from S01), CPU, memory, network and volume (`/dev/mixer`) in dwm's bar.
- **Screen settings:** `xrandr` and `xset` (keyboard repeat, the screen saver). With Xorg's fbdev driver the screen's mode is fixed at boot, so `xrandr` only reports it; changing modes waits for a modesetting driver (E41).
- **Proof:** in `make x11-basics-smoke`, a notification drawn and dismissed (by pixel), the bar's clock matching the guest's `date`, and `xset r rate` taking effect.

- **Done 2026-12-16:** the GTK stage builds libXScrnSaver 1.2.5, D-Bus 1.16.6 (meson: no systemd, sockets in `/tmp`), libnotify 0.8.9 and dunst 1.13.2 (X11 only, with dunstctl and dunstify; `user/gtk/dunstrc`: top right below the bar, `#005577`, a left click closes) in `scripts/gtk-notify.sh`, onto the GTK disk with the bus's `session.conf` and service files. `startx` runs the session under `dbus-run-session` when the disk has it, so `notify-send` starts dunst on demand through D-Bus activation; every ext2 root gets a random `/etc/machine-id` (`mkroot.py`). The X stage adds slstatus 1.1 (`user/x11/slstatus-config.h`: CPU, memory, the root's disk use, eth0's receive rate, `/dev/mixer`'s volume, the local date and time, kept under 60 characters so dwm's title keeps the bar's middle), xset 1.2.6 (`user/x11/patches/xset-no-xmu.patch`: Xmu's one error printer in a few lines) and xrandr 1.5.4; the default xinitrc starts slstatus. Censuses: dbus-daemon, dunst and notify-send in `make gtk-census` (D-Bus's sockets and epoll loop: 17 more calls, all served, `census-gtk.txt`; strace only detaches when sent TERM, so the census stops the traced daemons themselves), slstatus, xset and xrandr in `make x11-census` (no new calls). `make x11-basics-smoke` gains the GTK disk: a notification drawn at the top right, counted by `dunstctl`, closed by a click; `xset r rate 300 40` read back by `xset q`; slstatus's line in dwm's bar and its clock as `date`'s. A click on dunst's window needs the PS/2 nudge rdp-smoke uses (BUG-0214, still open).

### [x] W50-S05 M50
- **The demo:** `make basics-demo-smoke` (in `make test`). burrow logs in on go-unix.img with a zone chosen; cron writes a line a minute into a log that logrotate rotates; in dwm a notification and the status bar show; a screenshot is taken and copied; the screen is locked and unlocked; ntpd's time and the bar's clock agree; e2fsck.
- **Docs:** ARCHITECTURE.md §7.35, UNIX.md (time zones, ntpd, cron, logrotate), DESKTOP.md (the clipboard, screenshots, the lock, notifications, the bar and dwm's keys), RISKS if anything is found.

- **Done 2026-12-16:** `make basics-demo-smoke` (`tests/smoke/basics-demo.sh`, `keys/basics-demo.keys`, `expect/basics-demo.txt` and `.screen`) boots go-svc.img on a fresh test root naming the host's NTP server (`ntp-host.py`) with the CMOS clock in 2020, and the X, GTK, Python and Node disks and the tablet. root: svc's ntpd steps the clock, `tzset Europe/London`, and `date`, python3 and node give 02:30 BST (+60 minutes) for the same instant after 2026's March change (S01's deferred check); root's crontab writes a tick a minute into `/var/log/demo.log` and `logrotate -f` rotates it by a rule in `/etc/logrotate.d`. Then `exec login` (under svc a shell's exit goes back to the kernel's console) and burrow's dwm session: slstatus's clock as `date`'s in the stepped year, a notification by pixel, Print's screenshot and `xshot -c`'s PNG read back by `xclip -t image/png`, slock locked and opened; after the session the new log has its own tick. The host reads back `demo.log.1` and `demo.log` (each with ticks, the rotated one older) and decodes the screenshot (1024x768, named by the stepped date); e2fsck. Passes on four and one CPUs. ARCHITECTURE.md §7.35; UNIX.md and DESKTOP.md carry S01-S04's sections. No new risk.

Proof: the demo on four and one CPUs, and the suite at the wave's end (`PAR_JOBS=2`).

Later (from E48, E49, E64): `at` · screen modes through a modesetting driver (E41) · a clipboard manager · notifications from services (D-Bus's system bus).

Decided 2026-12-15 (the user's answers):
1. The sticks' zone is a make setting, `USB_TZ ?= Europe/London` (the user, who is in England: it follows British Summer Time). The smokes' roots stay UTC.
2. Notifications are in: the wave builds `dbus-daemon`.
3. The wave-end suite runs two jobs at a time (`PAR_JOBS=2`): lighter on the shared host, and fewer load failures to rerun.
