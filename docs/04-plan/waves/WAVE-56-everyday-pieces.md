# W56 Everyday pieces  (M56)  — status: done (2026-12-29)

Goal: five everyday things a desktop is expected to do and Burrow does not: show any text and emoji and type on any keyboard, open today's USB sticks and Windows disks, join a private network, be reached from another machine, and print.

Why now (the user, 2026-12-23): agreed with the CI fix and W55 as "the everyday bundle". It takes E65, E61, E62, E66 and E57 from the backlog. The groups do not depend on each other and each ends usable, so the wave can stop after any of them and still be a clean wave.

Where we start (the code, read 2026-12-28):
- **Text.** The X, GTK and Qt disks each hold DejaVu only. GTK's fontconfig, pango and cairo and st's libXft 2.3.9 are new enough for colour glyphs; Qt 6.12 is built without fontconfig. No program is given a `LANG`.
- **Keys.** The console's keys are fixed US tables in two places: `kernel/drivers/ps2/decoder.go` (what a key types; USB keyboards use it too) and `kernel/vt/keymap.go` (what `KDGKBENT` reports; `KDSKBENT` is accepted and ignored). The console draws ASCII, boxes and braille; an accented letter is a hollow box. Xorg has every layout on its disk (xkeyboard-config 2.48), and `xorg.conf` says `us`.
- **Disks.** `openVolume` (`kernel/cmd/kernel/disks.go`) knows ext2 and takes everything else for FAT32.
- **VPN.** `/dev/net/tun` (W41) refuses `IFF_VNET_HDR`, which wireguard-go always asks for. busybox `ip` sets addresses and routes; there are no policy rules (`ip rule`).
- **Remote desktop.** W49 already builds FreeRDP's own server, `freerdp-shadow-cli`, which shares a running X display; until now it only ran on the host as a test's other end. Xorg's source tree, built since W32, also holds Xvfb, an X server without a screen (`-Dxvfb=false` today).
- **Printing.** GTK is built with the `file` print backend only. Alpine's programs already carry `cups-libs`.

Design:
- **Native, on the disks we have.** Fonts go to the X, GTK and Qt disks, `wireguard-go` and `wg` to the network disk, CUPS and the remote desktop's servers beside the desktop. Alpine's programs reach CUPS through its socket, as they reach X.
- **Remote desktop from what is built.** `freerdp-shadow-cli` for RDP and `x11vnc` for VNC, both over the running X session or an Xvfb one. That replaces the backlog's `xrdp` and TigerVNC's `Xvnc`: two servers fewer to port, one of them already here. What is lost is a login screen over RDP, and it stays "later".
- **Checked by the other side.** `fsck.exfat` judges what we write, a WireGuard peer on the host answers, FreeRDP and a VNC client on the host look at the screen, and `ippeveprinter` keeps what it was sent. None of these tools is on the test machine or in CI yet; each slice adds its own, and a check without its tool skips cleanly.
- **Servers are off until asked for.** cupsd listens on its Unix socket and loopback. The remote desktop's services refuse to start without a password and are not enabled in any image.

## Text and keys (E65)

### [x] W56-S01 Fonts, emoji and a UTF-8 locale (E65.F01, F02)
- **What:** Noto Sans, Serif and Mono and Noto Color Emoji on the X, GTK and Qt disks, with fontconfig's fallbacks; Noto CJK as an option, since it is large. `LANG` set at login and for services, with musl's locale files.
- **Decide first:** the emoji font's format (bitmap CBDT or vector COLRv1), by trying both in GTK, Qt and st. One format for all three.
- **Proof:** a smoke opens one text of Latin, Greek, Cyrillic, Arabic, Hebrew, Devanagari and emoji in gedit, a Qt window and st. No missing-glyph boxes, and the emoji's own colours, checked by pixel. The disks' growth is written down.

