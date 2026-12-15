# W49 Remote desktop (RDP)  (M49)  — status: done in QEMU (the E73 and RemoteApp on the user's Windows by hand)

Goal: Burrow opens a Windows desktop over RDP. FreeRDP's `xfreerdp` logs in to an RDP server from a dwm window, and `sdl-freerdp` does the same full-screen on the console through `burrowfb` with no X. Keys and clicks reach the server and its picture comes back. The clipboard works both ways, a Burrow folder is shown as a drive, the remote sound plays through `/dev/dsp`, and the window resizes the session. Single Windows programs can also run through RemoteApp, each as its own window that dwm tiles. Demo: burrow logs in on go-unix.img and runs `xfreerdp` in dwm against a test server on the host. A line typed there comes back in the server's picture, a file copied to the shared drive arrives on the host, the server's tone is recorded and measured, and the same session then runs full-screen on the console. The real-hardware half is done by hand: the E73 connects to one of the user's Windows machines on the LAN, and the user signs in themself.

Where we start (after W48): everything FreeRDP 3 needs from Burrow already exists.
- **TLS:** OpenSSL 3.5.9 (W29, static in `python3`; W44/W48 shared on DOTNETDATA, with its legacy provider since W48-S03).
- **X:** the X client libraries, shared on GTKDATA and EMUDATA, plus Xorg and dwm (W32).
- **SDL and sound:** SDL2 2.32 with OSS and `burrowfb` on EMUDATA (W40-S01, S02), and OSS's `/dev/dsp` on the AC'97 and HD Audio (W22, W28), which `checkwav.py` records and measures.
- **Network:** TCP over gVisor with hostfwd (W17), and the network smokes' servers on the host (`net-smoke.sh`, `tls-server.py`).

As a network client, FreeRDP should need little or nothing new from the kernel. The census finds out.

