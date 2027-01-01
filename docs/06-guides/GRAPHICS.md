# Graphics cards

Programs on Burrow draw with the graphics card where there is a driver for it, and with the processor everywhere else. Nothing has to be chosen for that. This guide says what draws on your PC, how to see it, and what to do when a picture is wrong. The design is [ADR-0023](../03-decisions/ADR-0023-drm.md), the wave [WAVE-61](../04-plan/waves/WAVE-61-bare-metal.md), the interface `man dri`.

## What draws

| The PC | `/dev/dri` | OpenGL is drawn by |
|---|---|---|
| QEMU with `-device virtio-vga-gl -display gtk,gl=on` | `virtio_gpu`, with a render node | the host's card |
| Intel's graphics, sixth to tenth generation (Gen9: Skylake to Comet Lake) | `i915`, with a render node | the chip (Mesa's iris) |
| Intel's graphics, fourth generation (Haswell) | `i915`, with a render node | the chip (Mesa's crocus), **on paper**: it has not been run on a real one |
| any other | `simpledrm`, the firmware's screen | the processor (Mesa's llvmpipe) |

```mermaid
flowchart LR
    P["a game, a browser"] --> M["Mesa"]
    A["a program in a container"] --> MA["Alpine's Mesa"]
    M --> R["/dev/dri/renderD128"]
    MA -->|"the same device"| R
    R --> G["the chip"]
    P -->|"finished pictures, by DRI3"| X["Xorg"]
    X --> C["/dev/dri/card0"] --> S["the screen"]
```

Burrow's own Mesa is on the EMUDATA disk (`make sdl mesa`), and Xorg needs it to use a card: without that disk X shows its pictures through the firmware's framebuffer, and programs in windows draw with the processor.

## Seeing what draws

```sh
ls -l /dev/dri                  # card0 is the screen; renderD128 is there if something can draw
glxinfo -B                      # in X: "OpenGL renderer string" names the chip, or llvmpipe
gltest rate 5 1920 1080         # without X: pictures a second, for five seconds
GBM_ALWAYS_SOFTWARE=1 gltest rate 5 1920 1080     # the same by the processor
drmtest                         # the cards, their screens and sizes
```

`/var/log/boot.log` has a line of each driver (`[i915]`, `[virtiogpu]`) and of each card (`[drm]`). Who may draw is in the group `render`, who may take the screen in `video`; the user made with the disk is in both, and `addgroup <name> render` (as root) adds another.

## Browsers and other programs of Alpine

A container made by `burrow-apk` has the cards since W61. One made earlier gets them at its next start; if it is older than W60, make it again. Alpine's Mesa comes with any program that draws and knows the same chips.

Firefox draws WebGL with the card by itself, and puts its pages together with it in X. To make sure, open `about:support` and look for *WebGL 2 Driver Renderer*. To compare, or to get round a fault of the card's driver:

```sh
burrow-apk run env LIBGL_ALWAYS_SOFTWARE=1 firefox-esr
```

Measured with a page of our own (`make browser-gl-smoke`, `make real-browser-smoke`): a picture of 900x450 with up to 200 steps of work for each pixel, drawn and read back as often as it goes, on four CPUs of the project's test laptop.

| Drawn by | pictures a second | the same, shown in the page |
|---|---|---|
| Intel's UHD 630, by Burrow's driver, Firefox without a window | 164 | 52 |
| virtio-gpu, whose host drew with its processor | 177 | 55 |
| the processor, in Burrow | 41 to 44 | 16 to 24 |

**What a card does not help:** scrolling a page went at 41 a second with the card and 50 to 54 without, and a video call is no lighter (four CPUs 87 to 95 % busy without it and 89 to 96 % with it, and 19 pictures a second sent instead of 25). Firefox codes and decodes video with the processor, and through a virtual card each picture of it is then copied once more. Burrow has no driver for the chip's video part.

## Games and emulators

SDL's programs ask for OpenGL when they want it, and get the card in X: DOSBox with `--set output=opengl`, `sdltest` with `SDLTEST_GL=1`, `glxgears`. Chocolate Doom, Tyrian, ScummVM, Amiberry and 86Box draw their small pictures themselves, 35 to 70 a second, and have no need of more. What the card could do with one of them: Doom's own demo in a window of 1920x1200, `force_software_renderer 0` and OpenGL, makes 1384 pictures a second on the UHD 630 and 103 on the processor (`make real-demo-smoke`). On the console, without X, SDL has no OpenGL. [GAMES.md](GAMES.md) has the rest.

## When something is wrong

- **The picture is wrong, or a program stops with a graphics error.** Run it with `LIBGL_ALWAYS_SOFTWARE=1` (`GBM_ALWAYS_SOFTWARE=1` without X). If that is right, it is the card's driver, and `/var/log/boot.log` has what it said. Work that takes longer than five seconds is stopped, and only the program it belongs to loses its context.
- **X is wrong as a whole.** `X_DRIVER=fbdev startx` uses the firmware's framebuffer.
- **The PC does not get that far.** Build the image with the words `off=i915` (no driver) or `off=i915.screen` (it draws, the screen stays the firmware's); `man kargs`.

On Haswell all programs share one address space on the chip, so give the group `render` only to people who may see each other's pictures ([REAL_HARDWARE.md](REAL_HARDWARE.md)).

## Not here

AMD's and NVIDIA's chips, Intel's eleventh generation and later, Vulkan, video decoded by the chip, and setting a monitor's mode on Intel's chips: the firmware's is kept.
