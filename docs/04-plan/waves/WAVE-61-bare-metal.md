# W61 Bare metal: Intel graphics and sound  (M61)  — status: in progress (2026-12-31)

Goal: a real PC draws with its own graphics chip and is heard. OpenGL runs on Intel graphics through Mesa's own drivers, X uses it, and every HD Audio card in the machine plays through the socket that has something in it, the monitor's cable included.

Why now (the owner, 2026-12-31): calls (W60) showed what the CPU pays for every pixel, and the ThinkCentre E73 is still silent. Until now a driver without an emulator meant a stick, a photo and a guess (W36-S04). The test box changes that.

Where we start (read 2026-12-31):
- **Graphics:** Burrow draws into the firmware's framebuffer. OpenGL is Mesa's llvmpipe over Xlib; there is no `/dev/dri`, and Xorg is built without DRM, DRI3 and glamor.
- **The test box** (Alienware, Core i9-8950HK) has two graphics chips. Its screen hangs on the NVIDIA one; the Intel UHD Graphics 630 (`8086:3e9b`, Gen9.5) has no screen and nothing to do. The machine has VT-d, not switched on in its Linux. So QEMU can be given the real Intel chip, and Burrow driven on it by a test, with nobody there.
- **Its sound** (`8086:a348`) has a real codec, a Realtek ALC3266, with fixed speakers, a headphone jack and a built-in microphone, and a second codec for HDMI. It can be handed over the same way, with speakers and microphone a few centimetres apart.
- **The ThinkCentre E73** is Haswell (Gen7.5; an i5-4430S has HD Graphics 4600, to be confirmed by its report). It differs from Gen9 where it matters: Mesa's `crocus` instead of `iris`, batches with relocations instead of fixed addresses, a ring instead of context queues.
- **The E73's silence** (`hdaudio: no codec`, W36): Haswell has two HD Audio controllers, HDMI's at 00:03.0 and the board's at 00:1b.0. `drivers/hda` takes the first one it finds and gives up when no codec answers. Likely the cause; not proven until the E73 is heard. A PC with a Radeon has the same shape.
- **What Mesa asks of the kernel** (read from Mesa 26.2.8): `iris` names about 25 `I915_*` ioctls and the sync objects, `crocus` about 20, with no firmware needed. Alpine's Mesa in the `burrow-apk` mirror is a second user.
- **QEMU** has `virtio-gpu`, also with 3D (`virtio-gpu-gl`), so the common half of all this can run in the suite on any host.

Design:
- **One DRM core, three drivers** (ADR-0023). `kernel/drm` answers as Linux does: devices, buffers, shared descriptors, sync objects, screens. Under it: the firmware's framebuffer (every PC), `virtio-gpu` (the suite), `i915`. Programs see Linux's interface, never ours.
- **Gen9 first, then Haswell.** The box runs a test in a minute and Linux on the same chip shows the right answer; the E73 takes a person and a stick. What the two share is proven before the E73 is asked.
- **User space keeps Mesa.** Burrow writes only the kernel half, from Intel's published manuals and Linux's interface headers.
- **A program must not reach another's memory through the GPU.** Every context has its own page tables on Gen9. On Haswell, where that is optional, S08 does it too, or the guide says plainly what one program could read of another's. Buffers are zeroed before they are given out.
- **A hung GPU is reset, not rebooted:** a watchdog, the guilty context banned, the rest carries on, as Linux does.
- **llvmpipe stays** for a machine with no driver, chosen by Mesa itself.
- **Every sound card is used.** All controllers and all codecs are read; the desk (`kernel/sound/desk.go`, W60) chooses between them as it does with headsets.

### [x] W61-S01 Every sound card in the machine (E72.F01, F02)
- **What:** `drivers/hda` starts every controller and reads every codec; one that stays silent is named and passed over. A codec's pins become places to be heard: headphones plugged in silence the speakers and give them back (asked twice a second). The hardware report carries each codec's whole graph, so that a photo or `hw.txt` is enough to write a test from.
- **Proof:** a boot with an empty controller before the good one, which is silent today, is heard. Host tests on real codecs' graphs: the box's ALC3266 and published dumps of the E73's kind and others.
- **Done:** 2027-01-01. `drivers/hda` starts every controller (`driver.go`, `card.go`), finds every way out of a codec and uses those the sockets ask for (`places.go`), and looks at the sockets twice a second (`jacks.go`). That replaces the codec's own call, which comes by an interrupt the driver keeps off and which some codecs never send. A socket without a contact always plays. A microphone just plugged in goes before the built-in one. `hw` has each codec node by node (`report.go`), and a host test rebuilds the codec from those lines. `make hda-smoke` boots a PC whose first controller is empty: silent before (BUG-0345), heard now, on 4 CPUs and on 1. The search was run over 116 codecs published by Linux users: a way out was found for all 114 that have one, and the two that only feed a monitor were passed over. Not proven: a real codec (S02) and the E73 (the owner's first sitting).