Design (decided 2026-12-14 with the user, who took every proposed answer: FreeRDP on EMUDATA, FreeRDP's own servers on the host as the test servers (xrdp in WSL only if S03 needs it), the E73 and RemoteApp hand checks in this wave; the rest is proposed):
- **FreeRDP 3, pinned.** `scripts/rdp.sh` (`make rdp`, after `make sdl`) fetches the newest FreeRDP 3.x release by sha256 into `~/.cache/burrow-rdp`. It builds with W30's cross GCC against OpenSSL 3, the X client libraries, and W40's SDL2 (FreeRDP's SDL2 client, not SDL3: Burrow's `burrowfb` is an SDL2 video driver).
  - On: `WITH_OSS` (sound out), `WITH_CUPS=OFF`, `WITH_FFMPEG=OFF` (H.264 is "Later"), `WITH_PULSE=OFF`, `WITH_ALSA=OFF`, `WITH_WAYLAND=OFF`, `WITH_SERVER=OFF`, `WITH_INTERNAL_MD4`/`MD5` (NTLM in NLA needs MD4, which OpenSSL 3 only has in its legacy provider).
  - Lands as `xfreerdp` and `sdl-freerdp` (with `wlog` and `winpr-*` tools) shared, rpath to the libraries they share with SDL; the disk is question 1.
- **A census first.** FreeRDP's client on the host's Xvfb under strace connects to a test server (below): a login with NLA, typed keys, a click, the clipboard, a drive, sound, a resize. `tests/regression/census-rdp.txt` holds the result, with `TestCensusRdp` in `kernel/proc` saying each call is served, as every port's census has.
- **Test servers on the host, never the host's Windows session.** RDP servers that run without Windows (question 2):
  - FreeRDP's own servers, built from the same pinned source for the host: `freerdp-shadow-cli` shares an Xvfb (NLA with a SAM file; the picture and input), and the sample server `sfreerdp-server` sends a test sound.
  - `xrdp` in WSL with `pulseaudio-module-xrdp`, which gives clipboard, drive (`thinclient_drives`) and sound in one server.

  Either way the server's picture is a known window, so pixels can be checked. A host-side helper (`tests/smoke/rdp-host.py`) types into it and reads back what arrived. Test credentials and a test certificate are made per run and kept in the run's directory. The smokes never connect to a real Windows machine.
- **Input and the picture.** In X, xfreerdp's keyboard goes through XKB's keycodes (BUG-0094's lesson) and the tablet's absolute pointer through `XI2`. On the console, sdl-freerdp reads `/dev/input/event*` through SDL's evdev and draws through `burrowfb`. Pixel checks use `waitpixel` steps on the server's known window, as browser-smoke and avalonia-smoke do.
- **Channels:**
  - `cliprdr`: X's CLIPBOARD both ways, checked with `xclip` from the X disk or a small `user/x11` helper.
  - `rdpdr` with `/drive:home,/home/burrow`: the server sees the folder, the host reads a file written there, and Burrow reads one the server wrote.
  - `rdpsnd` over OSS: QEMU's `-audiodev wav` records, and `checkwav.py tone` measures.
  - The display-control channel: a dwm resize or `/dynamic-resolution` changes the server's size.
- **What may need the kernel.** Likely nothing. Candidates the census may name: `SO_RCVBUF`/`TCP_NODELAY` pairs (served), `getaddrinfo` over `/etc/hosts`, timers through `timerfd` (W29), `eventfd` and `epoll` (served). Each gap gets its slice's fix and a BUG-NNNN if it is a bug.
- **RemoteApp by hand.** `xfreerdp /app:program:...` against the user's own Windows Server (Session Host) or Windows Pro VM with unlisted programs allowed. Each remote window is its own X window. dwm gets rules to float Windows' menus and dialogs: their `WM_CLASS` from FreeRDP's RAIL windows, in `user/x11/patches`. No open server speaks RemoteApp, so this half has no automated smoke. Its proof is screenshots in REAL_HARDWARE.md and the user's own check.

### [x] W49-S01 FreeRDP on Burrow, and its census (E44.F01)
`scripts/rdp.sh` (`make rdp`): FreeRDP 3 pinned and built for musl into the chosen disk, and the host build of the same source for the test servers. `make rdp-census`: the client on the host's Xvfb under strace against the host's test server, through the steps above (`tests/regression/census-rdp.txt`, `TestCensusRdp`). A first boot: `xfreerdp --version` and `sdl-freerdp --version` on go-unix.img. Proof: the census test with every call served or named, and both versions printed on Burrow.

Done: `scripts/rdp.sh` + `rdp-build.sh` (`make rdp`, after `make sdl`) build FreeRDP 3.34.2 (pinned by the sha256 published beside the release, 2026-12-07) by its CMake with W30's cross GCC into `build/emu-root`, the EMUDATA disk:
- **Clients:** `xfreerdp`, and `sdl-freerdp`, FreeRDP's SDL2 client, which upstream marks deprecated and experimental in favour of its SDL3 client and which has no clipboard; Burrow's `burrowfb` is an SDL2 driver, so the console client stays SDL2's (RISKS R-27).
- **Libraries:** shared under `/opt/emu/lib` beside OpenSSL 3.5.9 (W44's pin, built again here shared with its headers, no legacy provider: FreeRDP's own MD4, MD5 and RC4 serve NTLM), and libXtst and libXdamage (pinned by `make gtk`).
- **Left out:** libxkbfile (its 1.2 builds with meson; FreeRDP only guesses the layout with it), FFmpeg, PulseAudio, ALSA, CUPS, smart cards, USB redirection, Kerberos, Azure AD and JSON. Sound is OSS: FreeRDP's `FindOSS` looks only in CMake's root, so `OSS_INCLUDE_DIRS` names the cross sysroot's `linux/soundcard.h`.
- **Test servers:** the same build gives `freerdp-shadow-cli`, `sfreerdp-server`, `winpr-hash` and `winpr-makecert`, run on the host through musl's loader as test servers, never on Burrow.

`make rdp-census` (`tests/regression/census-rdp.sh`): the shadow server shares an Xvfb behind NLA with a test user from `winpr-hash`'s SAM line. `xfreerdp`, then `sdl-freerdp` (SDL's X11 driver, OpenGL renderer), each on a second Xvfb under strace, log in, take typed keys and a click, and are closed. 67 calls, all served (`tests/regression/census-rdp.txt`, `TestCensusRdp`); no kernel change. The clients' log is stdio's, written at exit, so the census waits for each client to end before reading it. `make rdp-smoke` (in `make test`; `keys/rdp.keys`, `expect/rdp.txt`): go-dev.img with EMUDATA, both clients name their version.

### [x] W49-S02 xfreerdp in dwm (E44.F02)
`make rdp-smoke` (in `make test`; `tests/smoke/rdp-smoke.sh`, `keys/rdp.keys`, `expect/rdp.txt`, `rdp.screen`). Burrow, on go-unix.img with the X disk, FreeRDP's disk and the tablet, runs `xfreerdp` in dwm against the host's test server through QEMU's user network:
- it logs in with NLA, and the server's window is checked by pixel;
- a typed line and a tablet click arrive, and `rdp-host.py` reads them on the host;
- a wrong password is refused, and so is an unknown certificate under `/cert:deny` (TOFU accepted once, then a changed certificate refused).

Proof: the smoke on four CPUs and on one.

Done (2026-12-14). `tests/smoke/rdp-smoke.sh` starts, on the host, an Xvfb showing build/x11-root's `xhello` (which prints each key and button it gets), a SAM file with the test user, and two shadow servers sharing that screen, each with its own certificate (its own `$HOME`). `tests/smoke/rdp-host.py` is a proxy in front of them with a control port: connections go to the first server until a GET of `/switch`, then to the second, so the same host and port show a changed certificate. Burrow logs in as burrow on go-unix.img (the X disk, EMUDATA, the RDPTESTS disk of `tests/rdp`, the tablet, QEMU's user network), and `~/.xinitrc` runs dwm and `tests/rdp/session.sh`:
- `/cert:deny` with nothing known: "certificate not trusted", exit 143;
- a wrong password under `/cert:tofu`: NLA's logon failure, exit 134 (TOFU keeps the certificate);
- the session: dwm floats xfreerdp's 800x600 window below its bar; the keys file waits for xhello's rectangles by pixel (`rdp.screen`; the session's codec gives each colour one step off xhello's own), clicks with the tablet, types "burrow", and closes the window with Alt+Shift+C (xfreerdp runs with `-grab-keyboard -grab-mouse`, or the chord goes to the host); exit 0;
- the proxy switched: the changed certificate is refused under `/cert:tofu` with no one to ask, exit 143.