Done (2026-12-28):
- `scripts/noto.sh` with `scripts/noto.lock`: 52 Noto fonts and their licence, 21 MB, pinned by commit and sha256. DejaVu stays first, so existing screens do not move; Noto draws what it lacks, and is `serif`. `NOTO_CJK=1` adds Chinese, Japanese and Korean, 19 MB a disk; tried in all three programs, not part of the smoke.
- **The emoji are the bitmap build (CBDT).** st's libXft draws no COLRv1. FreeType needed libpng for it (`scripts/x11.sh`).
- `user/x11/noto.conf` holds fontconfig's rules for the X and GTK disks. GTK drew the red heart black at first: DejaVu has that character too, and an alias binds more weakly than the language asked for (`binding="same"`).
- `LANG` is `C.UTF-8` at login (`/etc/locale.conf` changes it) and for services (`svc`, unless the service sets its own). `scripts/locales.py` puts musl-locales' files on every root.
- **Growth:** the X tree 76 to 96 MB, its image 96 to 128 MiB; the Qt tree 84 to 105 MB, its image as before (160 MiB).
- **A limit:** st draws one character per cell, so Arabic is not joined and flags show as parts (DESKTOP.md).
- Tests: `make fonts-smoke`, 14 scripts, symbols and nine emoji in st, gedit and qtpad, 75 checks; it fails without the fonts. `launch_test.go` for a service's `LANG`. The 91 jobs that log in or use these disks passed on four CPUs, 13 of them on one too; one needed the USB stick's new size (289 to 321 MiB).

### [x] W56-S02 Keyboard layouts and accents (E65.F03)
- **What:** one table drives both of the console's keymaps, with AltGr, dead keys and Compose, sending UTF-8. busybox `loadkmap` loads another through `KDSKBENT`. `/etc/vconsole.conf` names the layout, for the console and for X (`XkbLayout`, `setxkbmap`). The console gets glyphs for Latin-1, Latin Extended-A, Greek and Cyrillic, and the terminal's own line editing erases a whole character (`IUTF8`).
- **Layouts checked:** UK, German, French and Spanish.
- **Proof:** host tests for each layout; a smoke types `é ß ñ £ €` on the console, in st and in gedit, and compares the bytes saved. The US layout behaves exactly as before.

Done (2026-12-28):
- `kernel/keymap` is the one table: what `KDGKBENT` reports and what a PS/2 or USB key types. `KDSKBENT` changes it (root only, as on Linux). The kernel loads the layout `/etc/vconsole.conf` names from `/usr/share/keymaps` at boot.
- `scripts/keymaps.py` makes 411 layouts, 0.5 MB, from the xkeyboard-config Xorg uses, so a name means the same on the console and in X; busybox's `loadkmap` reads the same files. Only layouts that type a to z: a console cannot switch alphabets.
- `startx` gives Xorg the console's layout with `setxkbmap` (new on the X disk). Compose is the Menu key in both.
- The console's font has 410 more characters, drawn by hand: Latin-1, Latin Extended-A, Greek, Cyrillic, punctuation. An accented letter is its base and its accent, from the dead keys' table.
- `IUTF8`: on for the console, off for a new pseudo-terminal as on Linux; st sets it (`st-iutf8.patch`).
- Two keys Brazilian and Japanese keyboards have beyond the usual ones are read, too, from PS/2 and USB (host-tested only).
- Tests: `TestUSAsBefore` types every key under every mix of modifiers on the old decoder and the new; `TestLayouts` for the UK, German, French and Spanish keyboards; `TestLetters` (no letter without a picture, no two alike); `make keymap-smoke`.

## Disks (E61)

### [x] W56-S03 exFAT, read and write (E61.F01)
- **What:** `kernel/fs/exfat`: the allocation bitmap, the up-case table, directory entry sets with their checksums, and files whose clusters are in one run or chained by the FAT. Mounted at boot by label and by `mount -t exfat`; files past 4 GiB.
- **Write order:** data, then bitmap, then the entry set, so a cut in the power loses space at worst; the volume's dirty flag is set while there is something to write.
- **Proof:** `fstest`, an `exfat-interop` check both ways against exfatprogs (`mkfs.exfat`, `fsck.exfat` clean after our writes), a power-cut test as ext2's, and a stick in QEMU's xHCI.

