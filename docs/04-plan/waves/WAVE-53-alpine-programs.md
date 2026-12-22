# W53 Everyday programs from Alpine  (M53)  — status: done

Goal: the everyday programs a desktop is used for, installed with `burrow-apk` from Alpine 3.25 rather than ported one by one: office documents, PDFs and pictures, passwords and keys, files and backups, video, sound and drawing, mail, news and a calendar. Each one opens a real file in a smoke and is checked by its window's pixels, its output files or its sound, and any kernel gap it finds is fixed in the wave.

Why now (the user, 2026-12-21): chosen after W52 over Rust (E42) and the native short groups, as "a quality of life thing without having to actually rebuild everything for the application". All six groups were picked (office, documents and pictures, passwords and keys, files and backup, media and graphics, mail, news and calendar), and a program that needs a call Burrow lacks is fixed in the wave, not dropped ("Fix it in the wave"). About 8 slices, so nearer two days than one. It covers, through Alpine, what the native epics E50, E51, E52, E54, E55 and E56 planned as ports (E68).

Where we start (after W52):
- **`burrow-apk`** (`docs/06-guides/ALPINE.md`): a rootless keep-id container from the pinned Alpine 3.25 image, with the home, the X socket, `--ipc=host` shared memory, `/dev/dsp` and `/dev/mixer`. ALSA programs reach OSS through `alsa-plugins`' `pcm_oss` (one opener at a time). `burrow-apk export` writes a launcher to `~/.local/bin`, which dmenu finds.
- **The mirror:** `user/apk/packages.txt` lists what the tests may install, `scripts/apk-mirror.lock` pins it (266 packages), and `tests/smoke/apk-mirror.py` serves the cache. A package not listed gets a 404. A relock takes Alpine's newest builds of *every* listed package (PIT-213), Firefox ESR and W52's programs among them, so `make alpine-census` and W52's smokes run again after it.
- **The tests:** `tests/smoke/alpine.sh` parts (`ALPINE_PART`) boot go-alpine.img with a fresh 3 GiB root on virtio, `MEM=4G`, the host's mirror and registry, and a session script typed by a keys file. `make alpine-smoke` and `alpine-demo-smoke` are W52's.
- **Alpine 3.25 has every program below** (its indexes, read 2026-12-21): LibreOffice 25.8, Gnumeric 1.12, zathura with zathura-pdf-mupdf, mupdf-tools, nsxiv, feh, Thunar, PCManFM, GnuPG 2.5, pass, KeePassXC 2.8, rsync, restic, rclone, mpv 0.42, GIMP 3.2, Inkscape 1.4, Thunderbird 161, neomutt, msmtp, newsboat and calcurse.

Design:
- **One `ALPINE_PART` per slice.** Each group gets a part in `tests/smoke/alpine.sh`, a session script, a keys file and `.txt` and `.screen` expect files, as W52-S04's GTK and Qt part. A part installs only its own group, so no root holds everything at once.
- **Checked by what the program makes.** Where a program can write a file, the test checks the file:
  - LibreOffice's and Inkscape's headless conversions to PDF and PNG;
  - restic's restore compared with the original;
  - gpg's signature verified;
  - msmtp's mail received by the host.
  
  Windows are checked by `xfocus` and pixels, and sound by `checkwav.py`.
- **Censuses first.** S01 runs every new program under strace on the host (`census-alpine.sh`), so each slice starts knowing its kernel gaps. A gap is fixed with Linux's semantics, host-tested and checked by a C program as W52-S02 did. A gap too large for a day is still fixed (the user's choice), and the wave's size is updated here.
- **Nothing reaches the internet.** Everything comes from the host's mirror, test servers on the host (HTTP, ssh, SMTP), or files the test writes. A real PC against Alpine's CDN is the user's to try by hand.

### [x] W53-S01 The mirror and the census (E68.F01)
- **What:**
  - The groups' packages added to `user/apk/packages.txt`, then `make apk-mirror RELOCK=1` and the cache filled on both build machines.
  - `census-alpine.sh` extended to each new program doing its test's work headless, or on Xvfb for the windowed ones.
  - The missing calls marked `later W53-Snn` in `census-alpine.txt`, and the new `/proc` and `/sys` paths in `census-alpine-files.txt`.