Afterwards the host wants xhello to have got the click at (300,250) and the keys in order, and the proxy's connections before the switch to have gone only to the first server.

- BUG-0213: Burrow refused `TCP_USER_TIMEOUT`, which FreeRDP sets on every connection; it is now kept by gVisor in milliseconds (`kernel/proc/inetmore.go`), and `session.sh` counts the warnings (none).
- BUG-0214 (open): XInput 2 motion from the virtio tablet carries the pointer's previous position. FreeRDP's shadow server moves only on a motion, so the keys move the PS/2 mouse 2 pixels after the tablet's move.
- Burrow prints FreeRDP's verdicts in its own words: smoke.sh fails a boot on any line with `FAIL` in capitals, and `ERRCONNECT_LOGON_FAILURE` has it.
- Xvfb's `-displayfd` hunts from :0 slowly where WSLg owns `/tmp/.X11-unix`, so the script takes the first display from :70 with no lock file.
- The shadow server sends the root window as black whatever its colour.

### [x] W49-S03 Clipboard, a drive, sound and a resize (E44.F03)
`rdp-smoke` grows the channels:
- the clipboard both ways;
- `/drive:` with a file each way;
- the server's tone through `/dev/dsp`, recorded and measured by `checkwav.py`;
- a dwm resize the server follows (`/dynamic-resolution`), checked by the server's reported size and by pixel.

Proof: the smoke with each channel's check.

Done (2026-12-15). FreeRDP's own servers cannot serve these channels on X11: the shadow server's X11 side has no clipboard and no resize, and neither server sends a drive request. xrdp in WSL would need root on the host. So the host's server is our own: `user/emu/rdp/rdptestd.c` and `rdptestd-channels.c`, about 500 lines on FreeRDP's server library from the same pinned build, built by `scripts/rdp-build.sh` and run on the host through musl's loader like the shadow server, never on Burrow. It listens with TLS (a certificate `winpr-makecert` names `host`) and draws its desktop uncompressed (no codec to agree on): #308050 with a #d06020 band down its right edge. It:
- offers its clipboard text and logs any the client offers;
- reads `to-host.txt` from the first shared drive and writes `from-host.txt`;
- sends user/tone.c's two tones in 100 ms pieces, four ahead of playing: all at once, the client keeps only the first quarter second, since FreeRDP's client drops audio queued past twice a piece and 200 ms; session.sh gives xfreerdp `latency:1000`, which raises those 200 ms, so a burst a loaded guest receives late is kept;
- resizes its desktop to every display-control layout.

