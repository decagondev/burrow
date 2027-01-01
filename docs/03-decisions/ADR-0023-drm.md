# ADR-0023: Linux's DRM interface, one core and small drivers

- **Status:** Accepted
- **Date:** 2027-01-01
- **Wave:** W61

## Context
Burrow's screen has been the framebuffer the firmware set: one size, drawn by the CPU. To use a graphics chip, a program needs to hand it work, to share buffers with the X server and to change the screen's mode. Mesa (the OpenGL drivers), Xorg's modesetting driver and libdrm do all of that through Linux's DRM devices, `/dev/dri/card0` and `/dev/dri/renderD128`. Mesa's Intel drivers also need Linux's own requests for that chip (W61-S07).

## Options
1. **An interface of our own**, with a Mesa driver and an X driver for it. Small and ours, and every program that draws would need a port.
2. **Linux's DRM drivers brought over**, with a layer that looks like Linux inside. i915 is about half a million lines and rests on most of Linux's memory management.
3. **Linux's interface, our own code behind it.** Programs run as they are. What is written is what those programs use.

## Decision
Option 3, as ADR-0003 and ADR-0016 chose before it.

- **`kernel/drm` is the core**: clients and their master, buffers with handles, names, mappings and PRIME descriptors, fences, sync files and sync objects (timelines too), screens with planes and properties, atomic changes, events. It knows no hardware.
- **A driver is small.** It implements `drm.Driver` (who it is, its outputs, a buffer made known to the device and forgotten) and `drm.Output` (the monitor, the formats, and `Show(Frame)`). Requests of its own, 0x40 to 0x9F, it adds as a table.
- **Three drivers**: `fwdrm` for the firmware's framebuffer, as Linux's `simpledrm`, so that `/dev/dri` is there on every PC; `virtiogpu` for QEMU, where the core is tested; `i915` for the Intel chips (S06 on).
- **Every screen change is an atomic one.** `SETCRTC`, `PAGE_FLIP`, the cursor requests and `DIRTYFB` are written as changes to the same state, so there is one way a picture reaches the screen.
- **An output is a fixed set**: one CRTC, one primary plane, a cursor plane if the device has one, one encoder, one connector. Linux lets them be wired freely; no program in the ports asks for that.
- **One change for each picture.** A second before the first is shown waits, or gets `EBUSY` if it would not wait. Where a device does not say when its picture ended, a clock at the mode's rate does.
- **The text console belongs to a card.** It stands aside from the first picture a program shows until that program is no longer master, however it ends. Then the console draws first and its framebuffer is shown after, so that nobody sees a blank screen.
- **Buffers are shared memory** (`proc.DeviceBuffer`, as the webcam's): a program's mapping outlives the buffer's handle and the device.
- **Who may do what is Linux's rule.** The first to open `card0` is master and only the master changes screens. A buffer belongs to the client that made it, and goes to another only as a descriptor, or as a name between clients the master let in. The render node can touch no screen. `card0` is for the group `video`, `renderD128` for `render` (105), and Burrow's user is in both.

- **A program's work runs in a context of its own** (`drm.Session`, W61-S04), which reaches the buffers the program has handles for and no others.

## Consequences
- A device needs more from its caller than memory: new descriptors, others' descriptors, to wait, who asks. `devfs.Caller` is that, and `kernel/proc/devcaller.go` gives it.
- Requests have the sizes of Linux's headers. `uapi.go` is generated from them and a test compares every struct with its request's number; a shorter struct from an older program is filled up with zeroes, as on Linux.
- The virtio card keeps its own copy of a picture, so a picture is never seen half drawn. The firmware's framebuffer is copied to while it is shown, so there it can be.
- While a virtio card shows a program's picture its plain VGA memory is not on the screen. The console's framebuffer becomes one more picture there, copied at most 30 times a second.

- **Intel's screen is taken over, not set** (W61-S09). The firmware has chosen the cable, the clock and the mode, which is most of what a display driver is, and the part that differs on every chip. Burrow changes what the plane reads. The price: one size, no monitor plugged in later. The chip's screen tells when its pictures begin (`drm.Beat`), by the line it is at and a period measured once, so no interrupt is needed.

## Not taken
Leases, writeback connectors, colour tables, overlay planes, `GEM` names across devices, and syncobj waits with a deadline hint are answered as Linux answers them on a device that has none.
