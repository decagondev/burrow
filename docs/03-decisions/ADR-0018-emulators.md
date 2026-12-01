# ADR-0018: Games and emulators as SDL2 ports on Linux's device interfaces, with the user's own ROMs on a disk of their own

- **Status:** Accepted
- **Date:** 2026-12-01
- **Wave:** W40

## Context
After W39 Burrow had a desktop (Xorg, dwm), sound (OSS's `/dev/dsp` on AC'97 and HD Audio), a framebuffer and event devices, and W^X for every program. Games and emulators want more of the same machine at once: SDL2 for windows, input, sound and timing; game pads; OpenGL; recompilers that write code at run time; and firmware (BIOSes, Kickstarts) that is mostly not free. W40 had to decide where SDL meets Burrow, how pads appear, what OpenGL is, how a recompiler lives with W^X, who may use the screen and the pads, and where firmware Burrow may not ship comes from.

## Options
1. **A Burrow back end for each layer**: SDL video, audio and input drivers that speak Burrow-only calls, a pad API of Burrow's own. Small and fast, but every program and library that probes Linux's devices on its own (Chocolate Doom's OPL timer, DOSBox's joystick code, 86Box's FAudio) would need a patch.
2. **Linux's interfaces, SDL unchanged where it can be**: X11 through Xorg, OSS's `/dev/dsp`, evdev, joydev and uinput for pads, Mesa's GLX over Xlib; one SDL video driver of Burrow's own only where Linux's (kmsdrm) needs what Burrow lacks.
3. **A single emulation front end** (RetroArch with cores): one port, many machines, but its own menus, its own content rules and a large surface that is not any program's own.

## Decision
We choose option 2.

- SDL2 2.32 is built with X11 and OSS, unpatched except for `burrowfb` (`user/emu/sdl/SDL_burrowfb.c`): the console through `/dev/fb0`, keys and mice from `/dev/input/event*` with no udev. It writes the framebuffer in rows and never reads it (BUG-0112's lesson).
- Pads are Linux's: run-time event devices, `/dev/input/jsN` (joydev) and `/dev/uinput` (`kernel/evdev/pad.go`, `joydev.go`, `uinput.go`); USB HID pads by their report descriptors (`kernel/usb/report.go`). Tests make pads through uinput (`padtest play`), since QEMU has none.
- OpenGL is Mesa's llvmpipe (and softpipe) behind GLX over Xlib, LLVM static; no GPU and no DRM.
- Recompilers keep W^X: DOSBox's dynamic core and Mesa map code writable, then executable (patches in `user/emu/patches`); Amiberry's JIT and 86Box's dynarec, which need both at once, carry `.note.burrow.wxneeded`, which exempts that one program (W38-S05).
- The framebuffer belongs to group `video` and the input devices and uinput to group `input`, mode 0660, as on Linux (`devfs.Group`; gids 44 and 97 in `kernel/cmd/kernel/initrd.go` and `scripts/mkroot.py`). Root adds a player to them; `mkroot.py --player` does it for a personal stick.
- Each program gets a launcher (`cdoom`, `dosbox-run`, `scummvm-run`, `amiberry-run`, `86box-run`) that keeps its writable state under `/tmp` and its data on the read-only EMUDATA disk.
- Burrow ships only free content: Freedoom, Tyrian's and ScummVM's freeware games, AROS for the Amiga, the Xi 8088's BIOS, FreeDOS. Firmware a user owns (86Box's ROM set, IBM's VGA BIOS, Kickstarts, disk images, each 86Box machine's CMOS) lives in the user's own folder, which becomes the USERROMS disk at `/opt/roms` and is never part of the repository or a published image. Tests that need it skip without it.

## Consequences
- Chocolate Doom, OpenTyrian, DOSBox Staging, ScummVM, Amiberry and 86Box build from their releases with few patches, and the next SDL2 program will likely need none.
- `make sdl-census` keeps each port's system calls under watch; the kernel work W40 needed was Linux's own interfaces (pads, uinput, `mmap` hints, `sched_setscheduler`), each useful beyond games.
- CI cannot run 86Box beyond the Xi 8088's free BIOS, and the Xi 8088 has no free VGA BIOS: `86box-smoke` and the demo's second boot run only on a machine with the user's ROMs.
- No GPU: llvmpipe on four CPUs runs glxgears at about 40% of the host's rate under KVM; 3D games beyond that wait for virtio-gpu.
- A player must be in `video` and `input` to use the console and pads, as on Linux; X needs neither, since the set-user-id server opens the devices.