`tests/rdp/session.sh`'s fifth run connects xfreerdp with `/dynamic-resolution +clipboard /drive:share,~/share /sound:sys:oss`:
- the clipboard: `xclipt` (`user/emu/rdp/xclipt.c`, an X clipboard tool on EMUDATA) reads the host's text and offers Burrow's;
- the drive: the host's file appears in `~/share`;
- the resize: dwm tiles the window across the screen, then the keys open an st with Alt+Shift+Return, so xfreerdp shrinks into the stack, and close it again. The band at the right edge (`rdp.screen`) shows the host followed each size: 1022x744, 458x744, 1022x744;
- the sound: QEMU records the AC'97, and `checkwav.py tone` hears both tones.

The host checks `rdptestd`'s log for each step.
- BUG-0215: FreeRDP's OSS sound plays nothing without `/dev/mixer`, which Burrow lacked; `kernel/sound/mixer.go` answers the OSS mixer's requests beside each card's `/dev/dsp`.
- `rdptestd` brings up the dynamic channels only once the client is active, as FreeRDP's shadow server does; opened at once, they stayed initialized and display control never opened.

### [~] W49-S04 The console, a bench, the sticks (E44.F04)
- **The console:** `rdp-smoke`'s console half has `sdl-freerdp` full-screen through `burrowfb` with no X: the login, typed keys, the PS/2 mouse or the tablet, and pixels. A second boot at `VIDEO_ODD`'s padded pitch.
- **The bench:** `make rdp-bench` (not in `make test`; `tests/smoke/rdp-budgets.py`) measures the frame rate of a moving picture from the server, and the input latency from a key sent to its pixel on screen. Each is measured on Burrow and on the host's same client and server, with budgets per ACCEL.
- **The sticks:** `make run-unix` and `make usb-all` attach the disk.
- **Real hardware, by hand:** the E73 connects to one of the user's Windows machines on the LAN, the user signs in, and screenshots go in REAL_HARDWARE.md.

Proof: the console half on four and one CPUs, the bench's numbers, and the user's own run on the E73.

Done in QEMU (2026-12-15); the E73 run is the user's, by hand, from REAL_HARDWARE.md's "A remote desktop". `tests/rdp/console.sh` runs `sdl-freerdp /f` against the host's first shadow server and ends it when `tests/smoke/rdp-host.py`'s new `/keys` says xhello got the word typed:
- **The first boot:** after the X session, burrow (the root made with `mkroot.py --player`, so in `video` and `input`) runs it on the 1024x768 console. The remote 800x600 is centred, black around it, the tablet's click lands at its centre, and "console" is typed.
- **A second boot:** `go-dev-odd.img` at fb-smoke's 1280x1024 with a 5248-byte pitch does the same as root (`keys/rdp-odd.keys`, `expect/rdp-odd.txt`, `rdp-odd.screen`).
- **The host's check:** xhello must have both clicks at its centre and both words after the X session's.
- **BUG-0216:** FreeRDP's SDL2 client wants the display's DPI, which `burrowfb` did not answer; it now does, as SDL's KMSDRM driver does.

`make rdp-bench` (`tests/smoke/rdp-bench.sh`, `rdp-budgets.py`) runs `rdptestd` with `RDPTESTD_BENCH` (`user/emu/rdp/rdptestd-bench.c`):
- **Frames:** a bar moves across the desktop for 10 s, sent uncompressed whenever fewer than two frames are unacknowledged.
- **Keys:** each of ten keys flips a square, timed by the server from the key's arrival to the acknowledgement of the frame that answers it.

Both are timed by the server, for the same xfreerdp on the host's Xvfb (keys from xdotool) and in dwm on go-dev.img (keys from the keys file, each waited for by pixel). Under KVM on four CPUs: 32 frames a second against the host's 599, and a key in 3.5 ms against 0.4. Each frame is 96 KB, so the frame rate is Burrow's TCP download rate from the host, the 3-5 MB/s `make net-bench` measures (RISKS R-09), not FreeRDP's drawing. The budgets are KVM's 16 a second and 10 ms; TCG's are loose floors, not yet measured.