### [x] W61-S02 A bench of real hardware (E72.F03)
- **What:** `scripts/realhw.sh` lends the box's Intel graphics or its sound card to one QEMU and takes it back; needs VT-d switched on in the box's Linux, one restart. `make real-sound-smoke` first; it skips where there is no such machine, so it is not in CI.
- **Proof:** Burrow plays a tone on the ALC3266's speakers and its own microphone hears it; the tone is gone when muted. Card lent and returned ten times, Linux's own driver working after.
- **Done:** both, first time. The note is 600 times as strong as with the volume at 0. `docs/05-testing/REAL_HARDWARE_BENCH.md`. The graphics chip is not lent yet: a program on the box's desktop had it open, and the script refuses then. S06 does it first.

### [x] W61-S03 `/dev/dri` (E41.F01, F03)
- **What:** ADR-0023; `kernel/drm`: `card0` and `renderD128`, version, capabilities, buffers and their `mmap`, PRIME descriptors, sync objects and fences, atomic and legacy screen setting, events. On top of the firmware's framebuffer first, then `drivers/virtiogpu` in 2D with sizes changed while running. The console and `/dev/fb0` give the screen up and get it back. Screens belong to one master, the render node to the `render` group.
- **Proof:** `make drm-smoke`: `modetest` lists and sets, a program flips pages without tearing, a buffer is shared between two processes, a killed program's screen returns to the console. libdrm's own tests where they apply.
- **Done:** 2027-01-01. `kernel/drm` is the core; `drivers/fwdrm` puts it on the firmware's framebuffer, so `/dev/dri/card0` is there on every PC, and `drivers/virtiogpu` on QEMU's card, whose screen follows its window. `make drm-smoke` runs `/bin/drmtest` on both, on 4 CPUs and on 1: 300 pictures in 5.0 s with none missed, and each of four caught in flight is whole on the virtio card. On the firmware's framebuffer one can be caught half way, since it is copied to while it is shown. libdrm 2.4.134's `modetest` lists, sets modes, flips at 60 Hz and sets one atomically. There is no render node yet: neither card draws by itself (S04). The checks of the saved screens found the console shown before it had drawn itself, a flash of black after every program; it draws first now.

### [x] W61-S04 Mesa on a GPU (E41.F01)
- **What:** virtio-gpu's 3D contexts; Mesa rebuilt with EGL, GBM, DRI and the drivers `virgl`, `iris`, `crocus` and `llvmpipe` in one build (its compiler parts run on the host).
- **Proof:** `make gl-smoke`: the same scene through `virgl` and `llvmpipe`, compared as pictures; a machine with no GPU still draws. Runs in the suite, no real hardware needed.
- **Done:** 2027-01-01. `drivers/virtiogpu` gives each program a context of its own on the host (`render.go`), which reaches only the buffers the program has; work goes by `EXECBUFFER` with fences, and the render node is there when the host can draw. `scripts/mesa-gpu.sh` builds libdrm and Mesa with EGL, GBM, GLES and the drivers `virgl`, `iris`, `crocus` and `llvmpipe` in one library of 86 MiB. It stands beside W40's X-only `libGL`, which S05 replaces: this one's GLX wants an X server with GLX. `make gl-smoke`: a shaded, chequered ring behind glass by `virgl` and by `llvmpipe`, 0.07 of 255 apart on average, on the screen and on the render node; two programs at once; one killed at work; and on a plain VGA Mesa takes the CPU by itself. On 4 CPUs and on 1. The card's half needs a `/dev/dri` on the machine that runs QEMU, so CI skips it.

