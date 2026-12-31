# W60 Chat and calls  (M60)  — status: done (2026-12-31)

Goal: the web programs people work in (Slack, Teams, Zoom, Meet) run in Firefox on Burrow: first the messages, then the sound, then a call with a microphone, a headset and a webcam. Several programs can be heard at once, and a chat program can have a window of its own.

Why now (the owner, 2026-12-31): Firefox has run since W52 but was only shown pages. A chat program is the page that asks for everything, and three older wishes wait on the same work: sound going in (E58), sound from two programs at once, and a webcam.

Where we start (read 2026-12-31):
- **Firefox** is Alpine's ESR 153 in a rootless container (W52-S06). It was tested on simple pages. Whether WebSockets, service workers, kept storage, notifications and files dropped into a page work is not known.
- **Its sound:** the build carries cubeb's PulseAudio and ALSA backends. Burrow has no PulseAudio, so it falls to ALSA, which `burrow-apk` points at `/dev/dsp` through ALSA's `oss` plugin. Never tried.
- **`/dev/dsp`** has one opener at a time and only plays (`GETCAPS` answers 0). The cards' rings are 32 pages, 0.68 s at 48 kHz: too long a wait in a conversation.
- **USB:** the xHCI driver has control, bulk and interrupt transfers, no isochronous ones, which USB sound and most webcams need.
- **Its camera:** libwebrtc opens `/dev/video0` and speaks V4L2. Burrow has no such device.
- **What the tests can use:** QEMU 10 has `hda-duplex`, whose input its ALSA backend can read from a file, and `usb-audio`, which only plays. It has no webcam. It has `usb-redir`: a USB device spoken for by a program at the other end of a socket. A headset with a microphone and a webcam are therefore written as host programs.

Design:
- **The kernel mixes** (ADR-0022), as FreeBSD's sound does, not a sound server: every open of `/dev/dsp` is a stream with its own rate, format and level, brought to the card's rate and added. OSS programs, ALSA's `oss` plugin and Firefox need no change. The mixer keeps the card's queue short.
- **A card is an `Output` and maybe an `Input`.** AC'97, HD Audio and USB sound differ only below that line. A headset that is plugged in takes over from the built-in card, and gives it back when it is pulled out.
- **Isochronous transfers are one more endpoint type** in `drivers/xhci`, with the frame arithmetic in pure code. The classes (`usb/audio`, `usb/video`) know nothing of the controller.
- **V4L2 as Linux's `uvcvideo` answers it**, for one camera: the formats it has, `mmap`ped buffers, `poll`. The kernel passes MJPEG on and never decodes it.
- **The microphone and the camera are not open to everyone.** Recording needs the `audio` group and the camera a group of its own, `camera` (Linux uses `video`, whose members may read the screen here); in a container the same groups decide.
- **The suite still never reaches the internet.** It has a chat server and a call of its own on the host. The real sites are looked at by hand, only as far as their sign-in pages, and what was seen is written down with its date.

### [x] W60-S01 What a chat program asks of a browser (E71.F01)
- **What:** a small chat server on the host (`tests/smoke/chat-server.py`) whose page uses what Slack's does: a WebSocket kept open and reopened, a service worker, IndexedDB, notifications, emoji, paste, a file sent and fetched. Firefox runs it on Burrow; what fails is mended. Then the sign-in pages of Slack, Teams, Zoom and Meet by hand on a machine with the internet.
- **Proof:** `make chat-smoke`: a message each way between the page and the host, the connection cut and back by itself, a file compared, the messages still there after Firefox starts again. A table in ALPINE.md of what each real site showed.
- **Done:** 2026-12-31. `make chat-smoke` on 4 CPUs and on 1: everything the page asks for works in Firefox as Burrow is, but notifications, which need `dunst` and `libnotify` in the container (both in the mirror now). Slack, Teams, Zoom, Meet and Discord come up on Burrow as far as their sign-in pages (`docs/06-guides/ALPINE.md`).