`make run-unix` and `make usb-all` attach EMUDATA when `make rdp` built it; `usb-mine` then takes it from `usb-all`'s partitions (one EMUDATA label).

### [x] W49-S05 RemoteApp, and M49 (E44.F05)
- **RemoteApp:** `/app:` windows as dwm clients, with floating rules for RAIL's menus and dialogs, proved by hand against the user's own Session Host or Pro VM (screenshots).
- **The demo:** `make rdp-demo-smoke` (in `make test`). Burrow logs in on go-unix.img, then in dwm `xfreerdp` opens the host's test server: a line typed, a click, a file to the shared drive the host checks, the clipboard both ways, the tone recorded. The same session then opens full-screen on the console; e2fsck runs at the end.
- **Docs:** ARCHITECTURE.md §7.34, PORTING.md's RDP section, `docs/06-guides/REMOTE_DESKTOP.md` (how to reach a Windows machine; Windows editions that accept RDP; Windows Hello accounts need a password), and RISKS R-27.

Proof: the demo on four and one CPUs, and the full suite at the wave's end.

Done (2026-12-15); RemoteApp against the user's own Windows stays a hand check (`docs/06-guides/REMOTE_DESKTOP.md` section 5), as decided. The design's "no open server speaks RemoteApp" did not hold: `rdptestd` serves one, so RemoteApp has an automated smoke after all.
- **RemoteApp in `rdptestd`** (`user/emu/rdp/rdptestd-rail.c`, `rdptestd-railwin.c`): RAIL's handshake, the monitored-desktop order, the client's exec request answered with the program's name, then window orders for an app (a button on a blue ground) and the dialog a click on the button opens, each drawn on the server's desktop where the window is; the client's moves and SC_CLOSE are followed. Words typed are logged by `rdptestd-keys.c`, and `logoff` ends a desktop session as Windows' would.
- **What bit:** FreeRDP's server announces `RemoteWndSupportLevel` 3 by default, which its own client does not know, so it refused every window order; Windows sends 2, and so does `rdptestd`. An empty program name in the exec result is refused. Uncompressed bitmaps are bottom-up: `rdptestd`'s plain desktop hid that for two slices, and the app's button showed it (`rdp-demo.screen` checks the button's edges).
- **dwm needs no rule:** xfreerdp types RAIL windows from their Windows styles (dialogs as `_NET_WM_WINDOW_TYPE_DIALOG`, menus override-redirect), which stock dwm 6.5 floats or leaves alone; it tiles the app, and the server follows the move.
- **`make rdp-demo-smoke`** (in `make test`; `tests/smoke/rdp-demo-smoke.sh`, `tests/rdp/demo.sh`, `demo-console.sh`, `keys/rdp-demo.keys`, `expect/rdp-demo.txt`, `rdp-demo.screen`): burrow (in `video` and `input`) starts X with xfreerdp's RemoteApp against `rdptestd` with the clipboard, a drive and sound; the app tiled, its button clicked by the tablet, "burrow" typed into the dialog and Return closing it, the clipboard both ways, a file each way, the tone recorded; Alt+Shift+C closes the app and the session; then `sdl-freerdp /f` on the console, its desktop checked by pixel and ended by typing `logoff`. The host checks `rdptestd`'s log in order, then checkwav.py and e2fsck.
- **Docs:** ARCHITECTURE.md §7.34, PORTING.md's "Remote desktop", `docs/06-guides/REMOTE_DESKTOP.md`, RISKS R-27.

Later (from E44): H.264 through FFmpeg · the microphone (needs sound capture, shared with a calls wave) · USB headsets · an RDP server on Burrow (E66) · RD Gateway.

Decided 2026-12-14 (the user's answers to the plan's questions):
1. FreeRDP lives on EMUDATA at `/opt/emu`, beside SDL2, `burrowfb` and the shared X libraries; `make rdp` runs after `make sdl`.
2. The test servers are FreeRDP's own, `freerdp-shadow-cli` and `sfreerdp-server`, built on the host from the same pinned source; `xrdp` in WSL only if S03's clipboard, drive or sound cannot be shown without it.
3. The E73's connection to a Windows machine on the user's LAN (S04) and the RemoteApp check against the user's own Windows (S05) stay in this wave, by hand; the user signs in both times.