Done (2026-12-29):
- `kernel/fs/exfat`, about 2,000 lines. A volume is found by its boot sector, on a whole disk or a partition, and mounted by its label like FAT32 and ext2, or with `mount -t exfat`. Names are matched through the volume's own up-case table; times are kept in UTC; everything is root's and 0755, as on FAT.
- **Files are written in place** (`fsattr.BlockFile`, as ext2's), so a file past 4 GiB costs no memory. exFAT has no holes: a file made longer has all its clusters at once and reads as zeros past what was written.
- **A file open when it is removed** stays readable and writable until it is closed.
- **The order on the disk** is the data, the FAT chain, the bitmap, then the entry set. A new content goes to new clusters, so after a cut a file holds the old or the new. A file's entry and its stream entry are always put in one sector, which a disk writes whole; a set another system laid across two is moved before it is changed.
- **The dirty flag** is set at the first write and cleared at the next sync, at most five seconds later. A volume found dirty is mounted, named in the log, and keeps its flag: only `fsck.exfat` clears it. After a failed write the volume takes no more.
- **Limits:** a volume with two FATs (TexFAT) is read only; Burrow has no `mkfs.exfat` or `fsck.exfat` of its own; the order of writes is what the disk is given, without a flush in between.
- **Tests:** `TestPowerCut` cuts after every sector of 55 changes, 561 cuts in two cluster sizes; at each the volume is whole but for lost space, and `fsck.exfat -y` puts it right with every file as it was (one cut between a file's entry and its chain adds at most a cluster of padding at its end). `TestRandom` runs exFAT and memfs side by side. `TestDamagedVolumes` mounts 400 damaged volumes. `make exfat-interop`: volumes of `mkfs.exfat` in three cluster sizes, and Linux 6.12's own driver reading our files and writing ones we read and change. `make exfat-smoke`: two cards on USB, one of 6 GiB with a film past 4 GiB, `fsck.exfat` clean after.

### [x] W56-S04 NTFS, read only (E61.F02)
- **What:** `kernel/fs/ntfs`: the MFT with its fixups, attributes held inside a record and outside, attribute lists, run lists, sparse and LZNT1-compressed files, and directories' B+ trees. Encrypted files and BitLocker volumes are refused with an error that says so. It never writes: no code path does.
- **Proof:** volumes from `mkntfs` and `ntfscp` read back file by file, a fuzz test over damaged volumes (an error, never a panic or an endless loop), and one volume that Windows itself made.
- **At boot** NTFS volumes come after all others, because a PC has several (its recovery volumes too): the largest gets `/mnt` if nothing else did, the rest wait for `mount -t ntfs`. Their labels never decide where they go.
- **Links:** Windows' symbolic links, junctions and WSL's links are links. A target with a drive letter reads as `/C:/Users/...`, which leads nowhere unless someone makes it so.
- **Refused, with the reason in `dmesg`:** BitLocker volumes; files encrypted by Windows (EFS), packed by `compact /exe`, deduplicated, or kept in the cloud. They are listed, and opening one is an error, never zeros.
- **Limits:** the journal is not replayed, so after a crash of Windows (the volume is then named "not shut down cleanly") its last changes may be missing; alternate data streams and 8.3 names are not shown; owners and access lists are not read.
- **Tests:** the package's fixture (`testdata/small.ntfs.gz`, 8 MiB, made by `tests/ntfs/make.py` through ntfs-3g and ntfs3) and 600 damaged copies of it. `make ntfs-interop`: `mkntfs` and `ntfscp` in four cluster sizes, volumes the two Linux drivers filled, and Digital Corpora's public `nps-2009-ntfs1`, which Windows made: the same files plain, compressed and encrypted, one of them 22 MB in thousands of pieces. `make ntfs-smoke`: three disks on USB, unchanged after.

## Network (E62, E66)

### [x] W56-S05 WireGuard (E62.F01)
- **What:** `wireguard-go` and `wg` on the network disk. `/dev/net/tun` takes `IFF_VNET_HDR` (each packet with its 10-byte header, no offloads offered). A `wg-quick` of our own reads the usual file: addresses, MTU, DNS, routes. With `AllowedIPs = 0.0.0.0/0` it adds two half routes and one to the endpoint, as there are no policy rules.
- **Proof:** a smoke with a WireGuard peer on the host: ping and an HTTP page through the tunnel, nothing in the clear beside it, a full tunnel, and `wg-quick down` leaving routes and `resolv.conf` as they were. Throughput is written down.
- **The device** (`kernel/proc/tun.go`, `kernel/netstack/tunoffload.go`): wireguard-go will not start unless the TCP offloads are accepted, so what it writes may be one packet of up to 64 KiB with an unfinished checksum. It is handed over whole to Burrow's own addresses and cut into segments for any other. `ip link set up` and an MTU are now told to netlink's listeners, `ip route get` is answered, and `SIOCSIFMTU` is served.
- **The smoke** (`make wireguard-smoke`): the peer is a program without root (`tests/wg/peer`) with keys made for each run. It is reached at the host's own address, behind Burrow's gateway, so that a full tunnel needs its route to the endpoint. QEMU keeps every packet that crossed the card and `tests/wg/clear.py` looks for anything that belongs inside.
- **Speed:** 125 Mbit/s in and 40 out on an e1000 that does 352 and 112 without the tunnel (KVM, four CPUs).
- **Limits:** one routing table, so no kill switch; `Table` is `auto` or `off`; no `SaveConfig`; nothing at boot; a change of network while a tunnel is up needs it taken down and up.

### [x] W56-S06 Remote desktop into Burrow (E66.F01, F02)
- **What:** `freerdp-shadow-cli` (RDP) and `x11vnc` (VNC) as svc services over the running X session, and over an Xvfb session with dwm for a PC with no monitor. A `remote-desktop` command sets the password, makes the certificate and turns them on and off. RDP uses network-level authentication and TLS; VNC, whose own password is weak and traffic plain, listens on loopback only, for an ssh tunnel.
- **Proof:** a smoke where the host's FreeRDP and a VNC client each see dwm by pixel and type a line that arrives; a wrong password is refused; neither port is open by default. **By hand (the user):** Windows' Remote Desktop Connection.
- **The command** (`user/emu/remote-desktop`, on the EMUDATA disk): `on [--headless [WxH]] [user]`, `off`, `password`, `status`, `vnc on|off`. It writes svc's files when asked, so nothing is installed or listens before. The servers run as the desktop's user with no capabilities, `no_new_privs`, the docker-default seccomp profile and one port each through Landlock. The headless session is a login of that user, so that `su` and `sudo` work in it. On an image that boots without `svc`, the command runs one that knows only these services, until the next boot.
- **Passwords:** RDP's is asked for, at least 8 characters, and kept as NTLM's hash; VNC gets a random one of its own. `status` shows the certificate's SHA-1 thumbprint as Windows does.
- **svc** reads a service's file again at `start` and `restart` (`user/go/root/svc/sup.go`).
- **Cost:** the shadow server copied and compared the whole screen 16 times a second. Two patches (`user/emu/patches/freerdp-shadow-damage.patch`) make it ask XDamage first and fetch by shared memory: a still 1024x768 screen went from 14% of a CPU to 2%. A key shows on the other side in about 0.17 s, and the last of 60 quick ones in 0.3 s (KVM, four CPUs, loopback).
- **The smoke** (`make remote-smoke`, `tests/smoke/remote-host.py`): 20 checks over ssh, RDP and VNC against the headless desktop, then `startx`'s; a second boot without `svc`.
- **Limits:** no sound, clipboard or shared folders into Burrow, no login screen, one desktop at a time, and the desktop keeps its size whatever the client's window is.

## Printing (E57)

### [x] W56-S07 CUPS and a network printer (E57.F01)
- **What:** cupsd as an svc service, `lp`, `lpstat`, `lpadmin` and its web page. Printers are driverless and named by address (`ipp://`). A PDF goes unchanged to a printer that takes PDF; for one that takes only PWG raster, which is all IPP Everywhere promises, a filter renders it with MuPDF.
- **Finding printers by itself** (mDNS, through Avahi) goes in if the census says it is small; otherwise it becomes "later" here.
- **Proof:** a smoke prints to two `ippeveprinter`s on the host, one PDF and one raster; the page each kept is compared by pixel. A printer that is switched off leaves the job queued, and it prints when the printer returns.
- **The census (PIT-233):** CUPS 2.4 has every step but the first, a PDF to its own raster, and driverless queues need no more. So one filter of ours, `burrowtoraster` (`user/cups`), over MuPDF 1.28 built static with its fonts; no cups-filters. It also draws text and pictures, handles page ranges, copies, fitting, turning, and the back sides each kind of duplexer wants. **mDNS is later:** it needs Avahi and D-Bus as services, for the sake of not typing an address.
- **The command** (`user/cups/printing`): `on`, `off`, `status`, `add <name> <address>`, `remove`. With `remote-desktop` it shares `user/emu/services.sh`, which writes svc's files or, on an image without `svc`, runs one for these services alone. cupsd listens on its Unix socket and loopback.
- **Found on the way:** `epoll_wait` refused more than 1024 events (BUG-0288), which stopped cupsd. CUPS's `rastertopwg` compares the wrong way round when it labels back sides; patched here (`user/cups/cups-backside.patch`), right in libcupsfilters.
- **The smoke** (`make print-smoke`): 26 checks with two `ippeveprinter`s on the host.
- **Limits:** no PostScript, `number-up`, 16-bit, AdobeRGB or CMYK; no USB printers.

### [x] W56-S08 Printing from programs (E57.F02)
- **What:** GTK's CUPS print backend and Qt's, and cupsd's socket inside `burrow-apk`'s container for LibreOffice, Firefox and zathura.
- **Proof:** gedit, a Qt program and LibreOffice each print a page through their own dialog or command, and the host's printer keeps the right page.
- **The client library:** `scripts/libcups.sh` holds CUPS's pin and builds libcups alone, shared for GTK's CUPS backend and static for Qt's plugin; both talk to cupsd's socket and send a PDF.
- **The container** sees `/run` read-only at `/run/host` instead of the socket itself, because `printing on` may come after `burrow-apk create`, and CUPS makes the socket anew each time.
- **qtpad** has Ctrl+P. Its font is set in the screen's pixels, which came out under half a millimetre high on paper, so it prints in 10 points.
- **The smoke** (`make print-programs-smoke`): one boot, the dialogs of gedit, qtpad, Writer and zathura; the printer's pages are checked for each document's own bars or colours.

## The end

### [x] W56-S09 M56
The demo as one smoke: a German keyboard types a letter with an emoji, it is saved to an exFAT stick, printed to a network printer, and the desktop is watched over RDP through the WireGuard tunnel. Guides (`DESKTOP.md`, `NETWORKING.md`, `REMOTE_DESKTOP.md`, a new `PRINTING.md`), ARCHITECTURE.md, POSIX_COVERAGE.md, the gallery, the full suite and the wave's end.

- **The demo** (`make everyday-demo-smoke`, `tests/smoke/everyday-demo.sh`, `tests/everyday`): burrow's `ready.sh` brings up the tunnel, printing, the remote desktop and the stick with the guides' own commands. The host runs the tunnel's far end, the printer and an RDP client, whose only way in is the tunnel. It sees an empty desktop, then the letter and its emoji appear; the page the printer kept has the same yellow face; the stick, read on the host, holds `Grüße aus Zürich 😀`.
- **Found by planning it:** a user could not write to a stick at all. FAT and exFAT keep no owners, and `mount` ignored `uid=` (BUG-0289).

Exit: **M56 — a letter typed on a German keyboard, with an emoji, is saved to an exFAT stick and printed to a network printer, while the desktop is watched from another machine over RDP through WireGuard**; the suite green on four CPUs and one.

Size: nine slices, the largest S03, S04 and S07.

Not in this wave: OpenVPN (E62.F02) · writing NTFS · USB printers and scanning · a login screen over RDP (`xrdp`) · sound and shared folders over RDP into Burrow · input methods for Chinese, Japanese and Korean · CJK on the text console · translated messages beyond what musl's locale files give.

Risks and pitfalls:
- **PIT-228: exFAT's two ways to lay a file out.** A file marked as one run has no FAT chain. When it grows and cannot stay in one run, the chain must be written before the mark is cleared, or its data is lost.
- **PIT-229: NTFS compression has no maker on our machines.** `ntfscp` writes plain files. The compressed test volume must come from Windows, or from a mount through ntfs-3g, and be kept as a small fixture. *Met in S04: both exist; Digital Corpora publishes a volume Windows made, and ntfs-3g compresses when told to.*
- **PIT-230: a UTF-8 locale changes programs' output.** Quotes, sorting and column widths may move in tests that compare text. The smokes keep the locale they were written for unless they test this.
- **PIT-231: the tests type on a US keyboard.** QEMU's `sendkey` names keys, not characters, so a smoke with another layout must say which key it means, and must set the layout back.
- **PIT-232: the shadow server was only ever run on the host.** It polls the screen or uses XDamage and MIT-SHM; its cost on Burrow, and that Windows' client accepts it, are unproven. S06 starts by measuring both. If it fails, `xrdp` is the way back. *Met in S06: 14% of a CPU at rest, 2% after a patch; Windows' client is still to be tried by hand.*
- **PIT-233: CUPS leans on filters it no longer ships.** Driverless queues on Linux normally use the separate cups-filters. S07 starts with a census of which steps a PDF needs, and pulls in cups-filters only if our one filter is not enough. *Met in S07: it is enough.*