### [x] W61-S05 X on DRM (E41.F03, F04)
- **What:** Xorg with DRM, DRI3, Present, GLX and glamor on the modesetting driver, and `fbdev` where there is none; `xrandr` changes the size while programs run; the hardware's cursor.
- **Proof:** `make x11-gl-smoke`: glxgears and an emulator's OpenGL output in a window; the size changed under dwm; the X smokes as before, on both drivers.
- **Done:** 2027-01-01. One Mesa now, with GLX through DRI: W40's X-only `libGL` is gone. `make xorg` after `make mesa` builds the server with GLX, DRI3, Present, glamor and the `modesetting` driver (`scripts/xorg-gl.sh`), and `/opt/x11/bin/X` chooses: `modesetting` with glamor on a card that draws, `modesetting` with X's own drawing on one that only shows, `fbdev` on the firmware's framebuffer. `make x11-gl-smoke` on both of QEMU's cards: sdltest's and DOSBox's OpenGL by the pixels of their own smokes, glxgears while `xrandr` goes from 1024x768 to 1280x720 and 800x600 under dwm (at 60 a second on the card that draws: the screen's rate), the card's own pointer, and the whole of x11-smoke. The other X and OpenGL smokes pass with the new server and library. Glamor through llvmpipe showed stale window borders: its threads were still drawing when the kernel was told what changed. X does not do that now. A window dragged to another size in QEMU needs `xrandr --output Virtual-1 --auto`, as there is no udev to tell X.

### [x] W61-S06 The Intel chip answers (E41.F02)
- **What:** `drivers/i915` for Gen9: the chip woken and kept awake, its address table, page tables for a context, interrupts, the render and copy engines started, a context run that writes a number to memory. `hw` names the chip.
- **Proof:** `make real-gpu-smoke` on the box: the number arrives, by interrupt; a loop that never ends is caught and reset; a write outside a context's memory faults and spoils nothing. Pure parts host-tested.
- **Done:** 2027-01-01. `kernel/drivers/i915`, and it all works on the test box's UHD 630: `make real-gpu-smoke` runs the console's `gputest` there. A stray write is dropped rather than reported: the chip reports no fault for an address without an entry but sends it out as it is (PIT-234), so every address leads somewhere, and what is not mapped leads to zeros that cannot be written. A command the engine does not know ends its context at once, a loop after 5 s; only that engine is reset and the work behind it is done. The host tests have a fake chip that reads the same images, tables and rings. The chip does not rest yet (S07), and the screen stays the firmware's (S09).

### [x] W61-S07 Mesa's iris (E41.F02, F04)
- **What:** the rest of what `iris` asks: `execbuffer2`, contexts, waits, tiling, caching, memory the user owns, the chip's description; clocks raised under load and lowered after.
- **Proof:** on the box: S04's scene the same as Linux draws on the same chip; a part of Mesa's own test suite with its results beside Linux's; two programs at once; an hour of load with no memory lost. Numbers against llvmpipe and Linux.
- **Done:** 2027-01-01. `/dev/dri/card1` and `renderD129` beside the firmware's screen, with Linux's `i915` requests behind them, and Mesa's iris runs on them unchanged. The picture is the one Linux draws on the same chip, byte for byte. Instead of Mesa's own tests it is Khronos' (dEQP, which Mesa is tested with too): 62,961 cases of OpenGL ES 2 and 3 (`make gl-tests`), and every one ends as it does under Linux. An hour of two programs drawing, one of them killed each round: memory in use 120.8 MB in the first round and 120.5 MB in the last. 1920x1080 pictures a second: 2400 on Burrow with iris, 863 under Linux with its clock left alone, 71 on Burrow with llvmpipe. Most of Linux's distance is its clock, which stays low under so short a load; pinned at 1200 MHz, 512x512, it makes 5264 where Burrow makes 3100 to 4100. The speed found BUG-0346 and BUG-0347, two waits of a clock tick that every user of short sleeps paid. The chip's clock rises under load and it sleeps when idle. Not offered: the copy engine to programs, priorities between programs, relocations and objects without a fixed address (crocus wants the last two: S08).

### [x] W61-S08 The E73's chip (E41.F02)
- **What:** Haswell: its ring, contexts, relocations, page tables and workarounds, for `crocus`. Written against the manuals and a fake chip that checks what is written to it.
- **Proof:** host tests here; the chip itself in the owner's second sitting, below. Until then the slice says "not run on the chip".
- **Done, and not run on the chip:** 2027-01-01. `drivers/i915` drives two generations behind one interface (`gen.go`): Gen9 as before, proven again on the box's chip after the split, and Haswell. New for Haswell are a ring for each engine with contexts switched by command (`ring7.go`), its page tables (`gen7space.go`), its registers, workarounds and interrupts (`gen7.go`, `gen7regs.go`), relocations with the driver choosing each buffer's place (`relocate.go`, `fit.go`), and a checker that reads a program's commands by Linux's tables before they run with the kernel's rights (`parser.go`). The fake chip stops a test at a switch without its flush, a write lost in the full queue, a stale page-table entry and a context loaded from nothing. One frame of Mesa's real crocus, recorded on the host through Mesa's stand-in for the kernel, goes through the whole path as a test (`crocus_test.go`). What is weaker than on Gen9: all programs share one address space on the chip, as with Linux's "aliasing" tables, so a program that guesses an address can read or change another's buffers; and what a program leaves in the chip's own registers and caches is not cleared for the next. REAL_HARDWARE.md says so.

### [x] W61-S09 The screen on Intel (E41.F03)
- **What:** the mode the firmware set is taken over, not set again: pages flipped at the refresh, the cursor, the monitor read, the console drawn on it, for Haswell and Gen9. The monitor's sound (HDMI and DisplayPort): its power switched on, its abilities passed to the codec, one more place in S01's choice (E72.F04).
- **Proof:** host tests on register traces; the E73 in the second sitting. The box's Intel chip has no screen, so nothing here is proven there but the code that reads.
- **Done, and not seen on a screen:** 2027-01-01. `drivers/i915/display` takes over the pipe that shows the console, reads its timing, the monitor's EDID (over the HDMI cable's two wires or DisplayPort's channel) and the real length of a picture, and from then on changes only which buffer the plane reads. A change ends, for the program, with the picture that really shows it. Pictures are mapped past the chip's cache and written back from the processor's (`amd64.FlushFrames`), because the screen reads memory itself. Haswell's cursor is the chip's; on Gen9 programs draw it, since the chip's would need the memory buffers between the planes shared out again. The chip starts before the sound cards now (`driver.Early`), wakes the codec of the monitor's cable and passes on what the monitor says; `drivers/hda` opens it as `/dev/dsp1`, which also plays what is meant for `/dev/dsp` while nothing else can (`sound.Spare`). kargs `off=i915.screen` and `off=i915` leave them alone. The fake chip fails a test for a register nobody should touch and one without power. On the box the chip starts as before and says that the console is not on its screen. Not here: a monitor plugged in later, DisplayPort shared by several, sound to a monitor the firmware treats as DVI.

### [ ] W61-S10 Programs on the GPU (E41.F04)
- **What:** `/dev/dri` in `burrow-apk`'s containers, so Firefox and Alpine's programs draw with it (WebGL, scrolling, video scaled); SDL games and the emulators; a guide, `docs/06-guides/GRAPHICS.md`, and manual pages.
- **Proof:** `make browser-gl-smoke` (WebGL through virgl in the suite, through iris on the box); a W60 video call's CPU use with and without.

### [ ] W61-S11 M61
- **What:** the demo, ARCHITECTURE.md §7.46, REAL_HARDWARE.md, the gallery, the full suite, the wave's docs, the stick for the second sitting.

Exit: **M61 demo — the PC's own hardware.** On the box, `make real-demo-smoke`: Burrow on the real Intel chip runs a game and a WebGL page in Firefox faster than llvmpipe, its picture right, while music plays on the real speakers and is heard by the microphone. In the suite, `make graphics-demo-smoke` does the same on virtio-gpu.

What needs the owner:
1. **The box restarted once, for S02:** done 2026-12-31, with a boot entry of its own that adds `intel_iommu=on iommu=pt`; the old entry stays. The Intel chip is alone in its group and can be reset.
2. **The E73, first sitting, after S01** (ten minutes): boot the stick, listen for the tone on speakers and headphones, send `hw.txt`.
3. **The E73, second sitting, at the end:** `gltest` and `startx` on its own chip, the monitor's sound. If something fails, `/var/log/boot.log` comes back, and one or two more tries are to be expected.

Not in this wave:
- **AMD and NVIDIA graphics**, which need signed firmware; the A10 and the Athlon keep the firmware's framebuffer. Their sound is S01's.
- **Newer Intel** (Gen11 on, Arc), Vulkan, video decoded by the chip, a monitor's mode set from nothing on Intel, a second monitor.
- **Laptops' newer sound** (a signal processor in front of the codec, SOF), Bluetooth (E59), Wi-Fi, Intel's I210 and I219 network cards.

Risks:
- **The E73 may stay unproven.** S08 and S09 are written without the chip. The wave can close on the box's chip with the E73's part marked open, never as done.
- **The lending may not work** on this laptop (its firmware, a chip that does not reset). S02 comes early to find out. Then the choices are booting Burrow itself on the box or Linux's virtual Intel GPU (GVT-g), and the owner is asked.
- **A hung chip can take the box with it**, and the suite with it: real-hardware jobs never run beside the suite.
- **Mesa's Intel compiler is large** and its build new here; S04 finds out before any driver depends on it.
- **Wrong page tables write anywhere.** VT-d fences the box in; the E73 has no fence, so its first run is from the stick with no disk mounted for writing.
- **DRM touches the console, X and `/dev/fb0`**, which nearly every screen smoke uses. The old path stays until the suite is green on the new one.