### [x] W60-S02 Several programs at once (E71.F02)
- **What:** ADR-0022 and `kernel/sound/mix.go`: streams with their own rate and format, resampled, added without wrapping round, with the level `/dev/mixer` sets applied at last. A queue of tens of milliseconds, and silence rather than a stop when one stream runs dry.
- **Proof:** host tests on the arithmetic (two tones in, two tones out, nothing else above a limit); `make sound-smoke` with two programs at once, both tones heard in the recording; Doom, FreeRDP, mpv and 86Box's smokes still pass; the delay measured.
- **Done:** `kernel/sound` (ADR-0022): `stream.go` (one open of `/dev/dsp`), `resample.go` (a 32-tap windowed sinc, exact phases), `mix.go` (a goroutine a card, 10 ms periods at 48 kHz, a limiter, a queue of 40 ms that doubles up to 160 when it ran dry), `dspioctl.go`. `/dev/mixer`'s levels are heard. `make sound-smoke` and `hda-smoke` hear 440 and 660 Hz from two programs at once: both at about 9,000 of 32,767, everything else at about 1. The 18 smokes that make sound, on 4 CPUs and on 1: all passed but `86box-smoke` on one CPU, and that one was the mixer's: 86Box writes its sound as it makes it, and once late it stayed late, 40 gaps in two seconds. A late program is now given a cushion and waited for while the card has sound left: no gap in the same test. What is written is heard after the program's own buffer and 40 ms.

### [x] W60-S03 Firefox is heard (E71.F03)
- **What:** a page's `<audio>`, `<video>` and WebAudio through ALSA to the mixer, beside another program; what cubeb asks of OSS that is missing.
- **Proof:** `make browser-sound-smoke`: tones from a page in QEMU's recording, with another program's tone under them.
- **Done:** 2026-12-31. `burrow-apk` puts ALSA on `/dev/dsp` with a converter in front, and gives a Firefox PulseAudio, started by `burrow-apk run` in the container (BUG-0333, BUG-0336). Nothing was missing from OSS but two things were wrong: what `poll` calls full (BUG-0334), and a cushion longer than the program's buffer (BUG-0335). `make browser-sound-smoke` hears an `<audio>`, WebAudio at 700 Hz beside `tone` at 440, and a clip in VP8 and Opus that the page itself recorded.

### [x] W60-S04 The microphone (E58.F01)
- **What:** `/dev/dsp`'s read side: the AC'97's PCM-in channel and an HD Audio input path found by search (PIT-108), full duplex, `SNDCTL_DSP_GETISPACE`, `SETTRIGGER`, `GETIPTR`, `/dev/mixer`'s recording source and gain; several readers get the same sound. `user/rec.c` records a WAV.
- **Proof:** `make record-smoke`: a tone the host feeds QEMU's input is recorded by `rec` and by Alpine's `arecord` and measured, on both cards, while another tone plays.
- **Done:** 2026-12-31. `kernel/sound/mic.go` (every open its own ear, at its own rate), `dspread.go`; `kernel/drivers/ac97/capture.go`; `kernel/drivers/hda/capture.go` and `inpath.go` (the way in, found by search); `/dev/dsp` is 0662 `root:audio`, so everyone plays and only `audio` listens, and `burrow` is in it. `rec` and `tone` on every root. `make record-smoke` hears the host's 523 Hz through both cards, at 48000 and 16000 Hz, while 440 Hz plays. In the container: `--group-add keep-groups`, which `burrow-oci` now knows.

### [x] W60-S05 A call (E71.F04)
- **What:** WebRTC in Firefox: ICE over UDP, DTLS and SRTP, Opus, the microphone asked for and given. First two ends in one page, then Burrow and a peer on the host, signalled by S01's server.
- **Proof:** `make call-smoke`: a tone into Burrow's microphone is heard at the host's end, and the host's tone in Burrow's recording; the delay and the CPU use written down.
- **Done:** 2026-12-31. A call from Firefox in Alpine to a peer on the host (aiortc), signalled by S01's server. The browser needed one thing of the kernel, a netlink dump asked with half its flag (BUG-0338); one CPU needed another, the P that waiting goroutines kept (BUG-0340), and `getrusage` made cheap (BUG-0341). `make call-smoke`, 21 s of call:

| | 4 CPUs | 1 CPU |
|---|---|---|
| packets lost | 0 of 1053 | 0 of 1054 |
| held back in the jitter buffer | 72 ms | 134 ms |
| round trip | 2 ms | 15 ms |
| samples made up by the browser | none | 0.5 % |

  The microphone's 523 Hz is heard at the far end, and the far end's 700 Hz in the recording of Burrow's card. On four CPUs the call takes about half of what they have.

### [x] W60-S06 USB headsets (E58.F02)
- **What:** isochronous transfers in `drivers/xhci`; the USB audio class, 1.0 and 2.0 (`kernel/usb/audio*.go`): descriptors, rates, playback with the device's clock followed, capture, mute and level; the headset takes over `/dev/dsp` while it is there.
- **Proof:** host tests on real headsets' descriptors; `make headset-smoke`: QEMU's `usb-audio` plays a tone; a headset written for `usb-redir` (`tests/smoke/usbredir/`) plays and records; pulled out in mid-tone, the sound goes on from the built-in card.
- **Done:** 2026-12-31. `kernel/drivers/xhci/iso.go`: isochronous endpoints with groups of packets and an event ring of four pages. `kernel/usb/audio*.go`: descriptors of class 1.0 and 2.0, the best setting and rate chosen, mutes opened and levels set, the device's clock followed by its feedback endpoint, silence sent when nothing plays, the endpoint closed after two seconds of that. `kernel/sound/desk.go`: what is plugged in takes over from the built-in card and gives back. Host tests on four real devices' descriptors (published `lsusb -v`, `scripts/lsusb2desc.py`), one of which found BUG-0342 by fuzzing. `make headset-smoke` on 4 CPUs and on 1: QEMU's `usb-audio` pulled out in mid-tone, the rest from the AC'97; a Razer headset's descriptors at full speed, playing 440 Hz while it records 523; a Khadas Tone2's at high speed with a clock 0.2 % fast, given 48.09 frames a millisecond and no gap. No real headset has been tried yet.

### [x] W60-S07 Webcams (E58.F03)
- **What:** the USB video class (`kernel/usb/video*.go`): probe and commit, frames put together from isochronous and bulk packets, MJPEG and YUYV; V4L2's `/dev/video0` (`kernel/v4l2`).
- **Proof:** `make webcam-smoke` with a webcam written for `usb-redir` that sends a known picture: `v4l2-ctl` lists it, `ffmpeg` grabs a frame that is compared, mpv shows it; pulled out while running, the program gets an error and the kernel goes on.
- **Done:** the video class is `kernel/usb/video*.go`: `videodesc.go` reads a camera's formats, sizes, rates and controls, `videoctl.go` agrees on one with it (probe and commit) and sets brightness and the like, `videoframe.go` puts pictures together from payloads and drops one that lost a packet, `videobulk.go` is the bulk kind. `kernel/v4l2` answers for `/dev/video0` to `video7` as Linux's uvcvideo does, with buffers a program maps (`kernel/proc/devbuffer.go`), controls and their events, priorities and `/sys/class/video4linux`. Cameras belong to a group of their own, `camera`, since `video`'s may read the screen. `/bin/cam` lists one and takes pictures; `man cam`, `man 4 video`. In the container `/dev/video0` is there whenever a camera is plugged in.
  `make webcam-smoke`: a Logitech C920 by its real descriptors (isochronous, 30 pictures a second, none lost, each compared by its sum) and a bulk camera, both programs over `usb-redir`, pulled out while running. `make camera-programs-smoke`: `v4l2-ctl`, ffmpeg's picture is the camera's byte for byte, mpv, and `v4l2-compliance` passes all 59 of its tests. Both on one CPU and on four.