- **The relock moves W52's programs too:** `make alpine-smoke` and `alpine-demo-smoke` run again on the new lock. Anything that broke is fixed here.
- **Proof:**
  - `TestCensusAlpine` passes with its `later` notes.
  - W52's two Alpine smokes pass on the new lock.
  - The sizes of each group's install are written down.
- **Done 2026-12-21:** the six groups' 31 packages in `user/apk/packages.txt` (and `ffmpeg`, the census's video maker), relocked: 579 packages, 937 MB, Firefox ESR now 153.9. `census-alpine-run.sh` makes each program do its test's work headless on files `census-alpine-work.py` writes (a PDF, an HTML letter, a CSV, an SVG, a Maildir, a feed, a calendar): zathura, mutool, feh, nsxiv, Thunar, xdg-mime, LibreOffice converting to DOCX, XLSX and PDF and its windows, ssconvert and Gnumeric, gpg making a key, signing and verifying, pass, kpcli and KeePassXC, xclip, rsync, restic's init, backup and restore, rclone and its server, mpv, Inkscape's export and window, GIMP, neomutt, msmtp, Thunderbird, newsboat and calcurse. 177 calls (17 new); 2 were missing, `mlock` and `munlock`, and are served now with `mlock2`, `mlockall` and `munlockall` (`kernel/proc/mlock.go`): an area keeps a lock mark (Burrow never pages out, so a lock is counted, not enforced), `CAP_IPC_LOCK` or `RLIMIT_MEMLOCK` (Linux's 8 MiB default, 0 refusing), `VmLck` in `status`, and fork's child starts unlocked. 108 paths and ioctls (30 new): `/proc/sys/vm/overcommit_memory` (GIMP), `/proc/sys/fs/pipe-max-size` (rclone) and `/proc/<pid>/cpuset` (restic) are served now; USB devices (KeePassXC), DMI (apk, mpv), a block queue (LibreOffice), CPU cache types (Firefox, gpg, Thunderbird), `zswap` (htop) and `net/core/somaxconn` (rclone's server) are noted as missing, each program carrying on without them. Proof: `ALPINE CENSUS PASS` and `TestCensusAlpine`; `TestMlockRanges`, `TestMlockallAndFork`, `TestMlockLimit` and `TestW53ReadOnlySysctls` on the host; `user/alpinegaps2` (11 cases) the same on the host's Linux and on Burrow in `make ports-smoke` (`cpuset` skips on a Linux built without the file, as Fedora's is); `alpine-smoke` (its apps and Firefox boots) and `alpine-demo-smoke` pass on the new lock. Each group installed alone on the image: documents and pictures 222 packages, 461 MiB; office 291, 1015 MiB; passwords and keys 130, 358 MiB; files and backup 16, 176 MiB; video, sound and drawing 295, 659 MiB; mail, news and a calendar 139, 414 MiB, so S03's root needs more than W52's 3 GiB with Firefox. Found on the way: BUG-0257 (the relock on Fedora found no package: SELinux and the bind mount), BUG-0258 (a wait missed the child event its own SIGCHLD interrupted) and BUG-0259 (W52's Alpine smoke script and four others were committed without their executable bit).

### [x] W53-S02 Documents and pictures (E68.F02)
- **The programs:**
  - zathura with zathura-pdf-mupdf opens a PDF the test makes, and pages through it by keys;
  - `mutool draw` renders it headless;
  - nsxiv shows a directory of pictures as thumbnails;
  - `feh --bg-fill` sets the root window's wallpaper under dwm;
  - Thunar opens the home, and a double click opens a PDF in zathura through `xdg-open` and the `.desktop` files exported with the programs.
- **Proof:**
  - `ALPINE_PART=docs` smoke, checking the page's pixels in zathura, a thumbnail grid, the wallpaper's colour and zathura opened from Thunar;
  - mutool's PNG compared with the expected page.
- **Done 2026-12-21:** `make alpine-programs-smoke` (in `make test`; `PROGRAM_PARTS ?= docs`, a boot per group on its own fresh root): `tests/smoke/alpine.sh` takes any `ALPINE_PART` with `alpine-<part>-session.sh`, `keys/alpine-<part>.keys`, `expect/alpine-<part>.txt` and `.screen`, and `alpine-<part>-host.sh`, which adds the part's home files and a check after the boot; `tests/smoke/alpine_files.py` makes them in colours a check can predict. The docs part, four CPUs and one: `mutool draw`'s page 1 copied off the root and checked (`alpine-docs-page.screen`); `feh --bg-fill` paints the root window under dwm's bar; zathura shows page 1's red block, then page 2's blue after `J`; `nsxiv -t` shows four thumbnails; Thunar on `~/Documents`, then Escape, Home and Return open `doc.pdf` in zathura, tiled beside Thunar, on the page it was left on (36 pixel checks). Two changes from the plan: Thunar is driven by keys, not a double click (the boot's PS/2 pointer moves by Xorg's acceleration, not to a point), and nothing is exported: Thunar and zathura run in one container, where GIO reads the `.desktop` files itself. Found: Alpine's `zathura-pdf-mupdf.desktop` leaves `application/pdf` out, so no program is a PDF's default on Linux either; the session names zathura with `xdg-mime default` (in ALPINE.md); and BUG-0260, dbus-daemon reading every peer's pid as -1 from a pidfd's fdinfo, fixed.

### [x] W53-S03 Office documents (E68.F03)
- **The programs:**
  - LibreOffice Writer opens a `.docx` and Calc an `.xlsx`, both made by the test;
  - a formula's result is typed and checked;
  - `soffice --headless --convert-to pdf` and `--convert-to csv` run;
  - Gnumeric opens the same `.xlsx` and `ssconvert` converts it.
  
  LibreOffice's Java parts are left out. Its first start, user profile and fonts (font-dejavu, font-liberation) are set up by the session.
- **Proof:**
  - `ALPINE_PART=office` smoke with Writer's and Calc's windows checked by pixel;
  - the PDF's text read by `mutool draw -F txt`;
  - the CSV's computed cell matches;
  - ssconvert's output matches.
  - The install size and the first start time on 4 CPUs and 1 are written down, as W52's Firefox numbers are.
- **Done 2026-12-21:** the office part of `make alpine-programs-smoke` (now `PROGRAM_PARTS ?= docs office`, each part on a 5 GiB root, `PROGRAM_ROOT_SIZE`), four CPUs and one. `alpine_files.py` writes `letter.docx` (a title, a paragraph shaded #d02020, a line) and `sheet.xlsx` (20, 22 and `=B2+B3` with no cached value) as minimal OOXML, so the programs open files they did not make. Headless: LibreOffice's PDF of the letter, its text read by `mutool draw -F txt`; LibreOffice's and `ssconvert`'s CSVs both compute 42. Then Writer shows the shaded paragraph, Calc the sheet, `=B4*2` typed into C4 and saved (the sheet converted again holds 84), and Gnumeric the sheet (17 pixel checks). The session tells LibreOffice's profile to show no tip of the day and to save `.xlsx` without asking. Numbers (four CPUs / one): the install 112 s / 176 s and 1212 MB of the root; LibreOffice's first start (a PDF, making the profile) 24 s / 43 s, a later conversion 11 s / 22 s; Writer's window 15 s / 28 s, Calc's 12 s / 23 s, Gnumeric's 7 s / 10 s. On the host's Linux the first conversion takes 1 s. Two changes from the plan: Gnumeric opens the sheet as the test made it, not the one Calc saved, because LibreOffice's `.xlsx` uses number format 42, which Gnumeric warns of in a dialog (a format quirk, Linux's too); and the typed formula is checked in the saved file rather than by its pixels. `soffice.bin` asks for writable and executable memory for its C++ bridge's trampolines; Burrow refuses (W^X) and LibreOffice uses its double-mapped fallback. No kernel change was needed.

### [x] W53-S04 Passwords and keys (E68.F04)
- **The programs:**
  - GnuPG makes a key in batch mode, `gpg-agent` runs with a curses pinentry in st, and a file is signed, encrypted and decrypted;
  - `pass init`, `insert` and `show` keep a password store in the home;
  - Burrow's own git signs a commit with `gpg.program` pointing at the exported `gpg`, and `git verify-commit` checks it;
  - KeePassXC (Qt) opens a `.kdbx` made by `keepassxc-cli`, shows an entry, and copies a password to the clipboard, which it clears after its delay (read with W50's `xclip`).
- **Proof:**
  - `ALPINE_PART=keys` smoke: gpg's and pass's output in the log, `git verify-commit`'s good signature, KeePassXC's window by pixel, and the clipboard holding the password and then empty.
- **Done 2026-12-21:** the keys part of `make alpine-programs-smoke` (now `docs office keys`; DEVDATA attached for Burrow's git), four CPUs and one. GnuPG 2.5 makes an Ed25519/Cv25519 key with a passphrase in batch mode, its agent is stopped, and st runs `gpg --clearsign`: gpg-agent asks through pinentry-curses on st's terminal, where the keys type the passphrase (screendumped). With the passphrase cached, the signature is good, a note is encrypted and decrypted, and `pass init`, `insert` and `show` keep and read a password. Burrow's own git signs a commit with `gpg.program` set to the gpg `burrow-apk export` wrote, and `git verify-commit` reports a good signature; git writes the signature it checks under `TMPDIR`, which must be in the home the container shares (`/tmp` is not). `keepassxc-cli` makes a database with an entry; KeePassXC shows it locked, the keys unlock it and press Ctrl+C on the entry, and Burrow's xclip reads the password from the clipboard, then finds it cleared about 9 s later (12 pixel checks). S01's `mlock` is what gpg and KeePassXC lock their secrets with. No kernel change was needed.

### [x] W53-S05 Files and backup (E68.F05)
- **The programs:**
  - `rsync -a` over Burrow's own ssh (dropbear) to a host directory and back, and again after a change, sending only the change (`--stats`);
  - `restic init`, `backup`, `snapshots` and `restore` of a tree on the ext2 root into a local repository;
  - `rclone sync` to a host directory over sftp, and `rclone serve http` read back by wget;
  - Syncthing is left to the backlog.
- **Proof:**
  - `ALPINE_PART=files` smoke;
  - the restored tree identical to the original (`diff -r`);
  - rsync's second run moving only the changed file's bytes;
  - the host's copies compared by sha256.
- **Done 2026-12-21:** the files part of `make alpine-programs-smoke` (now `docs office keys files`), four CPUs and one. rsync 3.5 in the container uses Burrow's own static `dbclient` as its ssh to Burrow's dropbear on the host's loopback (a key made for the boot, under `$HOME`: dropbear refuses keys below a world-writable directory); it sends the tree's 5 files, and after 1234 bytes are appended to one note, the second run moves only that file. restic makes a repository, backs the tree up, lists one snapshot and restores it identical (`diff -r`). rclone syncs to the host over WebDAV rather than sftp (`tests/smoke/webdav-server.py`, a small server with no dependencies; rclone's remote given by `RCLONE_CONFIG_*` variables), `rclone check` finds no differences, and `rclone serve http` hands a note to wget. After the boot the host checks both of its copies against the sums the session wrote. No kernel change was needed.

### [x] W53-S06 Video, sound and pictures to draw (E68.F06)
- **The programs:**
  - mpv plays a short clip the test makes with the host's ffmpeg (colour bars and a tone), in a window with sound through ALSA's `pcm_oss`. Frames are checked by pixel, the tone by `checkwav.py`, and dropped frames counted on 4 CPUs and 1;
  - GIMP 3 opens a PNG and exports it as JPEG headless (`gimp -i -b`);
  - Inkscape exports an SVG to PNG headless, and its window shows the drawing.
- **Proof:**
  - `ALPINE_PART=media` smoke: mpv's frame and tone, GIMP's and Inkscape's exported files compared by pixel, and Inkscape's and GIMP's windows by pixel.
- **Done 2026-12-22:** the media part of `make alpine-programs-smoke`, four CPUs and one. ffmpeg (in the container, not the host's) makes six seconds of blue with a 440 Hz then 880 Hz tone; mpv plays it in a window through ALSA's OSS plugin, the tone heard whole in QEMU's recording, with no frame dropped on four CPUs and one on one. GIMP 3's console exports a PNG as JPEG and Inkscape an SVG as PNG, both checked by pixel off the root, and both windows are. Four kernel bugs, each fixed with a test: futex had no priority-inheritance operations, on which libpulse aborts (BUG-0261); `/proc/self/fd` took 90 ms in a large process (BUG-0262); a path lookup in a container took up to 2 ms (BUG-0263: 20,000 of `/usr/lib` went from 39.4 s to 1.1 s, and lookups outside a container are three times faster); and two threads calling `mmap` at once could be given the same memory (BUG-0264, the worst of them: it broke mpv at its start one time in six). `burrow-apk create` also tells libpulse not to start a server.

### [x] W53-S07 Mail, news and a calendar (E68.F07)
- **The test servers:** `tests/smoke/mail-sink.py`, a small SMTP server on the host that keeps each mail as a file and checks its headers, run by `alpine.sh`. The feeds are served by the same HTTP server as the test pages.
- **The programs:**
  - neomutt reads a Maildir the test writes and sends a reply through msmtp to the host's sink;
  - Thunderbird, with a profile the session writes, shows a local folder's messages;
  - newsboat fetches an RSS feed from the host and lists its items;
  - calcurse imports an `.ics` file and shows the appointment on its day.
- **Proof:**
  - `ALPINE_PART=mail` smoke: the mail the sink received, matched by its subject and body;
  - neomutt's index and Thunderbird's message list by pixel;
  - newsboat's items and calcurse's appointment in the log.
- **Done 2026-12-22:** the mail part of `make alpine-programs-smoke`, four CPUs and one. calcurse imports an `.ics` file and lists the lunch on its day; newsboat fetches the host's feed and shows its two items; neomutt in st shows a Maildir's three mails, answers the first, and msmtp hands the reply to `mail-sink.py`, where the host checks its headers, body and envelope; Thunderbird opens its local Inbox and Bob's red message by the mouse, and none of its processes may end by a signal. Two bugs: st answered the Linux console's cursor code as if asked what it was, which neomutt read as `?` (BUG-0265, a patch to st); and a memfd opened again through `/proc/self/fd` was refused in a container, on which every child process of Thunderbird crashed behind a window that looked well, and outside one was not read-only when asked to be (BUG-0266). `burrow-apk add` gives Thunderbird Firefox's W^X preference.

### [x] W53-S08 M53
- **The demo:** `make alpine-programs-demo-smoke` runs on a fresh root:
  1. a short story through the groups: a letter written in LibreOffice and saved as PDF;
  2. the PDF opened from Thunar in zathura;
  3. it signed with gpg and committed with Burrow's git, signed;
  4. the home backed up with restic and one file restored;
  5. a clip played in mpv;
  6. the PDF mailed through msmtp to the host's sink;
  7. everything removed with `burrow-apk rm`, and the space given back.
- **Docs and plan:**
  - ALPINE.md's table of programs, with what each was checked doing, and their sizes and start times;
  - ARCHITECTURE §7.38;
  - ROADMAP, BACKLOG, WAVE_HISTORY, HANDOFF and CLAUDE.md;
  - the gallery's new screens captioned, and the site deployed.
- **Proof:** the demo on 4 CPUs and 1, and the full suite (`FULL=1`) with nothing failing.
- **Done 2026-12-22:** `make alpine-programs-demo-smoke` (in `make test`), four CPUs and one. One container of 17 packages asked for (1,184 MiB, installed in 43 s on four CPUs, 77 s on one): a line typed into the letter in Writer and found in its PDF; the PDF opened from Thunar in zathura; signed with the passphrase typed into pinentry; the letters committed and the commit verified by Burrow's git; restic's backup and a deleted PDF brought back byte for byte; mpv's clip seen and heard; the PDF and its signature mailed by neomutt, both compared on the host with what the root holds; and after `burrow-apk rm` the root's use back to what it was, to the MiB. `checkscreen.py` has a `near` check for a video's colours, and S06's media part now checks mpv's frame by pixel too, which its plan asked for and its first version left out. The full suite (234 jobs, 213 min) failed four, none of them the kernel's fault, and each passes since, run again on its own: a test of audit that gave a busy CPU too little time (BUG-0267); `qol-demo-smoke` on both, whose pixels had been recorded with the console wiped by a bug S06 had cured (BUG-0268); and `alpine-programs-smoke` on one CPU, stopped by the suite's 20 minutes for a job it had never timed. With that limit raised it failed again, elsewhere: LibreOffice had dropped the test's Ctrl+Q while it saved (BUG-0269). Measuring start times for ALPINE.md's table found one more, in `burrow-apk`: an add that failed in part left Thunderbird without its W^X setting (BUG-0270). And the demo itself failed once on one CPU beside another job, by a gap of 15 ms in the clip's tone: mpv keeps 85 ms of sound at the card, and is now asked for more (BUG-0271).
