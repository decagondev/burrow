# A bench of real hardware (W61-S02)

QEMU has no model of a Realtek codec's pins or of an Intel graphics chip. Where the PC that runs the tests has the real thing, Linux can lend it to one QEMU (VFIO): Burrow in the guest then drives the chip itself, and nobody has to sit there. What only a person can judge stays in `docs/06-guides/REAL_HARDWARE.md`.

None of this is in `make test` or CI: the smokes skip unless a device is lent. So run them by hand at each wave's end, and after any change to sleeping, the scheduler or interrupts: BUG-0349 stood for four slices because nobody did.

## What the PC needs

- Linux with the IOMMU on: VT-d (or AMD-Vi) in the firmware, `intel_iommu=on iommu=pt` on the kernel's command line. `ls /sys/kernel/iommu_groups` is empty without it.
- A user who may run `sudo` without a password, and KVM.
- For graphics: the screen on another chip (a laptop whose panel hangs on its NVIDIA chip), and the desktop kept away from the Intel one. GNOME leaves a card alone that udev gives the tag `mutter-device-ignore`.

`scripts/realhw.sh status` names the devices, their groups and their drivers.

## Lending

```sh
scripts/realhw.sh sound make ACCEL=kvm QEMU_CPU=host real-sound-smoke
scripts/realhw.sh sound+gpu make ACCEL=kvm QEMU_CPU=host real-demo-smoke   # both, as REALHW_SOUND and REALHW_GPU
```

The script takes the device from Linux's driver, gives it to `vfio-pci`, runs the command with `REALHW=<PCI address>`, and gives it back, whether the command passes, fails or is killed. Run it outside a container; the command may start one, with `REALHW` passed on and `/dev/vfio` in it.

It refuses when:

| Refusal | Why |
|---|---|
| another QEMU runs | a driver under test can take the PC down, and a whole suite with it |
| the chip drives a screen | the PC's user would lose it |
| a program has the graphics chip open | its driver would be pulled from under it; the message names the program |
| there is no IOMMU group | the guest could write anywhere in memory |

**Groups.** A device is lent with its IOMMU group. An Intel PC's sound shares one with the SMBus and the firmware's flash (`1f.4`, `1f.5`): those lose their Linux drivers for that time and are never handed to the guest.

**No reset.** The sound function has no reset of its own (`Cannot reset device` in the log is that), so the guest finds it as Linux left it, as a PC's firmware leaves it too. The driver must reset the controller itself, and does.

## The smokes

| Target | Lent | What it proves |
|---|---|---|
| `real-sound-smoke` | `sound` | the PC's speaker plays 1000 Hz, then 1600 Hz, then 1000 Hz at volume 0, and its own microphone hears the first two and not the third. Six seconds, aloud, at half volume |
| `real-gpu-smoke` | `gpu` | the chip's two engines write a number that comes by interrupt, take turns between contexts, drop stray writes, and are reset alone after nonsense or a loop without end, while the work behind goes on. The console's `gputest`, twice. Then, where `make sdl mesa busybox` was made, Mesa's iris on it on four CPUs and on one (S07): a picture beside the CPU's, two programs at once, over 1200 pictures of 512x512 a second |
| `real-browser-smoke` | `gpu` | Firefox from Alpine, in its container, draws a WebGL page with the chip: the picture read back right, 164 a second against 44 by the processor (S10). Firefox has no window there, as the chip has no screen |
| `real-demo-smoke` | `sound+gpu` | M61's demo (S11): a note plays from the speakers for about a minute while Doom and then Firefox's WebGL page are drawn by the chip, and the microphone hears it in every half second; then both again by the processor, which must be slower. Aloud, at half volume |
| `gl-tests` | `gpu` | 62,961 of Khronos' tests for OpenGL ES 2 and 3 end as they do under Linux on a UHD 630 (`tests/gl/*.txt.gz`; `make gl-cts` first). On another chip, make that list anew under its own Linux |

The first run (2027-01-01, a laptop's ALC3266): 1000 Hz measured 5321 while it played and 3.6 muted; 1600 Hz measured 6042, and 9.9 while the other note played.

`real-gpu-smoke`'s first pass (2027-01-01, UHD Graphics 630): a number written and reported in 0.1 to 0.3 ms, 800 pieces of work of two contexts in about 80 ms on the render engine and 25 ms on the copy engine. The chip needs neither its ROM nor the PC's place for it (`00:02.0`) in the guest.

**Mesa on the chip (S07, 2027-01-01).** The same musl build of Mesa on Burrow and on the PC's Linux, `gltest rate`, pictures a second:

| | 512x512 | 1920x1080 |
|---|---|---|
| Burrow, iris, 4 CPUs | 3119 | 2385 to 2476 |
| Burrow, iris, 1 CPU | 4092 | 2724 |
| Linux, iris, its clock left alone | 1339 | 863 |
| Linux, iris, clock pinned at 1200 MHz | 5264 | not measured |
| Burrow, llvmpipe, 4 CPUs | | 71 |
| Linux, llvmpipe | | 119 |

Linux raises the clock slowly under work this short; Burrow raises it at once. Of an hour of load: two programs drawing, one killed each round, 5901 test cases a round, 21 rounds; memory in use did not grow and the rate stayed near 1900 (1024x1024).