### [x] W60-S08 A video call, and a screen shown (E71.F05)
- **What:** the camera in Firefox, a video call, and a window or the screen shown to the other end (X11 capture through MIT-SHM and XDamage).
- **Proof:** `make video-call-smoke`: the host's end sees the test picture and then a coloured window from Burrow's desktop; frames a second and CPU use on four CPUs and on one.
- **Done:** it needed nothing new of the kernel: Firefox takes `/dev/video0`, codes VP8 on the CPU, and catches the screen or a window through X11. `make video-call-smoke`: the host's peer (`tests/smoke/call_peer.py`, `call_eyes.py`) sees the camera's bars, then the whole screen, then xhello's window alone, each chosen in Firefox's own dialog, and hears the webcam's microphone, which is preferred to the built-in card's.
  640x480 both ways, on the test box: four CPUs send 24 pictures a second and get 30, nothing lost, 90 % busy; two send 23 and get 30, 100 % busy; one sends 3 and gets 5, which is no call. The screen goes at 4 to 13 pictures a second, a window at 17 to 21. So the job boots four CPUs and is left out on one (`tests/parallel.py`); sound alone is fine there (`call-smoke`).

### [x] W60-S09 A window of its own (E71.F06)
- **What:** `burrow-apk webapp NAME URL`: a launcher for dwm and dmenu that opens the page in a Firefox profile of its own, without tabs and address bar, with its own window class, keeping its sign-in; notifications shown on the desktop. `burrow-apk` passes the microphone and camera on, also when they are plugged in later.
- **Proof:** the chat page as a program of its own in S10's demo; the profile kept; a manual page.
- **Done:** `burrow-apk webapp NAME URL` (`user/pod/burrow-apk`) writes a launcher into `~/.local/bin`, which is in a user's `PATH` now, so dmenu lists it. The page has a Firefox profile of its own, whose style hides the tabs while there is one and the address bar until Ctrl+L, and the name as its window class. Firefox's small pictures for the new tab's page are off: they loaded the page a second time, unseen and signed out.
  `make webapp-smoke`: the chat page is made a program, started from dmenu, written in, closed and started again with its messages; an address that is none is refused; the page is loaded as often as it was started. On one CPU and on four.

### [x] W60-S10 M60
- **What:** the demo, `docs/06-guides/CALLS.md`, manual pages for the new devices and settings, ARCHITECTURE.md §7.45, the gallery, the full suite, the wave's docs.
- **Done:** 2026-12-31. `make calls-demo-smoke` boots four CPUs (two are enough, one is not). The caller hears the headset's microphone and then the webcam's, which is the next best once the headset is out. `docs/06-guides/CALLS.md`, ARCHITECTURE.md §7.45, the gallery. The full suite: 286 of 292 jobs in 270 minutes; the other six were the tests' own and pass since (DEVLOG).

Exit: **M60 demo — a working morning.** `make calls-demo-smoke`: the chat page is started from dmenu as its own window; a message comes in and is answered; music plays from another program; a call comes, taken on the USB headset with the webcam on; the screen is shown; the headset is pulled out and the call goes on from the built-in card; the call ends and the music is still there.

Not in this wave:
- **Signing in to the real services.** It takes the owner's accounts, so it is a check by hand for the owner, listed in HANDOFF.md.
- **Chromium.** Only if S05 or S08 shows that a service refuses Firefox; then it gets its own slice or wave.
- **Bluetooth headsets** (E59), a graphics driver (E41), hardware video coding, and the desktop programs of Slack, Teams and Zoom, which are built for glibc.

Risks:
- **The mixer is in every sound's path (S02).** BUG-0284 (86Box breaks up on one CPU) shows how little slack there is; a shorter queue makes it tighter. The queue's length is measured, not guessed, and grows when it runs dry.
- **Software video is heavy.** One 640x480 call codes and decodes on the CPU with no graphics card. S08 gives numbers and says plainly what size works.
- **Isochronous transfers are new and only emulated here (S06, S07).** Real headsets and webcams are a check by hand on the owner's machines.
- **Firefox's sandbox** may refuse sound or the camera inside a rootless container; W52 found the same kind of thing three times.
- **A site may turn Firefox away** or change after it was looked at. The suite tests what they are built on, never the sites.
