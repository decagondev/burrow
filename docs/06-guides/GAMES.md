# Games and emulators on Burrow

Burrow runs SDL2 programs the way Linux does: in an X window under dwm, or full-screen on the console through `/dev/fb0` and `/dev/input`, with sound through OSS's `/dev/dsp`, game pads through evdev and `/dev/input/jsN`, and OpenGL through Mesa, by the graphics card where there is a driver ([GRAPHICS.md](GRAPHICS.md)) and by the processor elsewhere. On top of that W40 ported two games and four emulators. This guide is for whoever plays them or adds a game. The wave is [WAVE-40](../04-plan/waves/WAVE-40-sdl-emulators.md), the design [ADR-0018](../03-decisions/ADR-0018-emulators.md) and ARCHITECTURE.md §7.25. Porting another SDL program is PORTING.md's SDL section.

## 1. What is where

Everything lives on the EMUDATA disk (`build/emu-data.img`, ext2), which the kernel mounts at `/opt/emu`; `/etc/profile` puts `/opt/emu/bin` in `PATH` and the disk's `emu.env` joins every program's environment. Build it with `make sdl sdl-games mesa dosbox scummvm amiberry 86box` (in that order; each after the ones it names), and `make run-unix` attaches it.

| Command | What it runs |
|---|---|
| `cdoom` | Chocolate Doom 3.1 on Freedoom, with OPL music and the game pad |
| `tyrian` | OpenTyrian 2.1 with Tyrian 2.1's freeware data |
| `dosbox-run [args]` | DOSBox Staging 0.83 with C: at `/tmp/dos` (FreeDOS's TREE and MEM and Burrow's test programs copied in) |
| `scummvm-run [sky\|queen]` | ScummVM with Beneath a Steel Sky and Flight of the Amazon Queen, the freeware releases |
| `amiberry-run <config>` | Amiberry 7.1 booting AROS (`a1200`, `a1200-jit`), or your own Kickstarts (`a500-kick13`, `a600-kick205`, `a1200-kick31`, `a4000t-kick35`) |
| `86box-run <machine>` | 86Box 6.0: `xi8088` (a free BIOS), and with your own ROMs `ibmxt`, `pc1640`, `ibmat`, `386dx`, `486`, `pentium`, `tinyos` |
| `glxgears`, `glxinfo -B` | Mesa: the graphics card, or llvmpipe on the CPU |
| `sdltest` | Burrow's SDL check: draws, echoes keys and clicks, plays a tone |

Each launcher keeps its writable files under `/tmp` (DOSBox's C:, ScummVM's configuration, Amiberry's home, 86Box's machine directory), so the disk stays read-only and every run starts the same.

## 2. In X or on the console

With `DISPLAY` set (in st under `startx`), a program opens an X window. 86Box and Amiberry's own fullscreen configurations take the whole screen; dwm floats a fixed-size window (Alt+Shift+Space toggles floating). Without `DISPLAY` (on the screen console), SDL uses Burrow's `burrowfb` video driver: the program's window is drawn at the screen's top-left corner (a program that goes fullscreen, as 86Box and Amiberry do here, fills it), and keys and the mouse come from the event devices. The console is restored when the program exits, even when it is killed.

The console needs `/dev/fb0` and the input devices. They belong to root and the groups `video` (the framebuffer) and `input` (`/dev/input/*` and `/dev/uinput`), mode 0660, as on Linux. Root adds a user to them once:

```sh
su -c 'addgroup burrow video; addgroup burrow input'
```

and the user's next login has them (`id` lists `44(video)` and `97(input)`). A root disk made with `scripts/mkroot.py --player` has burrow in both already. In X the server opens the devices for its clients, so playing in a window needs neither group, except for a pad made through `/dev/uinput`.

## 3. Keys, pads and sound

- **Quitting**: Chocolate Doom's menu (Esc, Quit Game), DOSBox's `exit` or Ctrl+F9, ScummVM's Ctrl+Q, Amiberry's F11 (F12 opens its GUI), 86Box's menu (Right Ctrl+F11, then "exit").
- **Pads**: USB HID game pads and joysticks become `/dev/input/eventN` and `/dev/input/jsN` when plugged in (and go away when pulled); SDL's controller database maps them as Linux would. `padtest list` shows them; `padtest play ...` makes a virtual one through `/dev/uinput` (the smokes' pad, since QEMU has none). DOSBox maps the first pad to the game port.
- **Sound**: SDL plays through OSS's `/dev/dsp` (AC'97 or HD Audio; `SDL_AUDIODRIVER=dsp,dummy` in `emu.env`), and on a machine with no card Burrow drives, programs run silent. QEMU's run targets have no sound unless `RUN_AUDIO=pa`.
- **Mice**: Amiberry wants a relative mouse. Under QEMU the tablet (`TABLET ?= 1` on the run targets) moves X's pointer absolutely; Amiberry still works, but the PS/2 mouse (`TABLET=0`) feels like an Amiga's.

## 4. Your own ROMs

Burrow ships no ROM it may not give away. AROS stands in for Kickstart and the Xi 8088's BIOS is free, but most PCs and every VGA BIOS 86Box can use are not. Put ROMs you legally own in `USER_ROMS` (`~/.cache/burrow-emu/roms` on the build machine; its `README.txt`, made by `make user-roms`, lists the layout). `make pc-roms` fetches 86Box's ROM set into it, and `build/user-roms.img` becomes the USERROMS disk at `/opt/roms`. Nothing in it is copied into the repository or a published image; the smokes that need it (`86box-smoke`, the second boot of `emu-demo-smoke`) skip without it.

86Box keeps each machine's CMOS in `/opt/roms/nvr/<machine>` when that directory is writable by the player, so BIOS setup lasts like a battery-backed board's; otherwise for one run. An AT-class BIOS stops at an empty CMOS and asks for setup once.

## 5. Recompilers and W^X

Burrow refuses memory that is writable and executable at once (W38's W^X, kargs `wx=enforce`). DOSBox's dynamic core, Amiberry's JIT, 86Box's dynamic recompiler and llvmpipe all generate code: each was patched to map its code pages writable, then executable, never both, or carries `.note.burrow.wxneeded`, which exempts that one program. A refused mapping is an audit `wx` record and, in a smoke, a failure.

## 6. How well they run

`make emu-bench` runs Chocolate Doom's timedemo, glxgears and DOSBox's `spin.com` on the host's Xvfb and in dwm on Burrow, and `tests/smoke/emu-budgets.py` holds Burrow to a share of the host's per `ACCEL` (the measurements are in the wave file). `make mesa-bench` is glxgears alone.
