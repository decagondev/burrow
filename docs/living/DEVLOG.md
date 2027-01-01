# DEVLOG

Newest entries at the top. One entry per working session, plus a summary per wave. Write what you did, what surprised you, and what you would tell your past self. Link BUG and ADR ids.

Template:
```text
## YYYY-MM-DD — W?-S?? short title
Did:       ...
Surprise:  ...
Learned:   ...
Next:      ...
Links:     BUG-xxxx, ADR-xxxx
```

---

## 2027-01-01 — W61-S11: M61, the PC's own hardware
Did:       `make real-demo-smoke` (Doom and WebGL on a real Intel chip while a note plays on real speakers and a real microphone hears it) and `make graphics-demo-smoke`, the same in windows on virtio-gpu. `realhw.sh` lends two devices at once.
Surprise:  the sound was gone. A fix of four slices ago had made short sleeps short, and the sound driver had lived on their being long.
Learned:   a test that only runs when asked is forgotten: `real-sound-smoke` had been red since S07. And a fake that waits where the real thing does not hides exactly this kind of bug.
Next:      the owner's second sitting at the E73.
Links:     BUG-0349, BUG-0350, PIT-237, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S10: Firefox draws with the card
Did:       the cards in `burrow-apk`'s containers; WebGL in Firefox through virtio-gpu (`make browser-gl-smoke`) and through the real Intel chip (`real-browser-smoke`), four times as fast as the processor. A guide, GRAPHICS.md.
Surprise:  the card does nothing for scrolling or for a video call. And the call's test, run nine times to measure that, failed once: its keys waited seconds, not for what the dialog showed.
Learned:   a page that reads its picture back proves who drew it; a renderer's name does not. Measure what one hopes for as well as what one knows, and write down the noes.
Next:      W61-S11, M61.
Links:     BUG-0348, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S09: the screen on Intel, on paper
Did:       `drivers/i915/display`: the firmware's mode taken over, pages flipped at the screen's beat, the monitor read, its sound. `/dev/dsp1` is the monitor. kargs `off=`.
Surprise:  how little is left of a display driver once the firmware's mode is kept: eight registers for a picture. The sound took more: the order two drivers start in, and a codec that is not on the bus until the graphics chip wakes it.
Learned:   the screen is the one reader of memory that does not look into the processor's caches; everything written for the bus so far could forget that. And a screen needs no interrupt to keep time: its line counter and one measurement say when the next picture begins.
Next:      W61-S10, programs on the GPU.
Links:     PIT-236, ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S08: the E73's chip, on paper
Did:       Haswell in `drivers/i915`, behind the same interface as Gen9: ring, contexts, page tables, relocations, a checker for programs' commands. Not run on the chip: that is the owner's second sitting.
Surprise:  Mesa's own crocus can be run against the driver's answers on a PC with no Haswell. Its build has a stand-in for the kernel (drm-shim); it took the answers, called itself an HD Graphics 4600 and drew into nothing, and what it sent is now a test.
Learned:   without the chip, three things stand in for it: Linux's source for the order of things, a fake that refuses what the chip would hang on, and the real program's own requests. Breaking the driver on purpose, one rule at a time, showed which rules the fake really keeps.
Next:      W61-S09, the screen.
Links:     PIT-235, ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S07: Mesa on the Intel chip
Did:       the `i915` requests for Mesa's iris: memory, contexts, work, waits, the clock, sleep. `make gl-cts` and `make gl-tests`; `real-gpu-smoke` draws now.
Surprise:  the picture was right at once and slow: 500 a second whatever its size. Not the chip, not its clock: Go's 3 µs naps lasted a clock tick, and on one CPU the thread that waits for requests kept Go's only processor.
Learned:   a rate that does not change with the size of the work is a wait, not work. Measure the same program under Linux on the same chip first: it says at once which side is slow. And 62,961 tests with the other system's answers beside them settle more than any number of pictures looked at.
Next:      W61-S08, the E73's chip.
Links:     BUG-0346, BUG-0347, ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S06: the Intel chip answers
Did:       `drivers/i915` for Gen9: wake, address tables, contexts, two engines, interrupts, resets. `make real-gpu-smoke` on a real UHD 630.
Surprise:  both engines ran their first context on the first start; only the interrupts were missing (each engine has a mask of its own). Then I left the page tables' unused entries empty, to see the chip fault. It did not: it read and wrote at that number as a physical address, and only the PC's IOMMU stood in the way.
Learned:   write the fake chip first, as strict as the real one. And try what the documents call an error on the real chip before relying on it: here the safe design was the one Linux has for another reason.
Next:      W61-S07, Mesa's iris.
Links:     PIT-234, ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S05: X on DRM
Did:       Xorg with GLX, DRI3, Present and glamor on `/dev/dri`; one Mesa in place of two; `xrandr` changes the screen under running programs. `make x11-gl-smoke`.
Surprise:  X drew with the card on its first start. The fault was on the card that cannot draw: a window's border kept its old colour, every time, and everything else was right.
Learned:   a pixel check of something nobody looks at, a border one pixel wide, found a race in who tells the kernel when. My first guess was the test's own camera (VNC); changing it cost one run and ruled it out. And link a server against names, not against a library whose own needs come along.
Next:      W61-S06, the Intel chip answers.
Links:     ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S04: Mesa on a GPU
Did:       virtio-gpu's 3D half; Mesa with EGL, GBM and the drivers for virtio, Intel and the CPU in one library. `make gl-smoke`.
Surprise:  the first program to run drew through the test box's Intel chip, by way of QEMU. Nothing in the kernel had to change after its host tests passed.
Learned:   QEMU's `screendump` cannot read a screen that is a texture, and says so only on its monitor. Its VNC server can (`tests/smoke/vnc.py`). And `LIBGL_ALWAYS_SOFTWARE` does not count for GBM: that is `GBM_ALWAYS_SOFTWARE`.
Next:      W61-S05, X on DRM.
Links:     ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S03: /dev/dri
Did:       `kernel/drm`, Linux's graphics interface with the firmware's framebuffer and QEMU's virtio card behind it. `make drm-smoke`; libdrm's `modetest` runs as it is.
Surprise:  it showed its pictures on the first boot. The one fault was seen only because the smoke looks at the screen right after each program: a flash of black before the console was back.
Learned:   write every old request as an atomic change. There is then one way to the screen, and one place for its rules. And read a job's log before believing its PASS: a run that refused its arguments left last week's logs to be read.
Next:      W61-S04, Mesa on a GPU.
Links:     ADR-0023, WAVE-61-bare-metal.md

## 2027-01-01 — W61-S02: a bench of real hardware
Did:       `scripts/realhw.sh` lends a PC's own sound card to QEMU and takes it back; `make real-sound-smoke`. Burrow played on a real laptop's speaker, and recorded it with the laptop's microphone.
Surprise:  it worked the first time. The published codec dumps had already shown the driver this codec.
Learned:   the device in the log is never alone: its group held the PC's firmware flash. Take Linux's hands off it, and never give it to the guest.
Next:      W61-S03, `/dev/dri`.
Links:     WAVE-61-bare-metal.md, docs/05-testing/REAL_HARDWARE_BENCH.md

## 2027-01-01 — W61-S01: every sound card in the machine
Did:       every HD Audio controller and codec is tried; headphones silence the speakers; a plugged microphone is taken; the hardware report has each codec node by node. The test box was restarted with VT-d on, for S02.
Surprise:  the E73's silence was in W36's notes all along: its first controller is the monitor cable's, and the driver stopped at the first. An empty controller in front of QEMU's good one gives the same line.
Learned:   116 codecs of real PCs are published as text. Running the search over them took seconds and found a laptop whose firmware calls its speakers empty sockets, which would have been silent.
Next:      W61-S02, the box's own codec; the owner's first sitting at the E73.
Links:     BUG-0345, PIT-108, WAVE-61-bare-metal.md

## 2026-12-31 — W60-S10: M60, chat and calls
Did:       `make calls-demo-smoke`: a chat page started from dmenu, a message, music, a call on a USB headset with the webcam on, the screen shown, the headset pulled out in mid-call. The guide to calls, the wave's docs.
Surprise:  the music was never there. `tone 440 600000` counted its samples in an `int`, so ten minutes were none, and it said `ok`. Only a check that follows the sound through the whole story heard that.
Suite:     `make ACCEL=kvm FULL=1 test-par` on the test machine: 286 of 292 jobs in 270 min, `86box-smoke` on one CPU among them. Six failed for the tests' own reasons and pass since: the initrd has two more files than `boot_to_go.txt` counted (`go-smoke`, `self-build-smoke`), Firefox sometimes offers the last session's tabs in a bar of its own (`webapp-smoke`; off in a web app now), and `sessiontest` took one job for another (BUG-0344).
Not done:  real headsets, real webcams, and the services behind their sign-in: by hand, the owner's (HANDOFF.md).
Next:      the owner chooses.
Links:     BUG-0344, ADR-0022, WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S09: a page as a program
Did:       `burrow-apk webapp`. `make webapp-smoke`.
Surprise:  a job that failed once on one CPU showed a third visit to the page in the server's log, with nothing kept. Firefox was taking its picture for the new tab's page.
Learned:   read the other end's log even when the run passes: the four-CPU run had the same visit and nobody had looked.
Next:      W60-S10, the demo.
Links:     WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S08: a video call
Did:       the camera, the screen and one window in a call from Firefox. `make video-call-smoke`.
Surprise:  the far end heard silence, and it was right to: a C920 has a microphone, Burrow prefers it, and the one of software said nothing. Two hours of looking for a sound bug that was in the test.
Learned:   a dialog grows when its picture arrives, so a click aimed at a button misses. Its own key (Alt+A) does not. And a stage that never comes must say FAIL, not leave the smoke waiting twenty minutes.
Next:      W60-S09, a page as a program.
Links:     WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S07: webcams
Did:       the USB video class and V4L2: `/dev/video0`, `/bin/cam`, `make webcam-smoke` and `camera-programs-smoke`.
Surprise:  `v4l2-compliance` read the kernel better than its writer. It wanted a heading above the controls, events when another program moves a slider, and a refusal for each kind of request a camera has not.
Learned:   Linux's own conformance program is the cheapest reviewer there is, where one exists. Run it on the first day, not the last.
Next:      W60-S08, a video call.
Links:     ADR-0014, WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S06: USB headsets
Did:       isochronous transfers, the USB audio class, and a sound desk that hands `/dev/dsp` from card to card. `make headset-smoke`.
Surprise:  QEMU speaks for a device over a socket (`usb-redir`), so a headset can be a Python program with a real one's descriptors. It wants three of the protocol's options before it lets one on an xHCI, and says only that some are missing.
Learned:   people publish `lsusb -v` of nearly everything. Four of those dumps tested more of the parser than any device here could.
Next:      W60-S07, webcams, the same way.
Links:     BUG-0342, ADR-0014, ADR-0022, WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S05: a call
Did:       WebRTC in Firefox to a peer on the host, sound both ways. `make call-smoke`.
Surprise:  Firefox had no address of its own to offer: it asks for a netlink dump with one bit of a flag that is two (BUG-0338).
Learned:   on one CPU the call was a better test of the scheduler than any we had (BUG-0340).
Next:      W60-S06, USB headsets.
Links:     BUG-0338, BUG-0340, BUG-0341, WAVE-60-chat-and-calls.md

## 2026-12-31 — BUG-0340: the P a waiting goroutine kept
Did:       `kernel/handoff`, used by interrupt waits, blocking nucleus calls and the dispatcher; `getrusage` without the walk over every page (BUG-0341).
Surprise:  the one-CPU sound stalls were neither the nucleus nor the load. They were `sysmon`'s 10 ms look, and only a profile of the stalls alone showed it.
Learned:   a number seen once is not a baseline. `syslat` says 4 us or 17 us for the same kernel, so "the fix costs 13 us" was wrong until each version had run 24 times.
Next:      W60-S05's commit, then S06.
Links:     BUG-0062, BUG-0340, BUG-0341

## 2026-12-31 — W60-S03: Firefox is heard
Did:       sound in a page, through PulseAudio in the container; ALSA for the others. `make browser-sound-smoke`.
Surprise:  silence had three causes on top of each other: a package not installed, a format nobody converted, and a `poll` that counted what the mixer had and not what was heard.
Learned:   WebAudio's clock is a good witness. It ran at 0.89 of the time on one CPU, which I took for a slow start; it was the mixer's cushion (BUG-0335).
Next:      W60-S05, a call.
Links:     BUG-0333, BUG-0334, BUG-0335, BUG-0336, WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S04: the microphone
Did:       `/dev/dsp` records, on AC'97 and HD Audio, while it plays; `rec`; the `audio` group, kept into the container.
Surprise:  the container lost the group in two places, `burrow-oci-enter` and Go's own `Credential`, which clears the groups unless told not to.
Learned:   PulseAudio does not read until `poll` says there is something, and on Linux it is the `poll` that starts the recording (BUG-0337). A pointer that goes round looks the same after a whole round (BUG-0339).
Next:      W60-S03's end, Firefox heard.
Links:     ADR-0022, BUG-0337, BUG-0339, WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S02: several programs at once
Did:       every open of `/dev/dsp` is a stream of its own, mixed in the kernel (ADR-0022). `EBUSY` is gone.
Surprise:  `86box-smoke` failed on one CPU, as BUG-0284 has it do now and then. It looked like the old bug and was a new one: the old single queue of 650 ms had hidden that a program which is late once stays late.
Learned:   a known flaky test is where a new fault hides best. Look at what it recorded before calling it by its old name.
Next:      W60-S03, Firefox heard.
Links:     ADR-0022, BUG-0284, WAVE-60-chat-and-calls.md

## 2026-12-31 — W60-S01: what a chat program asks of a browser
Did:       a chat server and page of our own (`tests/smoke/chat-server.py`, `tests/smoke/chat/`), run by Firefox in `make chat-smoke`; the sign-in pages of Slack, Teams, Zoom, Meet and Discord looked at by hand.
Surprise:  nothing in Burrow had to change. A notification needs somebody on the desktop to draw it: `dunst`.
Learned:   Firefox loads a page a second time, unseen and with storage of its own, to make its thumbnail; a server that counts its visitors counts that one too.
Next:      W60-S02, several programs at once.
Links:     WAVE-60-chat-and-calls.md, ALPINE.md

## 2026-12-31 — W59-S05: M59, close the lid
Did:       `make loose-ends-demo-smoke`: a root's own address, an ssh connection cut, and only the job under `nohup` is left. The wave's docs.
Surprise:  busybox had no `nohup`. Nobody had missed it: until S02 every job outlived its session.
Also:      `bash-smoke` lost five keys once, typed before the shell was up (BUG-0331, the test's own).
Suite:     `make ACCEL=kvm FULL=1 test-par` on the test machine: 272 of 274 jobs in 260 min. `86box-smoke` on one CPU (BUG-0284) passed when run again; `python-smoke` on 4 (BUG-0332) passed eight times after, and a step that gives up now keeps its screen.
Next:      the owner chooses.
Links:     BUG-0331, BUG-0332, BUG-0284, WAVE-59-loose-ends.md

## 2026-12-30 — W59-S04: small answers
Did:       three of BUG-0329's: root's `SCM_CREDENTIALS`, `bind` with `AF_UNSPEC`, the thread number of `SECCOMP_FILTER_FLAG_TSYNC`.
Learned:   A message that names nobody carries the sender's real ids, `SO_PEERCRED` the effective ones. Burrow had the effective ones in both.
Next:      W59-S05, M59.
Links:     BUG-0329, WAVE-59-loose-ends.md

## 2026-12-30 — W59-S03: the address on the disk
Did:       the root's `/etc/net.conf` is read when the root is mounted, and a fixed address has its name servers (BUG-0314). `make netconf-smoke`.
Learned:   Every root made until now has a copy of the initrd's file, with QEMU's address in it. Reading it as it stands would have taken the network from every image made for DHCP; one that says the same as the initrd's says nothing.
Next:      W59-S04, small answers.
Links:     BUG-0314, WAVE-59-loose-ends.md

## 2026-12-30 — W59-S02: a terminal knows its session
Did:       `TIOCSCTTY` with its rules, a terminal by opening it, `SIGHUP` at the leader's end and when the other end closes, `SIGHUP` and `SIGCONT` for a stopped group left alone (BUG-0328).
Surprise:  `user/sessiontest` hung at first, on Linux too: its jobs held the pipe whose end the leader waited for.
Learned:   One place that lets go of a terminal, with three ways into it, is easier to hold against Linux than a signal here and there.
Next:      W59-S03, the address on the disk.
Links:     BUG-0328, WAVE-59-loose-ends.md

## 2026-12-30 — W59-S01: a wait nobody meant to end
Did:       a call woken for a signal that another thread took runs again (BUG-0283).
Learned:   "No signal left" and "never woken" both answered `EINTR`. Only the first may start over: a seccomp filter's `EINTR` would have gone round for ever.
Next:      W59-S02, sessions and their terminal.
Links:     BUG-0283, WAVE-59-loose-ends.md

## 2026-12-30 — W58-S08: M58, ask Burrow
Did:       `make man-demo-smoke`: `apropos`, `man 2 pledge` in st, its example cut out of the page, built with Burrow's gcc and killed where the page says. The guide MANUAL.md and the wave's docs.
Surprise:  `remote-smoke` stopped answering, once. Fourteen runs beside other jobs brought it back, with a dump: a deadlock over a socket option that could stop every connection, there since W45 (BUG-0316).
Also:      the other 130 pages of section 2 had their second reader: 82 needed a correction, and eleven groups of bugs in the kernel are fixed (BUG-0317 to BUG-0327). `rt_sigqueueinfo` and `rt_tgsigqueueinfo` are new.
Surprise:  `futex(FUTEX_REQUEUE)` with a count of -1 stopped the machine, and any program could do it. Twenty waves of ports had never tried.
Learned:   A page that says when a call fails is a list of tests nobody has written yet.
           The parallel suite kills a job that hangs before the job writes its own dump. Run it alone with a short limit to get one.
Suite:     `make ACCEL=kvm FULL=1 test-par` on the test machine: 268 of 270 jobs in 260 min. The two others were the tests' own faults (`go-kernel-tests`: a test that did not give init the time to wait; `java-demo-smoke`: BUG-0330), and passed with those fixed.
Next:      the owner chooses.
Links:     BUG-0315, BUG-0316, BUG-0317, BUG-0318, BUG-0319, BUG-0320, BUG-0321, BUG-0322, BUG-0323, BUG-0324, BUG-0325, BUG-0326, BUG-0327, BUG-0328, BUG-0329, BUG-0330, WAVE-58-manual.md

## 2026-12-30 — W58-S07: the programs' pages
Did:       1,069 pages of other people's, on the disk of the program each belongs to; `make man-pages`, and a root disk that refuses a program without a page.
Surprise:  `mandoc` was linked dynamically, since its `STATIC` setting is for one of its programs only; it worked because the root has musl's loader.
Learned:   The licences differ more than the pages do. Those of gcc, binutils and gdb are left word for word as they are.
Next:      W58-S08, M58.
Links:     WAVE-58-manual.md

## 2026-12-30 — W58-S06: Burrow's own pieces
Did:       34 pages for devices, files, overviews and programs; `make man-lint` finds in the source what no page mentions.
Surprise:  the kernel reads `/etc/net.conf` before there is a disk, so changing it on the disk never did anything (BUG-0314). A jail had the machine's whole `/dev` (BUG-0311).
Learned:   A guide ages without anybody noticing. Half the mistakes in the new pages were true once and came from one.
Next:      W58-S07, the programs' own pages.
Links:     BUG-0309, BUG-0310, BUG-0311, BUG-0312, BUG-0313, BUG-0314, WAVE-58-manual.md

## 2026-12-30 — W58-S05: sockets, containers and safety
Did:       the last 19 pages; the list of calls without a page is gone. Examples are compiled by `make man-lint`, and Burrow's own headers are in gcc's and tcc's sysroots.
Surprise:  a second reader, given twenty pages and the code, found something in twelve, and six bugs in the kernel: `clone` ignored what glibc's `fork` asks for, Landlock let abstract datagrams out, `copy_file_range` could chase its own tail.
Learned:   The writer of a page reads the code for what it does; a reader with the page in hand sees what it does not do. The other 131 pages have not had that reader yet.
Next:      W58-S06, Burrow's own pieces.
Links:     BUG-0303, BUG-0304, BUG-0305, BUG-0306, BUG-0307, BUG-0308, WAVE-58-manual.md

## 2026-12-30 — W58-S04: processes, memory, signals and time
Did:       73 pages, from the handlers. 26 calls are left, for S05.
Surprise:  Four more answers that were not Linux's. `shmat` at an address threw away what was mapped there, and no program had complained.
Learned:   Writing down when a call fails is a review of it: each error in a page has to be found in the code, and the ones that are missing show.
Next:      W58-S05, sockets, containers and safety.
Links:     BUG-0299, BUG-0300, BUG-0301, BUG-0302, WAVE-58-manual.md

## 2026-12-30 — W58-S03: files
Did:       57 pages of section 2: opening, reading, names, links, attributes, mounts, waiting for descriptors.
Surprise:  `pipe2(O_DIRECT)` gave a plain pipe, and four other calls also went on past flags they do not know (BUG-0298).
Learned:   "Flags it takes" is only half of a page; the code must refuse the others.
Next:      W58-S04.
Links:     BUG-0298, WAVE-58-manual.md

## 2026-12-30 — W58-S02: the check and the skeletons
Did:       `make man-lint` and `TestManualHasEveryCall`: each of the kernel's calls has a page, each page a call, and "Linux" stands only where it should. `scripts/man-skeleton.py` starts a page.
Surprise:  The planned script that reads the tables out of Go's source was not needed: a Go test has the tables themselves.
Learned:   Put a check where the truth is.
Next:      W58-S03, the pages about files.
Links:     WAVE-58-manual.md

## 2026-12-30 — W58-S01: `man`
Did:       mandoc and less on every ext2 and ext4 root, the first two pages of Burrow's own (`burrow(7)`, `pledge(2)`), `make man-smoke`. mandoc pledges itself, as on OpenBSD.
Surprise:  `man burrow | grep` was killed by its own pledge: `stdio` did not cover the question musl's `printf` asks the terminal at the first write (BUG-0297). The example in the page for `pledge` would have died there too.
Learned:   Write the manual and run its examples; both find what the tests take for granted.
Next:      W58-S02, the check and the skeletons.
Links:     BUG-0297, WAVE-58-manual.md

## 2026-12-30 — W57-S08: M57, a Linux disk and a pulled plug
Did:       `make ext4-demo-smoke`: Burrow builds Lua on an ext4 root, loses its power twice, Linux replays its journal, runs that Lua, adds files and is cut off as well, and Burrow reads them. ARCHITECTURE.md §7.42, a guide for a PC's own Linux disk, the wave's docs.
Surprise:  the full suite's three failures had nothing to do with ext4. One package of 318 was refused by a mirror that was up: a program opening 24,000 connections met it again one to three times, and a capture showed a local port used again within milliseconds (BUG-0296). The power-cut test took a step done twice for a lost line (BUG-0294).
Learned:   A failure seen once in 318 can be had at will: do the same thing 24,000 times.
Next:      W58, Burrow's manual (E47).
Links:     ADR-0021, WAVE-57-ext4.md, BUG-0294, BUG-0295, BUG-0296

## 2026-12-29 — W57-S07: Burrow on ext4
Did:       `ROOT_FS=ext4` makes ext4 roots and homes, `make ext4-root-smoke` runs four smokes on them, `fs-bench` sets ext2 and ext4 side by side. `make run-unix` and the USB sticks make ext4 roots from now on.
Surprise:  small files cost the same on both, since both work in memory between syncs; only `fsync` pays, twice as much. `bash-bench` failed on ext2 too: its budgets were ratios to a slower host. W47's kernel, built and run on the same machine, was no faster than today's.
Learned:   A budget that is a ratio to the host judges the host too; keep the old kernel's numbers to compare with.
Next:      W57-S08, M57.
Links:     ADR-0021, WAVE-57-ext4.md

## 2026-12-29 — W57-S06: orphans, `fsync` and real power cuts
Did:       files removed while open stand in Linux's list of orphans; `fsync` commits its own volume alone; a failed commit stops the volume for good; `make powercut-smoke` pulls the plug 12 times on disks that lose what was not flushed.
Surprise:  the smoke passed at once and was worth little: 30 cuts at random moments missed a kernel that broke the journal's first rule. When the disk itself picked the moment, the right kernel failed too, because the script believed `sync`, which cannot say that it failed.
Learned:   Cut where the writes are, not where the clock is.
Next:      W57-S07, Burrow on ext4.
Links:     ADR-0021, WAVE-57-ext4.md

## 2026-12-29 — W57-S05: our journal
Did:       metadata waits in one transaction between syncs and goes through Linux's journal: `fs/jbd2/write.go`, `fs/ext2/txn.go`. A test disk loses any part of what was not flushed; every cut leaves the last sync or the one under way.
Surprise:  it passed at the second run, so the journal was broken on purpose in eight ways to see the test fail. Seven did at once; the eighth, a cut just after a full log starts anew, took 32 long runs to fail once. CI found more than the box: large directories on 4 KiB volumes could not be read (BUG-0293).
Learned:   A crash test that passes at once has proved nothing until it has failed.
Next:      W57-S06, orphans, `fsync` and real power cuts.
Links:     ADR-0021, WAVE-57-ext4.md, BUG-0293

## 2026-12-29 — W57-S04: extents, written
Did:       ordinary ext4 volumes are written: extents added, joined, split and cut, Linux's orphan file worked off. `lsext churn` changes a volume through the kernel's writer, for Linux's driver to read and change in turn.
Surprise:  a new directory lost its first block: with block pointers there had been nothing to flush. Reading the old code for the new found a lost block on full volumes that ext2 had had all along (BUG-0292).
Learned:   See a regression test fail before believing it: BUG-0292's first two versions passed without the fix.
Next:      W57-S05, our own journal.
Links:     ADR-0021, WAVE-57-ext4.md, BUG-0292

## 2026-12-29 — W57-S03: checksums and descriptors, written
Did:       every checksum of ext4's metadata kept as it changes, groups set up at their first use, descriptors written one block at a time. ext2's own writing tests run on seven kinds of ext4 volume without extents.
Surprise:  `mke2fs` makes no 64-bit volume without extents, so those wait for S04. Nothing stopped a file's count of names from wrapping at 65,536; it stops at 65,000 now.
Learned:   Write each kind of metadata in one place, and its checksum cannot be forgotten.
Next:      W57-S04, extents written.
Links:     ADR-0021, WAVE-57-ext4.md

## 2026-12-29 — W57-S02: read a journal
Did:       `kernel/fs/jbd2` reads what a crash left in Linux's journal; ext2's package lays it over the disk in memory, or replays it on an ext3 volume and frees its orphans. `ext4-interop` stops Linux's driver 48 times in the middle of its work.
Surprise:  debugfs can write journals: revoked blocks, escaped ones, a transaction without its commit. Eight formats agreed with e2fsck's replay at the first run, and so did the 48 cuts.
Learned:   Give the next journal entry a number the old log cannot hold: the unfinished transaction at its end already has the next one.
Next:      W57-S03, checksums and descriptors written.
Links:     ADR-0021, WAVE-57-ext4.md

## 2026-12-29 — W57-S01: read ext4
Did:       ext3 and ext4 in `fs/ext2`: extents, 64-byte descriptors, `flex_bg`, `meta_bg`, checksums checked as metadata is read, dates to 2446. ext4 features keep a volume read only; what cannot be read is refused by name. `lsext` on the host, `make ext4-interop`, `make ext4-smoke`.
Surprise:  41,375 names on four volumes Linux had filled were right at the first run. The smoke found an older mistake: a read-only disk said "Permission denied" (BUG-0291).
           The first regression run failed all 36 jobs in seconds: the new files had not reached the test box, because `git add` ran while they were being copied.
Learned:   One thing at a time with the working tree: a copy lists its files first.
Suite:     unit tests, and the 18 smokes that touch disks, processes or programs from a data disk, on 4 CPUs and on 1.
Next:      W57-S02, reading a journal.
Links:     ADR-0021, WAVE-57-ext4.md, BUG-0291

## 2026-12-29 — W56-S09: M56, and the end of the wave
Did:       `make everyday-demo-smoke`, the whole wave in one session: a letter with an emoji on a German keyboard, an exFAT stick, a printer, and RDP through a WireGuard tunnel; the docs, the gallery and the site's front page.
Surprise:  Writing down what the demo's user would type found what five slices of tests had not: nobody but root could write to a stick (BUG-0289). Every exFAT test had been root.
           The first run hung for ten minutes: the host switched its printer off the moment it had the page, before cupsd heard that the job was done.
Learned:   Run a demo as the person it is for.
Suite:     `make ACCEL=kvm FULL=1 test-par`: 258 jobs, 1 failed (224.8 min). `86box-smoke` (1): its tone, BUG-0284; it passed alone twice after. `make usb-all-smoke`, which the suite leaves out, passed too.
Next:      nothing is planned; BACKLOG.md has what is left. For the user to try: Windows' Remote Desktop into Burrow, and a real printer (REAL_HARDWARE.md).
Links:     WAVE-56-everyday-pieces.md, ARCHITECTURE.md §7.41, BUG-0289

## 2026-12-29 — W56-S08: printing from programs
Did:       GTK's CUPS backend and Qt's, over a libcups built alone; cupsd's socket in `burrow-apk`'s container; Ctrl+P in qtpad; a smoke through four programs' own dialogs.
Surprise:  All four printed on the first boot, and three of the four pages looked right. qtpad's text was under half a millimetre high: its font is in screen pixels, and Qt prints 1200 of those to the inch.
Learned:   Give a container the folder, not the socket: a socket is replaced each time its server starts.
Suite:     not the whole one: `make print-programs-smoke` and the printing, GTK, gedit, Geany, fonts, Qt, tablet, Alpine and desktop smokes on four CPUs and on one, 32 jobs, and `make test-unit`, all passed. The GTK and Qt censuses had not been run for some waves: `link`, `symlink` (fontconfig) and `linkat` (QSaveFile) are new in them, all served since W19.
Next:      W56-S09, the demo and the wave's end.
Links:     WAVE-56-everyday-pieces.md, PRINTING.md, ALPINE.md

## 2026-12-29 — W56-S07: CUPS and a network printer
Did:       CUPS 2.4 with one filter of ours over MuPDF, a `printing` command, and a smoke with two virtual printers whose pages are read back by pixel.
Surprise:  Both cross-built at the first try; what took the time was the last tenth. cupsd stopped itself with "Bad address", which was Burrow refusing `epoll_wait` for more than 1024 events (BUG-0288) and cupsd's fallback being broken. A sandbox line meant to say "only port 631" also said "connect to no printer".
           A colour printer printed gray: CUPS takes the first mode a printer lists when the printer leaves the choice open.
           CUPS labels the back sides of duplex pages with its comparisons the wrong way round, and has for years.
Learned:   Read the pages, not the job's state: every gray page was a job "completed".
Suite:     not the whole one: `make print-smoke` and the remote desktop, svc, RDP, SDL, DOSBox, Node, Go, .NET, ssh, browser and console smokes on four CPUs and on one, 24 jobs, and `make test-unit`, all passed.
Next:      W56-S08, printing from programs. A real printer is for the user to try (REAL_HARDWARE.md).
Links:     WAVE-56-everyday-pieces.md, PRINTING.md, BUG-0288, PIT-233

## 2026-12-29 — W56-S06: remote desktop into Burrow
Did:       `remote-desktop` turns on FreeRDP's shadow server and x11vnc over startx's screen or an Xvfb of its own, as sandboxed services; svc reads a service's file again at start.
Surprise:  The first smoke found what reading had not. Root over ssh may not read a user's files, because dropbear's service drops `dac_override`: right for ssh, and the command now reads them as the user. The headless session as a plain svc service had an empty bounding set, so `su` could not work in its terminals.
           x11vnc refused every password, the right one too: LibVNCServer asks OpenSSL for DES, and ours is built without its legacy provider. A test of the wrong password alone would have passed.
Learned:   Test the refusal and the acceptance together; either alone can pass for the wrong reason.
           Measure before calling something slow: a half-typed line in a screenshot looked like lag and was 0.3 s.
Suite:     not the whole one: `make remote-smoke` and the ssh, svc, RDP, X11, GTK, desktop, Alpine, login, busybox and /proc smokes on four CPUs and on one, 24 jobs, and `make test-unit`, all passed.
Next:      W56-S07, CUPS and a network printer. Windows' client is for the user to try (REAL_HARDWARE.md).
Links:     WAVE-56-everyday-pieces.md, REMOTE_DESKTOP.md, PIT-232

## 2026-12-29 — W56-S05: WireGuard
Did:       wireguard-go and `wg` on the network disk and a `wg-quick` of our own; `/dev/net/tun` takes packets with offloads; `ip route get`; a link brought up is told to who listens.
Surprise:  It worked on its first boot, a full tunnel with DNS and IPv6 included. What was left were two lines of ping's output: the first packet lost, because wireguard-go learned a second late that its device was up, and `ttl=-1` (BUG-0287).
           A download server under load answered with an empty file and no error. The pinned checksum caught it, but the empty file stayed in the cache; now a download is checked before it is kept.
Learned:   Read a passing test's output once as a user would.
Suite:     not the whole one: the network, container, jail and login smokes on four CPUs and one, the USB network ones on four, 21 jobs, and `make test-unit`, all passed.
Next:      W56-S06, remote desktop into Burrow.
Links:     WAVE-56-everyday-pieces.md, BUG-0287

## 2026-12-29 — W56-S04: NTFS, read only
Did:       Reading Windows' disks: compressed and sparse files, files in thousands of pieces, links; at boot after every other volume, and with `mount -t ntfs`. What cannot be read right is refused and `dmesg` says why.
Surprise:  The volume made by Windows, which the plan feared would need a Windows PC, is a public download with the same files plain, compressed and encrypted, so one half checks the other.
           Linux's two drivers disagree on a link's place in a directory: ntfs3 leaves the size of WSL's attributes where the link's kind belongs, and its links first showed as empty files.
           io/fs's own test took 92 s: it reads a byte at a time, and each byte unpacked 64 KiB again. Keeping the last unpacked unit made it 0.1 s.
Learned:   A slow test can be a finding. Ask why before making it smaller.
Suite:     not the whole one: `ntfs-interop`, `ntfs-smoke` and the disk smokes, 24 jobs on four CPUs and one, all passed.
Next:      W56-S05, WireGuard.
Links:     WAVE-56-everyday-pieces.md, PIT-229

## 2026-12-29 — W56-S03: exFAT
Did:       Reading and writing exFAT, the format of cameras' cards and of sticks past 32 GiB, at boot and with `mount -t exfat`, files past 4 GiB included.
Surprise:  The driver was quick to get right and its checks were not. exfatprogs makes and judges volumes but puts no files on one, and exfat-fuse mounts only for real root. A stock Linux kernel in a VM of eight seconds does it, and is the better judge.
           A cut between a file's entry and its chain leaves nothing lost, but `fsck.exfat` then gives the file up to a cluster of padding. Linux's driver writes in the same order.
Learned:   Cutting the power after every sector instead of at a few moments costs a few seconds and leaves no moment to argue about.
Suite:     not the whole one: `exfat-interop`, `exfat-smoke` and the disk smokes, 14 jobs on four CPUs and one, all passed.
Next:      BUG-0286, a volume that cannot be mounted twice; then W56-S04, NTFS.
Links:     WAVE-56-everyday-pieces.md, PIT-228

## 2026-12-28 — W56-S02: keyboard layouts and accents
Did:       One table for what the console's keys type and what programs read of it, about 400 layouts made from X's own, dead keys and Compose, letters for Latin, Greek and Cyrillic in the console's font, erasing by whole characters.
Surprise:  The font was more work than the keys. With accents over them, capitals shrink to the height of the small letters, and Ö and ö came out the same; a test that no two letters look alike found 20 such pairs.
Learned:   Keep the old code as the test's reference when replacing it: "exactly as before" is then a loop over every key and modifier, not a claim.
Suite:     not the whole one: 107 jobs on four CPUs and 17 on one, 93 min. Two failed on both, `x11-smoke` and `usb-smoke`, on one screen check: `ls` in that picture lists one program more and the prompt is a row lower. Put right and passed.
Next:      W56-S03, exFAT.
Links:     WAVE-56-everyday-pieces.md, PIT-231

## 2026-12-28 — W56-S01: fonts, emoji and a UTF-8 locale
Did:       Noto and colour emoji on the X, GTK and Qt disks, Chinese, Japanese and Korean as an option, `LANG=C.UTF-8` for logins and services, musl's messages in 13 languages.
Surprise:  The heart was the hard one: every other emoji had its colours and GTK drew that one black, because DejaVu has the character too. Qt showed boxes for Chinese only because it looks for no file named `.ttc`.
           A benchmark that failed looked like slow fonts and was not: st opened and closed its window between two looks (BUG-0285).
Learned:   Run the same smoke without the change and pick the pixels that differ. That gives the checks and shows that they can fail.
Suite:     not the whole one: 91 jobs on four CPUs and 13 on one, 80 min. One failed, `usb-desktop-smoke`, on the stick's size, which had grown with the X disk; put right and passed.
Next:      W56-S02, keyboard layouts and accents.
Links:     WAVE-56-everyday-pieces.md, BUG-0285, PIT-230

## 2026-12-23 — W55-S04: M55, ripgrep in 220 s (and W55's end)
Did:       Budgets that hold the wave's gain, ARCHITECTURE.md's section and the wave's docs. ripgrep's build: 279 to 220 s on four CPUs.
Surprise:  go-bench's failing warm builds were no slowdown: Burrow does them four times faster than in W43. The budgets came from a host that read its files slowly.
           A passing log is not a clean one: nothing read the kernel's own error lines, so a lost process went by in 22 jobs.
Learned:   A budget that is a multiple of the host's time holds only on a host like the one it was set on; write down which.
Suite:     `make ACCEL=kvm FULL=1 test-par`: 240 jobs, 3 failed (212.5 min). `golang-smoke` (4): a kernel message in a compared line, which was a real leak (BUG-0282), fixed; 22 jobs that had passed held it too. `scummvm-smoke` (4): typed keys lost; passed three times after, twice alone. `86box-smoke` (1): its tone, BUG-0284. After the fix 32 runs of the jobs concerned passed; the whole suite was not run again.
Next:      W56, a wave of everyday pieces (the owner, 2026-12-23): E65, E61, E62, E66, E57.
Links:     WAVE-55-fewer-requests.md, ADR-0020, BUG-0276, BUG-0280, BUG-0282, BUG-0283, BUG-0284

## 2026-12-23 — W55-S03: futex calls that wait for nothing
Did:       The nucleus answers a wake nobody waits for and a wait whose word has changed, from a count of waiters Go keeps in the shared page. ripgrep's build: 245 to 220 s on four CPUs.
Surprise:  The first benchmark showed no gain. The test machine's nucleus had been built from old copies of two files: the sync kept each file's older date, so make took their objects for new. Nothing called the new code.
Learned:   A speed-up needs a test that it happens; every answer was right without it. Files copied to a build machine must get a new date.
Next:      W55-S04, new budgets, the full suite and the wave's end.
Links:     ADR-0020, BUG-0276

## 2026-12-23 — W55-S02: first touches without the Go kernel
Did:       The nucleus fills first touches of anonymous memory from ranges Go shares with it, and Go reads what was filled whenever it takes the process's memory lock. ripgrep's build: 279 to 245 s on four CPUs.
Surprise:  The new stress program crashed on Linux first: it unmapped a hole that another thread had already mapped again. Running it there before Burrow saved a hunt in the kernel.
Learned:   Tie the lock between two sides to a lock that exists. No caller of `Mem` had to change.
Next:      W55-S03, the futex calls that wait for nothing.
Links:     ADR-0020, BUG-0276

## 2026-12-23 — W55-S01: fewer requests are worth a fifth of ripgrep's build
Did:       A prototype, measured and thrown away: the nucleus answers first touches of anonymous memory and the futex calls that wait for nothing. ripgrep's build on four CPUs goes from 280 s to 220 s, the Go kernel's own from 35.5 to 30.5 s; Java's bench does not change, and one CPU gains 4%.
Surprise:  Of 4.4 million futex calls only 92,000 sleep. The rest wake nobody or find the word already changed, so the queues can stay in Go. The first run showed no gain at all: programs from a login are in a cgroup, and the prototype skipped those.
Learned:   Count what the calls do before designing for them. The plan had a whole futex queue in the nucleus.
Next:      W55-S02, first touches for real: the cgroup's limit, the races, the tests.
Links:     WAVE-55-fewer-requests.md, BUG-0276, BUG-0280

## 2026-12-23 — BUG-0279: a starved thread's turn was over in microseconds
Did:       Followed a test that failed only in CI to the scheduler. A busy kernel thread that had waited its 30 ms was picked, then interrupted at once by the next wake-up; its turn now lasts to the next tick, and it gets ten to twenty times the CPU time.
Surprise:  It looked like GitHub's slow machines. Counting the wait in work done, not in time, showed it was as long on a fast one: 80 to 90 ms on every run, just under the limit.
Learned:   Take the rule out and see the test fail before trusting it. A test that always passes near its limit is worth a look.
Suite:     `make ACCEL=kvm FULL=1 test-par`: 240 jobs, 0 failed (214 min).
Next:      W55, fewer requests to the kernel (BUG-0276), then a wave of everyday pieces (the owner, 2026-12-23).
Links:     BUG-0279, BUG-0203, BUG-0059

## 2026-12-23 — W54-S06: M54, Burrow builds ripgrep (and W54's end)
Did:       the M54 demo target, Rust on the all-programs stick with a boot that builds a cargo project from it, a benchmark against the host with budgets, and the wave's docs. ripgrep's release build takes 279 s against the host's 81 s.
Surprise:  The benchmark's search looked 21 times slower than the host's; part of that was files the host already had in memory. Read once beforehand on both sides, it is 15 times.
Learned:   Give both sides of a comparison the same warm start. A test that waits for something to happen by itself fails when the machine is quick: make it happen (BUG-0278).
Suite:     `make ACCEL=kvm FULL=1 test-par`: 240 jobs, 1 failed (215 min): `ktest` on four CPUs, a test that relied on timing (BUG-0278). Its first step could not build two host files (BUG-0277). Both put right; the ktests and the Rust jobs passed again, and `smp`'s suite 60 times of 60.
Next:      not chosen; BUG-0276 is what would make builds faster.
Links:     WAVE-54-rust.md, BUG-0276, BUG-0277, BUG-0278

## 2026-12-23 — W54-S03 to S05: crates, ripgrep byte for byte, and its own tests
Did:       cargo on Burrow fetches crates from a registry on the host, builds ripgrep byte for byte as the host does, and passes all 1,388 of ripgrep's own tests, on the first run. The build was six times slower than the host's, so the kernel's memory lists were rewritten to change in place (BUG-0274) and pages are let go and mapped in runs (BUG-0275): 473 s to about 290 s.
Surprise:  The profile named the garbage collector, not the page faults I had blamed. And `cargo vendor` had been fetching from crates.io on the host, past the test's registry, until Burrow failed for want of certificates.
Learned:   Switch each half of a speed fix off and time it again: answering the allocator's calls on the dispatcher looked obvious and brought nothing, so it went.
Next:      W54-S06, the demo, the budgets and the full suite. What is left is the cost of a request's hand-over (BUG-0276).
Links:     BUG-0274, BUG-0275, BUG-0276

## 2026-12-22 — BUG-0273: a wake-up's priority lasted for ever
Did:       Followed one late sleep in the cleanup slice's reruns to the scheduler: a busy kernel thread got a whole new slice of priority each time sysmon interrupted it, so programs on one busy CPU got a few hundredths of it. One slice is now one slice; the new ktest failed first.
Surprise:  Forty runs beside plain busy loops showed nothing; the real job did, one time in three once cut down to eight packages. My first log printed from the timer tick and made a 23-minute stall of its own.
Learned:   Repeat the job that failed, not a guess at its load. Compare each half of a fix: the second half here did nothing and went.
Next:      the owner's choice of wave. The full suite passed but for one late timer check at boot (BUG-0106, seen again), and that job passed four times after.
Links:     BUG-0273, BUG-0059, BUG-0099

## 2026-12-22 — BUG-0255: set-id programs under a tracer (a cleanup slice after W53)
Did:       The two open security bugs, each confirmed by a host test that failed first: a set-uid program run under its user's own tracer gained root, and execve took the ids from the path instead of the opened file. Both now follow Linux's rules.
Surprise:  Fixing one showed another beside it (BUG-0272): permission to read a process's memory was asked first and the memory fetched after, so an execve in between handed over a root program's.
Learned:   Read every caller of a permission check when one of them is wrong. Linux's own CVE list is a good checklist: PTRACE_TRACEME must go by the child's credentials, not the parent's (CVE-2019-13272).
Next:      the owner's choice of wave.
Links:     BUG-0254, BUG-0255, BUG-0272

## 2026-12-22 — W53-S08: M53, a letter written, signed and mailed (and W53's end)
Did:       the M53 demo on four CPUs and one, ALPINE.md's table of programs with sizes and start times, the wave's docs, the gallery and the site. The full suite: 234 jobs, 230 passed, the other four put right and run again, one of them twice. Measuring the start times found BUG-0270 in `burrow-apk`.
Surprise:  The demo passed on its first boot, with a check that could not fail: the letter already held the words the keys typed. And S06's lookup fix had cured a bug nobody had named, `ls -l /dev` wiping the console, which a demo's expected pixels had been recorded with.
Learned:   Break a new check once to see it fail, or look at the screen for why it cannot. A change to how every path is described wants the full suite in its own slice, not two slices later. A watcher that greps for FAIL misses HANG. A limit that was too short can hide a second fault behind it: do not call a job explained until it has passed.
Next:      not chosen; Rust (E42) is the candidate.
Links:     WAVE-53-alpine-programs.md, BUG-0267 to BUG-0271

## 2026-12-22 — W53-S07: mail, news and a calendar from Alpine
Did:       the mail part, four CPUs and one: calcurse's import, newsboat on the host's feed, a reply from neomutt through msmtp checked by an SMTP sink on the host, and a message in Thunderbird. st patched, and a memfd's `/proc/self/fd/N` opens a description of its own, also in a container.
Surprise:  The first boot that passed had six dead Thunderbird processes in its log. The window is the main process's; only a message needs a content process, and the test had not reached one.
Learned:   Read the kernel's `killed` lines of a passing boot, and make the test need what the user needs. Work out a GUI program's clicks on Linux first: three minutes there against a boot each.
Next:      S08, the M53 demo and the wave's end.
Links:     WAVE-53-alpine-programs.md, BUG-0265, BUG-0266

## 2026-12-22 — W53-S06: video, sound and drawing from Alpine
Did:       the media part, four CPUs and one: mpv's clip in a window with its tone heard, GIMP's JPEG and Inkscape's PNG by pixel, and both windows. Futex PI operations, a cheap `/proc/self/fd`, inode and name caches in ext2 with a lazy overlay, and mmap that chooses and reserves in one step. The hang dump says what each futex sleeper waits on, and a fault's line names the library.
Surprise:  A 0.14 s gap in a tone led to every container lookup listing the container's root, and a window that never came to two threads sharing one mapping. GIMP's "hang" in three dumps was GIMP waiting to be closed by keys that waited for mpv. And go-smoke had been red since S01 added a program to the initrd: only the wave's own parts had been run.
Learned:   Measure one call inside the container and outside it before guessing. A crash that moves about is a race. When a window never comes, fail at once: waiting out the deadline made an innocent program look guilty. Run go-smoke in any slice that adds to the initrd.
Next:      S07, mail, news and a calendar.
Links:     WAVE-53-alpine-programs.md, BUG-0261, BUG-0262, BUG-0263, BUG-0264

## 2026-12-21 — W53-S05: files and backup from Alpine
Did:       the files part, four CPUs and one: rsync over Burrow's dbclient to the host's dropbear (only the changed file the second time), restic's backup and restore, rclone to a host WebDAV server and rclone serve http; the host's copies checked by sha256.
Surprise:  Three failures, all in the test: dropbear refused a key below /tmp, rsync 3 prints 1,253 not 1253, and a relative $W after a cd. Burrow needed nothing.
Learned:   Use a dependency-free WebDAV server instead of sftp for rclone: the host side is one Python file.
Next:      S06, video, sound and drawing.
Links:     WAVE-53-alpine-programs.md

## 2026-12-21 — W53-S04: passwords and keys from Alpine
Did:       the keys part, four CPUs and one: a GnuPG key, its passphrase typed into pinentry-curses in st, sign, verify, encrypt, decrypt; pass; Burrow's git signing and verifying a commit through Alpine's gpg; KeePassXC unlocked by keys, a password copied, read by xclip and cleared.
Surprise:  It all passed on the first boot. The one design point was git's verify: it hands gpg a file under TMPDIR, and the container sees only the shared home.
Learned:   S01's census paid off here: mlock was the only call these programs lacked, and it was in before they ran.
Next:      S05, files and backup.
Links:     WAVE-53-alpine-programs.md

## 2026-12-21 — W53-S03: office documents from Alpine
Did:       the office part, four CPUs and one: LibreOffice and ssconvert convert and compute a .docx and an .xlsx made by hand; Writer, Calc (a formula typed and saved) and Gnumeric by pixel. First start 24 s on four CPUs, 43 s on one.
Surprise:  Nothing in the kernel: a 1 GiB office suite ran on its first try. The two failures were a format quirk between LibreOffice and Gnumeric, and busybox's df having no -m.
Learned:   Files the test writes itself (minimal OOXML from zipfile, a formula with no cached value) make a stronger check than converting the program's own output back.
Next:      S04, passwords and keys.
Links:     WAVE-53-alpine-programs.md

## 2026-12-21 — W53-S02: documents and pictures from Alpine
Did:       `make alpine-programs-smoke`, a boot per W53 group through `alpine.sh`'s generic parts; the docs part, four CPUs and one: mutool's page off the root, feh's wallpaper, zathura's two pages, nsxiv's thumbnails, and zathura opened from Thunar.
Surprise:  Every failure was the test's or Alpine's: zathura's window class is `org.pwmt.zathura`; Alpine's zathura declares no PDF type, so nothing opens a PDF by default on Linux either; and Thunar's keys went nowhere until Escape put them in the view. The one kernel gap came from a log line nobody asked for: dbus printing pid -1 (BUG-0260).
Learned:   Check a surprise on Linux in the same container first: two minutes of podman told Alpine's packaging from Burrow's kernel. And read the logs of a passing program too.
Next:      S03, LibreOffice and Gnumeric (the root needs more than 3 GiB).
Links:     WAVE-53-alpine-programs.md, BUG-0260

## 2026-12-21 — W53-S01: the mirror and the census for everyday programs
Did:       31 packages in six groups added and relocked (579 packages, 937 MB); the census runs each program on files it writes, headless or on Xvfb: 177 calls, 108 paths. `mlock`, `munlock`, `mlock2`, `mlockall` and `munlockall` added (gpg, KeePassXC); `overcommit_memory`, `pipe-max-size` and `cpuset` in `/proc`; `user/alpinegaps2` checks them on Linux and on Burrow. W52's Alpine smokes pass on the new lock.
Surprise:  Three bugs, none in the new programs: Fedora's SELinux hid the mirror from the relock's container (BUG-0257), a race in `waitid` showed once under load (BUG-0258), and W52's smoke script had been committed without its executable bit, which only a reset copy showed (BUG-0259).
Learned:   The census is cheap and decisive: nine minutes named every gap of 31 programs, and only two were calls. And a Windows checkout cannot see file modes, so git's index has to be checked instead.
Next:      S02, documents and pictures in dwm.
Links:     WAVE-53-alpine-programs.md, BUG-0257, BUG-0258, BUG-0259

## 2026-12-21 — W52-S07: M52, Alpine's programs beside Burrow's (wave 52 done)
Did:       `make alpine-demo-smoke`, four CPUs and one: on a fresh root, htop from Alpine in st beside Burrow's btop, ristretto and qterminal tiled in dwm, mpg123's tone heard, Firefox ESR on the host's page, qterminal exported and started from dmenu, and `burrow-apk rm` giving back the 813 MiB the packages took. `docs/06-guides/ALPINE.md` finished, ARCHITECTURE.md §7.37 and the wave-end docs. BUG-0254 and BUG-0255 logged from the sudo research, at the owner's word. The wave-end suite on the Alienware (`test-par FULL=1 PAR_JOBS=2`, 230 jobs, 3.5 hours) on the cleaned tree: two failures on one CPU, both passed alone: 86box's tone broken up under load, and `alpine-firefox.screen`'s tab check two pixels from its label (BUG-0256, moved clear of it).
Surprise:  The Alienware's copy of the tree still held a debug file and a debug call deleted here: the sync sent changed and new files but never removed one, and a file put back to HEAD here was never sent again. So S06's suite ran with an extra log line at each process exit (nothing else). The sync now refuses unless both HEADs match, puts every tracked file back to HEAD and removes untracked code files on the Alienware first. "The space comes back" first failed by 38 MiB: the home keeps what the programs wrote, as it should.
Learned:   A copy that is only ever added to drifts from its source; make it equal, then add. And say what a check measures: the root's space after `rm` includes the user's own files, which no container removal should touch.
Next:      The site and gallery brought up to date for publishing (the owner's OK to deploy); then the owner's choice: Rust (E42) or a short backlog group. BUG-0255 first among the open bugs.
Links:     WAVE-52-alpine-containers.md, ALPINE.md, BUG-0254, BUG-0255, BUG-0256

## 2026-12-21 — W52-S06: Firefox ESR from Alpine
Did:       `alpine-smoke`'s Firefox boot, four CPUs and one: Firefox ESR from burrow's container, a headless screenshot of the host's page with its script run, then in dwm an HTTPS page with the test CA, a second tab, closed and reopened with both tabs restored, 13 pixel checks. `docs/06-guides/ALPINE.md` begun with the Firefox section and its numbers. W^X stays on: burrow-apk sets Firefox's `content_process_write_protect_code`. Seven kernel bugs fixed with tests (BUG-0245..0247, BUG-0249..0252), two open (BUG-0248 strace, BUG-0253 user namespaces). The suite on the Alienware (`test-par PAR_JOBS=2`, 228 jobs, 3.4 hours): one failure, go-kernel-tests' sleep check under load, which passed alone.
Surprise:  Nearly every failure was the container's network, and it died three different ways that all looked the same from Firefox ("network unreachable"): pasta exiting on an option it could not set (BUG-0247), then crashing on an empty error queue after Burrow refused a read with no buffer (BUG-0250). A certificate error hid the second for a while, and a missing `recvmmsg` (BUG-0249) was a true gap but a red herring. The last failure was not the network at all: Firefox's own sandboxed children, by pivoting in their mount namespace, renamed the parent's open profile lock, and Burrow keeps locks by path (BUG-0252).
Learned:   Find which instruction crashed before fixing anything near it: pasta's unstripped build and the format string its faulting instruction loaded named the branch in minutes, after two fixes aimed at the wrong socket. A trace of the object that misbehaves (here every `.parentlock` lock and drop) beats a theory. And a test that fails waits out every timeout: check a run at its halfway mark.
Next:      S07, the M52 demo and the rest of ALPINE.md.
Links:     WAVE-52-alpine-containers.md, BUG-0245..BUG-0253, PIT-217

## 2026-12-20 — W52-S05: sound from Alpine
Did:       `alpine-smoke`'s sound half, four CPUs and one: a tone through mpg123 (OSS), aplay and sox's play (ALSA through `pcm_oss`) from burrow's container, heard three times in QEMU's AC'97 recording (`checkwav.py tones 3`, new); amixer's level read back through `ctl_oss`; while play holds `/dev/dsp`, mpg123 and aplay refused at once. The suite on the Alienware.
Surprise:  The container's plumbing from S03 (devices, `/etc/asound.conf`) was right first time; both failures were the kernel's. The first was memory size: this is the first sound boot with 4 GiB, and the nucleus hands out its highest frames first, above what an AC'97 can address (BUG-0243). The second was one missing ioctl: `pcm_oss` asks `GETOPTR` for its pointer and, told `ENOTTY`, printed an error and polled again 127 million times (BUG-0244). The hang dump's call history (`16=-25 20=27 7=1`, over and over) named it before any strace.
Learned:   A test's own timing is part of the test: a 6-second holder was long enough on four CPUs and not on one, where every start in a container takes seconds; hold until told to stop. And musl's words for an errno are not glibc's (`Resource busy`).
Next:      S06, Firefox ESR.
Links:     WAVE-52-alpine-containers.md, BUG-0243, BUG-0244, PIT-216

## 2026-12-19 — W52-S04: GTK and Qt from Alpine in dwm
Did:       `make alpine-smoke` (in `make test`), four CPUs and one: ristretto, mousepad, galculator, qterminal and qalculate-qt from burrow's keep-id container in dwm, each by window and pixel (`alpine.screen`), the container restarted, MIT-SHM and X's socket checked inside, the saved note read off the root, e2fsck. `burrow-apk run` gives GUI programs a session bus and the runtime directory. Twelve bugs, BUG-0226 to BUG-0237, each with a test written first and seen to fail; BUG-0236 and BUG-0237, a race in apk-smoke's keys file and its htop pixels on one CPU, are proven by that smoke on four CPUs and one.
Surprise:  The black image and the silent Qt programs both looked like one big cause and were not. Glycin's handoff succeeded at every step, yet the pixels were zero: its client closes the memfd before reading a private mapping of it, and only shared mappings held the object (BUG-0233). The Qt programs were not hung on the W^X refusal they logged: a `wx=log` run showed they carry on without it. Qt was looking up thousands of missing icons, and each miss seven directories deep in the overlay cost 33 ms, because a lookup walked every layer's whole path again per component (BUG-0235). strace could not show the paths until `process_vm_readv` learned pid namespaces (BUG-0234).
Learned:   Measure before deciding a policy: timing 2,000 misses inside and outside the container settled the W^X question in one boot. A host test that passes may be missing one step the real program takes (here, the close before the read). And an expect line that counts files must move when a slice adds one: go-smoke had failed since S02.
Next:      S05, sound from Alpine.
Links:     WAVE-52-alpine-containers.md, BUG-0226..BUG-0242, PIT-214, PIT-215, PIT-219

## 2026-12-18 — W52-S03: burrow-apk and keep-id
Did:       `burrow-oci` makes a container's own user namespace (podman's keep-id) and joins it for exec through `burrow-oci-enter`, a small C helper; `/dev/shm` exists in devfs; `burrow-apk` on PODDATA; `make apk-smoke`: mc, htop and ncdu from the host's Alpine mirror, htop on the console as burrow, export, `/dev/shm` shared, rm.
Surprise:  Keep-id itself worked first time; what broke were two old kernel bugs it walked into. A signalfd read could not be interrupted at all, since signalfd lacked one method of the interface the read path looks for (BUG-0224), and TCP's `MSG_TRUNC` copied to a NULL buffer that passt never meant to be written (BUG-0225). The second was the flaky `pod: outside page` from S02's regression run.
Learned:   A failure that comes back with a bigger download is not a flake: measure the size it stops at. And a busy host (other projects' Docker builds) shows up as timing self-tests failing and typed keys lost; check the load before blaming the guest.
Next:      S04, GTK and Qt from Alpine in dwm.
Links:     WAVE-52-alpine-containers.md, BUG-0224, BUG-0225, PIT-218

## 2026-12-18 — W52-S02: the kernel's gaps for Alpine
Did:       `openat2` with every `RESOLVE_*` rule in the path walk (`vfs/resolveflags.go`), `mount_setattr`, `fchmodat2`, `preadv2`/`pwritev2`/`readahead`; SysV ids and Linux's permission checks through user namespaces (`proc/ipcperm.go`); `boot_id`/`uuid` and each CPU's `topology/`; `user/alpinegaps` in ports-smoke, the same on Linux and Burrow.
Surprise:  The new expect lines went after `burrow> poweroff`, so the smoke called the first one missing though the log had it: the expect file is ordered, and a block goes before the last line. And `fstest` rejects a `/proc` file whose content changes per read, so `uuid` is served but not listed.
Learned:   Three-deep user namespaces already worked; the plan guessed a gap that a test showed was not there.
Next:      S03, `burrow-apk` and keep-id in burrow-oci.
Links:     WAVE-52-alpine-containers.md, PIT-214

## 2026-12-18 — W52-S01: the Alpine mirror, the image and the census
Did:       Alpine 3.25 pinned (`alpine325`); `scripts/apk-mirror.py` and its lock (266 packages, 308 MB, each by sha256), `make apk-mirror` (`OFFLINE=1`, `RELOCK=1`), `tests/smoke/apk-mirror.py` and its host tests (`make apk-tests`, in test-unit); `make alpine-census`: 160 calls, five `later W52-S02`, and 78 /proc and /sys paths and ioctls in a list of their own.
Surprise:  apk pads its counter, so the first lock quietly lost the packages numbered 1-9 in each ten (musl and busybox among them); only checking the lock for names that had to be there showed it.
Learned:   A lock is checked by what must be in it, not by its length. And `wsl.exe -- bash -lc '...'` expands `$x` and drops a lone `/` before bash sees them: scripts that WSL runs go in a file.
Next:      S02, the kernel's gaps.
Links:     WAVE-52-alpine-containers.md, PIT-213

## 2026-12-17 — W51-S05: M51, the quality-of-life demo (W51 done)
Did:       `make qol-demo-smoke`: q35 and OVMF at QEMU's EDID size, 1600x900; burrowfetch (now reading the screen from `/sys/class/graphics/fb0`, and on every ext2 root), scrollback, btop on the console and in st killing a busy loop, Doom holding the keyboard, a restart and both boot logs checked on Burrow and by debugfs; 23 pixel checks; four and one CPUs. ARCHITECTURE.md §7.36, REAL_HARDWARE.md and DESKTOP.md; E32 closed.
Surprise:  The second boot's login timed out, and for hours it looked like a keyboard interrupt lost across the restart: debug builds passed when their logging moved the timing. It was the harness: `sendkeys`' PANIC/FAIL regex backtracked over btop's newline-free frames, 43 s a wait (BUG-0222).
Learned:   Time-stamp both sides before blaming the guest: the monitor's answers showed the keys were sent late, not lost. Two "fixes" written on the wrong reading were taken out again.
Next:      the wave-end suite, usb-mine, then the user's choice: Rust (E42) or a short group.
Links:     WAVE-51-quality-of-life.md, BUG-0222, BUG-0223 (open: btop stalled on one CPU)

## 2026-12-16 — W51-S04: btop and UTF-8 on the console
Did:       btop 1.4.8 static on DEVDATA with its census (41 calls) and `make btop-smoke`; the console decodes UTF-8 and draws box, block and braille characters from the cell.
Surprise:  btop needed nothing from the kernel it lacked, yet three console bugs hid behind it: the serial drainer's yields (BUG-0218), keys in pieces (BUG-0220) and every console write waiting for COM1 (BUG-0221). Each looked like a btop hang until a screendump per key, then `strace -T` on Burrow, then a SysRq dump narrowed it.
Learned:   A full-screen program's serial copy is noise: on the alternate screen it may be left out, and nothing a test reads is ever written there.
Next:      S05, M51.
Links:     WAVE-51-quality-of-life.md, BUG-0218, BUG-0220, BUG-0221, BUG-0219 (open: the Athlon's panic)

## 2026-12-16 — W51-S03: boot logs, Doom's keyboard and burrowfetch
Did:       `/var/log/boot.log` with the nucleus's lines first (`nulog.c`, `nu_klog_read`), five boots kept, kargs `bootlog=off`; Doom in X grabs the keyboard while it has the focus (BUG-0083); `burrowfetch`.
Surprise:  The power-off's own log line came after the last sync, so it could never reach a file: it is logged first now.
Learned:   Keeping the boot log's writes out of `Write` (the syncer flushes) keeps file systems that log from waiting on themselves.
Next:      S04, btop and UTF-8 on the console.
Links:     WAVE-51-quality-of-life.md, BUG-0083, PIT-211

## 2026-12-16 — W51-S02: the monitor's native resolution
Did:       `mkimage -video native`, the UEFI loader's EDID read (`loader/efi/edid.c`, pure, unit-tested) and the GOP mode of the monitor's preferred size, else the firmware's; `gfx.ConsoleScale` and kargs `fontscale=`; the sticks ask for native (`VIDEO_STICK`); `uefi-smoke` boots at 1600x900.
Surprise:  OVMF installs no EDID protocol at all, yet sets the size QEMU's VGA EDID prefers (1600x900 when asked, 1280x800 by default): "keep the firmware's mode" is the native size in QEMU too, as it is on real firmware.
Learned:   Asking QEMU for a 1024x768 monitor keeps the stick smokes' pixels while their images still take the native path.
Next:      S03, boot logs, Doom's keyboard grab and burrowfetch.
Links:     WAVE-51-quality-of-life.md, PIT-209

## 2026-12-16 — W51-S01: scrollback on the screen console
Did:       Planned W51, quality of life (E32's open items; the user chose native resolution in, btop only, five boots' logs kept). S01: the screen console keeps 2,000 rows that scroll off its top (`gfx/scrollback.go`), Shift+PageUp and Shift+PageDown move the view half a screen (`vt/scrollkeys.go`, `cmd/kernel/screenscroll.go`), output returns it; `make scrollback-smoke`.
Surprise:  PageUp, PageDown and Insert typed nothing on the console at all: the decoder had no entry for them. They now send Linux's sequences, so less and vi page on the console too. And the console was already at scale 2, which changes S02's font rule.
Learned:   The keyboard's IRQ goroutine must not wait for the console's lock, so the scroll is queued and drawn by a goroutine of its own, the same shape as the console's answers to queries (W34-S04).
Next:      S02, the monitor's native resolution from GOP's EDID.
Links:     WAVE-51-quality-of-life.md, PIT-210

## 2026-12-16 — W50 done: everyday basics
Did:       The wave-end suite (`test-par FULL=1 PAR_JOBS=2`, 218 jobs, 7 hours on a shared host) after go-uefi.img's boot partition grew to 64 MiB (the kernel and initrd outgrew 34). 17 jobs failed: BUG-0217 (xfreerdp read a freed zone name, a FreeRDP patch), sendkeys reading a half-written screen dump, the bash suite's host results holding an old BusyBox build date; the other 13 passed alone (load).
Surprise:  W50's only real regression was in a port, not the kernel: `/etc/localtime` on every root sent FreeRDP down a path where musl's unmapping shows and Linux's address reuse hides.
Learned:   A new file every root gets is a change to every program's start-up; the wave-end suite is where that shows.
Next:      The owner's stick (`make usb-mine`), then W51, Rust.
Links:     BUG-0217, WAVE-50-everyday-basics.md

## 2026-12-16 — W50-S05: M50
Did:       `make basics-demo-smoke`: ntpd's clock in London as date, python3 and node agree, cron's ticks rotated by logrotate, then burrow's dwm with the bar's clock, a notification, a screenshot copied as a PNG and the lock; the host checks the rotated log and the screenshot. ARCHITECTURE.md §7.35.
Surprise:  Only test-side ones: node colours numbers on a terminal, sendkeys cannot type a tab, and under svc a shell's exit goes back to the kernel's console, not to a login prompt.
Learned:   A light wave stays light when each piece is a port the kernel already serves: W50's only kernel changes were `/dev/rtc0`'s writes, `adjtimex` and one key code.
Next:      The wave-end suite (`PAR_JOBS=2`), then the owner's new stick.
Links:     WAVE-50-everyday-basics.md

## 2026-12-16 — W50-S04: notifications and a status bar
Did:       D-Bus, libnotify and dunst on the GTK disk, the session under `dbus-run-session`, `/etc/machine-id` on every ext2 root, slstatus (with disk use), xset and xrandr in the X stage, both censuses, and S04's steps in `make x11-basics-smoke`.
Surprise:  The census hung for 14 minutes after it passed: a TERM sent to strace only detaches it, and the traced dbus-daemon and dunst went on. And `grep -q` in a census under `pipefail` fails a good run, since the writer dies of SIGPIPE.
Learned:   Kill the traced program, not the tracer; and a smoke's waitpixel on a box that vanishes is better replaced by the program's own count (`dunstctl`).
Next:      W50-S05, the M50 demo.
Links:     WAVE-50-everyday-basics.md

## 2026-12-16 — W50-S03: copy, screenshots and a lock
Did:       xclip (without Xmu), xsel and slock static in the X stage with libXrandr, slock set-user-id on ext2 roots, `user/x11/xshot.c` in place of maim and slop, dwm's Print, Shift+Print and Alt+Shift+L, Print Screen in evdev's keymap, the census's clipboard and screenshot runs, and `make x11-basics-smoke`.
Surprise:  X never saw Print Screen: evdev's table of `E0` codes had no `0x37`, though the USB path already sent it. And two clicks sent through QMP are too far apart for st's 300 ms double-click.
Learned:   A key a smoke has never pressed is a key nobody has checked; and a 200-line C file can stand in for a port that would drag four libraries in.
Next:      W50-S04, notifications and a status bar.
Links:     WAVE-50-everyday-basics.md

## 2026-12-16 — W50-S02: cron and logrotate
Did:       busybox `crond` and `crontab` under svc, root's crontab running logrotate (3.22 with popt, static, `scripts/logrotate.sh`) daily, `/usr/sbin` in root's PATH, and `make cron-smoke`.
Surprise:  crond first looked for `/crontabs`: busybox's allnoconfig leaves string options empty, and `oldconfig` keeps them so. And `FEATURE_CROND_D` is crond's `-d` flag, not `/etc/cron.d`, which busybox's crond does not read at all.
Learned:   Read a busybox option's help text before trusting its name.
Next:      W50-S03, copy, screenshots and a lock in dwm.
Links:     WAVE-50-everyday-basics.md

## 2026-12-16 — W50-S01: local time
Did:       IANA's zones on every ext2 root (`scripts/tzdata.sh`), `mkroot.py --tz` (UTC, the sticks `Europe/London`), `tzset`, busybox ntpd as svc's `ntpd` service, `/dev/rtc0` for `hwclock`, `adjtimex`/`clock_adjtime`, and `make time-smoke`.
Surprise:  busybox ntpd dies at its first update without `adjtimex`, which `ntpd -q` (W37) never reached; Burrow had no such call. And `tzdata.sh` first wrote its zones into a temporary directory: zic's `-d` was relative after a `cd`.
Learned:   A one-shot run of a daemon (`ntpd -q`) is not the daemon: the service path needs its own census.
Next:      W50-S02, cron and logrotate.
Links:     WAVE-50-everyday-basics.md

## 2026-12-15 — W49-S05: RemoteApp, and M49
Did:       RemoteApp in `rdptestd` (RAIL's handshake, exec, window orders for an app and a dialog, moves and closes followed, typed words and `logoff`), and `make rdp-demo-smoke`: burrow runs xfreerdp's RemoteApp in dwm with the clipboard, a drive and sound, clicks the app's button, types into its dialog, closes it with Alt+Shift+C, then sdl-freerdp on the console ended by typing logoff; the host checks rdptestd's log, the tone and the root. ARCHITECTURE.md §7.34, PORTING.md's RDP section, REMOTE_DESKTOP.md.
Surprise:  FreeRDP's server library announces a window-support level its own client refuses, so not one window order got through until `rdptestd` said 2, as Windows does. The plan's dwm rules were not needed: xfreerdp already types dialogs and menus. And uncompressed bitmaps are bottom-up, which a desktop of one colour per row never showed in two slices.
Learned:   A test picture should not be symmetric where the protocol can flip it; give it a feature whose edges a pixel check can see.
Next:      The full suite at the wave's end; the E73 and RemoteApp against real Windows by hand (the user); then W50, Rust.
Links:     BUG-0213, BUG-0215, BUG-0216

## 2026-12-15 — W49-S04: sdl-freerdp on the console, rdp-bench, the sticks
Did:       rdp-smoke's console halves: sdl-freerdp full screen through burrowfb after the X session (burrow, in video and input) and on a second boot at the odd mode with a padded pitch (root), each clicked and typed into for the host's xhello, which tells the client when the word arrived. `make rdp-bench`: rdptestd times frames acknowledged and a key's frame for the same xfreerdp on the host and on Burrow. EMUDATA on `run-unix` and `usb-all`. REAL_HARDWARE.md's steps for the E73.
Surprise:  FreeRDP's SDL2 client refuses a display without a DPI, and burrowfb had none (BUG-0216). The frame rate is 32 against the host's 599, but it is the guest's TCP download rate, 3 MB/s, not RDP.
Learned:   A server that times its own frames and keys gives the same measurement for a client anywhere; no clock has to be shared with the guest.
Next:      The E73 by hand (the user), then S05: RemoteApp and M49.
Links:     BUG-0216

## 2026-12-15 — W49-S03: clipboard, a drive, sound and resizes
Did:       rdp-smoke's fifth run: xfreerdp in dwm against `rdptestd`, a test server of our own on FreeRDP's server library (run on the host only), with the clipboard both ways (`xclipt` on Burrow), a shared drive's file each way, the host's tone recorded from the AC'97 and heard by checkwav.py, and dwm's tiles resizing the host's desktop, checked by pixel. `/dev/mixer` in the kernel (BUG-0215).
Surprise:  Neither of FreeRDP's own servers serves these channels on X11, and xrdp needs root on the host, so the server is ours. FreeRDP's OSS sound is silent without `/dev/mixer`. A tone sent in one burst lost all but its first quarter second (the client's overrun check), and one sent at exactly playing speed had gaps (nothing queued): on a loaded guest pieces arrive in bursts the client drops, so xfreerdp gets `latency:1000` and the server keeps 400 ms ahead.
Learned:   A test server written for the test logs each exchange in words the host can check; that is more use than a real desktop's server for proving a channel.
Next:      S04: sdl-freerdp on the console, a bench, the sticks, the E73 by hand.
Links:     BUG-0215

## 2026-12-14 — W49-S02: xfreerdp in dwm
Did:       `make rdp-smoke` now logs burrow in on go-unix.img and runs xfreerdp in dwm against two FreeRDP shadow servers on the host behind a proxy that can switch them (`tests/smoke/rdp-host.py`): an unknown certificate, a wrong password and a changed certificate refused; an NLA session waited for by pixel, clicked and typed into, read back from the host's xhello. BUG-0212 (the suite's os-release race) fixed on the way.
Surprise:  `TCP_USER_TIMEOUT` was refused (BUG-0213), which the census cannot see: it counts calls, not options. The tablet's click landed at the server's old pointer: XInput 2 motion from the tablet carries the previous position (BUG-0214, open), and FreeRDP's shadow server moves only on a motion. strace on Burrow showed the wake-up on time, so it is not poll.
Learned:   A press followed by a release hides an event delivered one behind; only motion shows it. Read a port's warnings in a smoke's logs too, not only its census.
Next:      S03: the clipboard, a drive, sound and a resize; BUG-0214 against a Linux reference.
Links:     BUG-0212, BUG-0213, BUG-0214

## 2026-12-14 — W49-S01: FreeRDP on Burrow
Did:       FreeRDP 3.34.2 built for musl onto EMUDATA with OpenSSL 3 shared (`make rdp`), its shadow and sample servers from the same build as the host's test servers, the census (`make rdp-census`: both clients log in with NLA to the shadow server on an Xvfb, 67 calls, all served) and `make rdp-smoke` (both clients start on Burrow). No kernel change.
Surprise:  The SDL2 client Burrow's console needs is deprecated upstream and has no clipboard (R-27). The census first said xfreerdp never reached a session although its log said it had: FreeRDP's log is stdio's, flushed at exit, and the census had killed strace while the client was still finishing.
Learned:   For a port whose output is buffered, wait for the program itself to end before reading its log; killing the tracer is not the same.
Next:      S02: xfreerdp in dwm against the host's shadow server, NLA, refusals, pixels.
Links:     RISKS R-27

## 2026-12-14 — W48: .NET (M48)
Did:       the .NET 10 SDK with OpenSSL 3, ICU and tzdata on the DOTNETDATA disk, a pinned NuGet feed on the host and the census (S01); `make dotnet-smoke`: builds, three collectors, cultures, time zones, a watcher, a named mutex, createdump's core (S02, BUG-0199..0201); dotnet/runtime's library tests at the SDK's own commit, built in Microsoft's musl container (S03), run on Burrow part by part: runtime, files, pipes and sockets as the host's but for `tests/dotnet/skips.txt` (S04, S05, BUG-0202..0211); HttpClient, Kestrel and echo servers on the network with no kernel change (S06); PowerShell 7.6 (S07); Avalonia with SkiaSharp's musl natives on the host and in dwm (S08, S09); the M48 demo, the bench and the docs (S10).
Surprise:  The library tests found more than the smokes did: OpenSSL's legacy provider thrown away by the build, a renamed directory's descriptors, a woken thread waiting a tick behind busy CPUs, and a procfs walk that built the whole memory map for every step. The end-of-wave suite ran with the host near full (a 300 GB copy, other projects' containers): 29 of 206 jobs failed on timing; every one passed when run again alone (`build/w48-suite3.log`, 201 min).
Learned:   A runtime's own test suite is the best kernel test there is, once both sides run the same build; time handlers in the kernel before tracing a slow program.
Next:      W49, RDP (E44): the plan file for the user's look first.
Links:     BUG-0199..BUG-0211, RISKS R-26, ARCHITECTURE.md §7.33

## 2026-12-14 — W48-S05: files, pipes and sockets
Did:       The io and net parts of dotnet/runtime's tests on Burrow compare with the host's: 23,000 cases, no difference, 29 named. The kernel gained socket timeouts, packet information, `connect(AF_UNSPEC)` on TCP, the `/proc/net` tables, `/sys/class/net` and a dozen smaller option fixes (BUG-0204..0210), and procfs's process snapshot became lazy (BUG-0211).
Surprise:  Nine dispose tests failed only in the whole sockets run, and strace made them fail alone too, which sent me after the wrong thing for hours: the kernel answered every call as Linux does. A temporary timer on every handler found it in one boot: opening `/proc/self/task/<tid>/comm` took 60 ms, because each step of the walk built the whole memory map. The sockets run before that sat three hours in an accept that `connect(AF_UNSPEC)` on its listener should have ended (BUG-0210).
Learned:   When a program is slow and each call looks right, time the handlers in the kernel before tracing the program; strace changes the timing it is meant to show. Small C probes (a send loop, a hand-over, an abort) ruled the kernel's pieces out one at a time and are quick to write.
Next:      The bench and S10.
Links:     BUG-0204, BUG-0205, BUG-0206, BUG-0207, BUG-0208, BUG-0209, BUG-0210, BUG-0211

## 2026-12-12 — BUG-0202, BUG-0203: renames and wake-ups (during W48-S04)
Did:       S04's runtime part on Burrow found two kernel bugs. A rename now moves the paths that open descriptors and working directories keep (BUG-0202: .NET's named mutexes hold their shared-memory directory open). A woken thread no longer waits for a timer tick when every CPU is busy: `sched_kick` interrupts a busy CPU with `VEC_RESCHED` (BUG-0203).
Surprise:  The regular-expression assembly was not hung, only slow: each of the tens of thousands of mprotect and mmap calls .NET's W^X JIT makes waited for a tick, since the Go kernel thread that answers a call only ran at a tick when no CPU idled. Reading the running root image with `debugfs -c` showed how far the run had got without stopping it.
Learned:   Time one test alone, then under strace on both sides: the call counts matched the host's except `sched_yield`, which pointed at waiting rather than work. A small probe program (an mprotect pair with spinners beside it) then measured the wait directly.
Next:      Rerun the runtime part, name what differs in `tests/dotnet/skips.txt`, finish S04.
Links:     BUG-0202, BUG-0203

## 2026-12-12 — W48-S03: dotnet/runtime's tests on the host
Did:       `make dotnet-tests-build` builds 27 of dotnet/runtime's library test projects (runtime, threads, processes, console, interop, globalization, cryptography, regular expressions, files, the watcher, maps, pipes, compression, sockets, HTTP, name resolution, network information) at the commit behind the SDK's runtime 10.0.15, in Microsoft's musl build container; `make dotnet-host-tests` runs them on the host on the pinned SDK's own runtime through xunit's console runner: 147,939 cases pass, 8 fail, 420 skipped, in 3.5 minutes. `tests/dotnet/compare.py` is ready for Burrow's run.
Surprise:  The runtime's commit is not in dotnet/runtime: .NET 10 is built from the dotnet/dotnet repository, whose `src/runtime` holds it. The libraries refuse `TargetOS=linux-musl` (the musl flavour is an environment variable), NuGet's audit fails the build on advisories newer than the release, and the release's own sockets tests do not compile (a backported test naming main's property). The first host run failed 2,152 cryptography cases: OpenSSL's legacy provider (DES, RC2, old PFX files) was built and thrown away by `scripts/runtimes.sh`; the disk now carries it.
Learned:   A port's own test suite finds missing pieces of the port, not only of the kernel: the legacy provider would have broken any user's old PFX certificate.
Suite:     `make ACCEL=kvm test-par`: 191 jobs, 9 failed (200 min, host load near 10 at the start), all on load: the irq and sleep self-tests (dotnet-, pod-, go-kernel-tests and browser-smoke on one CPU), pod-smoke on four and go-smoke past their limits, reboot-, 86box- and dosbox-smoke. Run one at a time at load 1-3 all nine passed (86box-smoke's tone at the second try). go-kernel-tests' compare read an earlier run's JSON when the boot stopped early: the Makefile should remove it first.
Next:      S04, the runtime part on Burrow.
Links:     

## 2026-12-12 — W48-S02: .NET on Burrow
Did:       `make dotnet-smoke`: burrow on go-unix.img runs `tests/dotnet/check.sh` with the host's NuGet feed: `dotnet --info`, the census's list (build, Server GC, xunit, F#, Kestrel), the `tests/dotnet/checks` program (three collectors, cultures, time zones, processes, a watcher, a mapped file, a named mutex) and `createdump`'s core opened by gdb, each as the host's run of the same script. `/proc/<pid>/auxv` for createdump; `DOTNET_SKIP_WORKLOAD_INTEGRITY_CHECK` in `dotnet.env` (Linux too refuses a user the root-owned `metadata` folder).
Surprise:  Four kernel bugs, each found by a different symptom. NETSDK1029 from `dotnet build` was a shared mapping of a removed file losing its object when `madvise` split it before the first touch (BUG-0199). "Unknown socket error" from NuGet on one CPU only was epoll keeping a closed socket's item under its number (BUG-0200). gdb-smoke's TUI moved a row once auxv existed: gdb then wants `task/<tid>/maps` and reads the vDSO from memory, which Burrow refused (BUG-0201). On one CPU .NET runs workstation GC whatever is asked, as on Linux, and the mutex check's fixed one-second wait raced the child's start-up. WSL itself stopped starting processes mid-session and needed `wsl --shutdown`.
Learned:   A new `/proc` file changes what a debugger does next: run gdb-smoke after any procfs change. strace's `--seccomp-bpf` with a short call list traces a busy runtime at full speed; a full trace on one CPU never reached the failure.
Suite:     `make ACCEL=kvm test-par` twice (191 jobs each, host load 11-12): 22, then 16 failures; the real ones were BUG-0200 (dotnet-smoke on one CPU), BUG-0201 (gdb-smoke on both) and the mutex check's race, the rest timer self-tests, timeouts and screens under load. With the fixes, the 16 plus dotnet-smoke on four CPUs and core-, strace- and debug-demo-smoke passed one at a time (19 jobs, load 0.6-2.9).
Next:      S03, dotnet/runtime's library tests on the host.
Links:     BUG-0199, BUG-0200, BUG-0201

## 2026-12-11 — W48-S01: the .NET disk, a NuGet feed and the census
Did:       `make dotnet` puts the whole .NET 10 SDK (runtime 10.0.15) on the ext2 DOTNETDATA disk at `/opt/dotnet`, with OpenSSL 3, ICU 79, W30's musl libstdc++ and IANA's tzdata 2026f compiled into `share/zoneinfo`; every ext2 root's profile reads `dotnet.env` and its loader path names `/opt/dotnet/lib`. `make nuget-packages` pins 15 packages (xunit, the test SDK, FSharp.Core) that `tests/smoke/nuget-feed.py` serves as a NuGet v3 feed. The census adds ICU cultures, Server GC, `dotnet test`, an F# project and a Kestrel request: 108 calls, seven new, all served.
Surprise:  The Kestrel step failed only under strace: the app took over a minute to start there, so the census now waits up to 5 minutes. The host's curl broke under the musl `LD_LIBRARY_PATH` ("libc.so: invalid ELF header"). Java's census showed `link` and `symlink` on one run and not the next. `createdump` cannot attach on a host with Yama's `ptrace_scope=1`, but the runtime's own crash path (`DOTNET_DbgEnableMiniDump` with `FailFast`) can.
Learned:   Run host tools without the guest's library path. Under strace -f nothing else may trace, so dumps belong in the smoke, not the census.
Suite:     `make ACCEL=kvm test-par`: 196 jobs, 8 failed (184 min, host load 11-12), all on one CPU and all on timing: the timer self-tests (reboot-, bash-demo- and storage-smoke), boots past their limit (go-smoke, self-build-smoke, regress's REG-0007), screen checks (86box-, dosbox-smoke). Run alone on one CPU, five passed at once; dosbox-, 86box- and storage-smoke failed again at load 3-5 and passed at load 1.
Next:      S02, `make dotnet-smoke` on Burrow.
Links:     PIT-203..208

## 2026-12-11 — W47: Fast small files on ext2 (M47)
Did:       every disk's commands counted as Linux counts them and `make fs-bench` (S01); ext2's metadata waits in a write-back block cache for the sync and reaches the disk sorted and merged (S02); one virtio-blk command's steps timed and Burrow's millisecond removed from every interrupt's wake-up (S03, BUG-0196, BUG-0197); the benches re-run and their budgets tightened (S04). Small-file steps on ext2 now cost less than in Burrow's own `/tmp`; `tar xzf` of Lua 9.3 s to 2.6 s.
Surprise:  The wave's biggest win after write-back was not in the file system: a missed wake-up made every interrupt wait for the tick. And the full suite found a race in the new cache that every host test and every slice suite missed (BUG-0198).
Learned:   Measure each step's disk writes first; a millisecond that is exactly the tick is a scheduler bug. A cache that answers part of a read outside its lock must know whether anything changed meanwhile.
Next:      W48, .NET (pencilled in, E36.F03), when the user says go.
Links:     BUG-0196, BUG-0197, BUG-0198, RISKS R-11, ARCHITECTURE.md §7.32

## 2026-12-11 — W47-S04: M47
Did:       fs-bench, bash-bench, gcc-bench and cache-bench under KVM (fs-bench's judged steps 0.4x `/tmp`; `tar xzf` 4.9x the host's, 2.6 s); the KVM budgets of bash-, gcc- and cache-bench tightened; ARCHITECTURE.md §7.32; RISKS R-11 re-scored.
Surprise:  go-demo-smoke's `go test ./audit` failed to link: an archive in Go's build cache had zeros where its assembly was appended. debugfs and a look at the archive's members put the zeros at exactly the old end of the file to the end of that block: BUG-0198, a big read and a flush racing in S02's cache.
Learned:   Keep the failed boot's disk: the bad file was still in it, and its bytes named the bug.
Suite:     `make ACCEL=kvm FULL=1 test-par`: 196 jobs, 5 failed (172 min): oci-smoke on one CPU (the timer self-test), gdb-, java-demo- and sdl-smoke on four (a gdb line, a screen check, a lost marker) passed alone; go-demo-smoke was BUG-0198. With BUG-0198 fixed, go-demo, golang, go-kernel-tests, gcc-demo, bash-demo, dev, unix and gtk-editor passed (8 jobs, 17 min).
Next:      W48 when the user says go.
Links:     BUG-0198, RISKS R-11

## 2026-12-11 — W47-S03: one disk command's cost
Did:       virtio-blk stamps each command's steps (`drivers/virtioblk/timing.go`), and `make disk-bench` times single 4 KiB commands on every interface (`cmd/kernel/diskbench_small.go`). Nearly every virtio command took exactly 1 ms under KVM, 128 us when polled: two wake-ups waited for the nucleus's tick. BUG-0196: `sched_kick` never kicked its own idle CPU, so an interrupt that readied a thread there returned into the idle poll and halted. BUG-0197: `driver.Serve`'s locked goroutine kept its P while blocking in `irq_wait`, with the waiter in the P's runnext. Both fixed: the median is 151 us with the image in WSL (507 on `/mnt/c`), 64 MiB written at 300 MiB/s (108) and read at 352 (124); AHCI 1,002 to 452 us. `disk-budgets.py` holds the wake step and AHCI's median.
Surprise:  Either fix alone changed nothing: each hid the other. The first self-kick kept every sleeper CPU 0's tick woke on CPU 0, and only `smp_migration` under OVMF noticed. IDE writes are five times slower than in November, with or without the fixes (BUG-0066). A nanosleep spin in the shim, tried first, did nothing.
Learned:   A latency that is exactly the tick is a missed wake-up, not a slow device; stamp the steps before guessing.
Suite:     `make ACCEL=kvm test-par`: 196 jobs, 6 failed (181 min, host load 7-8): uefi-ktest's `smp_migration` on four CPUs (the self-kick above, fixed; ktest and uefi-ktest then passed three times running), and five on one CPU (the sleep self-test, a 120 s wait, a screen check) that passed alone.
Next:      S04, M47.
Links:     BUG-0196, BUG-0197, BUG-0066, RISKS R-11

## 2026-12-10 — W47-S02: write-back metadata
Did:       `block.Cache` gained a write-back mode (`cachewb.go`): small writes wait in dirty 4 KiB chunks, never evicted, and `Flush` writes them sorted and merged before flushing the disk; a writable ext2 mounts through it, so inodes and directory blocks reach the disk at ext2's `Sync`. ext2's host tests now run through it, with a power-cut test that `e2fsck` repairs. fs-bench's judged steps went from 2.2 times `/tmp` to 0.3 times; create, chmod, touch, mkdir, unlink and rmtree write nothing until the sync.
Surprise:  The cache's own trimming evicted the chunk a write had just filled when every other chunk was dirty; trimming now happens after the caller has used the chunk. And one ext2 test read the disk through a second mount without a sync.
Learned:   ext2 already had the ordering it needed (bitmaps and descriptors waited for `Sync`); the block layer was the only place to change. The full suite on a host this loaded fails on timing, so the reruns, not the first pass, are the evidence.
Suite:     `make ACCEL=kvm test-par`: 196 jobs, 43 failed on a host loaded to 14-25 (213.7 min); run again two at a time and then alone, all but virtio-smoke passed or failed again only on timing (lost keys, the timer self-tests, a boot stuck in the loader); virtio-smoke, whose unix-1 once waited 120 s for an append, passed on a quiet host.
Next:      S03, the cost of one virtio-blk command.
Links:     BUG-0065, RISKS R-11

## 2026-12-10 — W46: Bash and a GNU userland (M46)
Did:       burrow logs in to bash 5.3 on every ext2 root (S01), with GNU's coreutils, findutils, grep, sed, gawk, diffutils, tar, gzip and patch ahead of busybox on DEVDATA (S03); busybox stays `/bin/sh` and root's shell. bash's own tests (S02) and the nine packages' own tests (S04, S05) run on Burrow and are compared test by test with the host's: 83 of bash's 86 scripts, and every host pass but 5 named in the eight packages and 4 in coreutils. The M46 demo (S06) runs a bash script written for Linux unchanged, its lines the host's.
Surprise:  How much the suites found in the file layer after thirty waves of ports: names walked from the start directory, a reader opened before a writer, removed open files keeping their inodes, `execve` closing its program, whole pipe writes, ctime as one instant (BUG-0178..0195). And how little the demo needed: none of it.
Learned:   Each package's own suite is the test; the smoke afterwards confirms. Most differences in a first run were the host's conditions or the build's, not the kernel's.
Next:      W47, .NET (pencilled in, E36.F03).
Links:     BUG-0178..0195, RISKS R-25, ARCHITECTURE.md §7.31

## 2026-12-10 — W46-S06: M46
Did:       `tests/bashdemo/demo.sh`, a bash script written as for Linux: arrays and associative arrays, `[[ =~ ]]`, parameter expansions, `<(...)`, `mapfile`, `wait -n`; GNU's `find -printf`, `sort -V`, `sed -z`, `grep -P` and gawk on a tree it makes; Lua's pinned tarball unpacked, patched (`tests/bashdemo/lua-banner.patch`) and built with make and gcc on every CPU, and a report. `make bash-demo-smoke` into `make test`: burrow runs it in bash on go-unix.img with DEVDATA, GCCDATA and the BASHDEMO disk; `tests/go/compare.py -prefix bd` wants the host's 20 lines. `make bash-bench` (`tests/bashdemo/bench.sh`, `tests/smoke/bash-budgets.py`). ARCHITECTURE.md §7.31, PORTING.md's "Bash and GNU's tools", RISKS R-25.
Surprise:  No kernel change: the demo matched the host's lines at its first boot (my own expect file had two markers in the wrong order). The bench's `tar xzf` is 18 times the host's, where bash's start-up is under the host's and forks and a pipeline are 2.5 times: about 1,400 small files written to ext2 (R-11 again). A directory's size had to come out of the demo's `find -printf`, as in S03.
Learned:   After a wave of suites, the demo is a check, not a search.
Suite:     `make ACCEL=kvm FULL=1 test-par`: 196 jobs, 11 failed, all on one CPU, 205 min under the host's other load. bash-demo-smoke's own expect file named four CPUs (fixed before the commit); go, virtio, browser, dosbox, self-build, pod-demo, java-maven, go-demo and gnu (the sleep self-test, timeouts, a screen check, hangs) passed alone, and 86box (its Sound Blaster tone) at the second run alone.
Next:      W47, .NET (pencilled in).
Links:     E45, RISKS R-25

## 2026-12-10 — W46-S05: the other GNU packages' suites
Did:       `scripts/gnu-suite-pkg.sh` packs findutils', grep's, sed's, gawk's, diffutils', tar's, gzip's and patch's own tests onto GNUSUITE beside coreutils' (480 MB): automake's `TESTS` with `TESTS_ENVIRONMENT` mapped to the disk, gawk's as its `test/Makefile`'s targets, tar's autotest cases one at a time; `tests/gnu/run-gnu.sh` runs them four at a time, `tests/gnu/skips-<pkg>.txt` names the differences. Against the host's same static programs: findutils 25 of 25, grep 98 of 98, sed 63 of 63, gawk 623 of 624, diffutils 27 of 27, tar 214 of 215, gzip 30 of 32, patch 46 of 46. Kernel: BUG-0194 (`touch`'s ctime the same instant as the atime and mtime it set, `fsattr.Now`/`NowOr`), BUG-0195 (`readlinkat(fd, "")` of an `O_PATH` link: `diff --no-dereference`). All nine packages take 44 min under KVM, so `make gnu-tests` stays out of `make test`; `gnu-smoke`'s second boot runs `tests/gnu/smoke-list.txt`, 42 of the packages' own tests.
Surprise:  Three of the five named differences are not the kernel's but busybox's: it is built with `FEATURE_SH_STANDALONE` and `FEATURE_PREFER_APPLETS`, so a `#!/bin/sh` script on Burrow runs busybox's own `od`, `diff`, `cmp` and `gzip` ahead of GNU's on `PATH`. tar's sparse05 writes 10 GB: on the 1 GiB root it filled the disk and failed every test running beside it, sparse03 and sparse07 too, which pass alone. gawk's test targets need `VPATH`, and automake's harness writes to descriptor 9, which `check` opens and a bare run does not.
Learned:   When a test fails only in the full run, look at what ran beside it before looking at the test.
Suite:     `make ACCEL=kvm test-par`: 188 jobs, 9 failed, 6 skipped as unchanged, 210 min while the site was built and deployed beside it. All nine were on one CPU and passed alone afterwards: reboot, mesa, pod and usb were the sleep selftest 11-19 ms late, unix, pod-demo and 86box timing, gnu-smoke and go-demo-smoke ran past their job limits after finishing their work (gnu-suite-smoke: PASS, demo: done). `make ACCEL=kvm gnu-tests` passes for all nine packages; `make gnu-smoke` passes with both halves.
Next:      W46-S06, M46: the bash demo and `make bash-bench`.
Links:     BUG-0194, BUG-0195, E45.F03

## 2026-12-09 — W46-S04: coreutils' own tests
Did:       `scripts/gnu-suite.sh` packs coreutils 9.12's tests with `check`'s environment onto the ext2 GNUSUITE disk; `tests/gnu/run-coreutils.sh` runs a list four at a time on Burrow (eight on the host), `make gnu-host-tests` and `make gnu-tests` (not in `make test` yet, ~7 min under KVM) compare them with `tests/gnu/compare.py` against `tests/gnu/skips-coreutils.txt`. 655 user tests (64 Perl ones out on both sides), 42 root ones. The first Burrow run differed in 44; now 506 of the host's 510 passes pass, 4 named, and root's 18 pass with 24 skipping for what Burrow lacks (SELinux, libcap, `mkfs`, loop devices). Eleven kernel bugs, BUG-0182 to BUG-0192, and `RLIMIT_AS` applied (`proc/aslimit.go`).
Surprise:  The worst ones hid in the file layer: a reader opened before a writer read the old file until the writer's last close (BUG-0188, `tail -f`), and an ext2 file removed while open for reading gave its inode and blocks to the next file made (BUG-0191), so a reader could read another file's bytes; my first fix for BUG-0188 matched by path, and a rename showed why that is wrong, then the inode match showed BUG-0191, and the full suite showed that `execve` never closed its program file, so every program run and then removed left a nameless inode once read handles held them (BUG-0192). Pipe writes of under 4 KiB could be split (BUG-0189: four `factor`s on one pipe mixed lines). The host's first run failed too: gnulib's printf replacement wrote nothing for `%ju`, which is why S03's `seq -w` failed.
Learned:   Match open files by what they are, never by the name they were opened at: names move, and inode numbers are only an identity while something holds the inode.
Suite:     `make ACCEL=kvm test-par` 187 jobs, 181 passed, 7 skipped as unchanged (176.5 min on a busy host); of the six failures BUG-0193 was real (`timer_getoverrun`, fixed), and go-smoke, 86box-smoke, reboot-smoke, dosbox-smoke, go-demo-smoke and go-kernel-tests (896 host passes as the host's) passed alone afterwards (timing under load). `make ACCEL=kvm gnu-tests` passes: 506 of 510.
Next:      W46-S05, the other packages' suites.
Links:     BUG-0182, BUG-0183, BUG-0184, BUG-0185, BUG-0186, BUG-0187, BUG-0188, BUG-0189, BUG-0190, BUG-0191, BUG-0192, BUG-0193, E45.F03

## 2026-12-09 — W46-S03: GNU's tools
Did:       `scripts/gnu.sh` builds GNU's coreutils, findutils, grep (PCRE2, no JIT), sed, gawk, diffutils, tar, gzip and patch static for musl into DEVDATA (132 programs, the disk 160 MB), first on a login's `PATH`. `tests/gnu/list.sh` runs each tool's common and GNU-only options (`sort -V`, `find -printf`, `sed -z`, `grep -P`, `tar -z`, `date -d`, `timeout`, `nohup`) with output that must match anywhere; `make gnu-census` under the host's strace, `make gnu-smoke` as burrow on the ext2 root. POSIX timers (`kernel/proc/posixtimer.go`) for `timeout`; BUG-0181.
Surprise:  The kernel's only gap was POSIX timers, and `timeout` would not even have shown it: it falls back to `alarm` on ENOSYS. The other first-boot differences were the build's and the list's: configure wrote the build machine's `/usr/bin/grep` into `zgrep` (and `/usr/bin/sort` into `updatedb`, which a bare `SORT=sort` does not change: `AC_PATH_PROG` searches for a bare name, its cache variable does not), and a directory's size is the file system's (100 on tmpfs, 1024 on ext2). `seq -w` fails on Linux too in a static musl build. ftp.gnu.org stopped answering half-way through the downloads; a truncated patch tarball showed up as a BAD signature.
Learned:   A census sees the calls a program makes, not the ones it would make: one that falls back quietly on ENOSYS still shows the call it tried first.
Suite:     `make ACCEL=kvm test-par`: 188 jobs, 5 failed, 6 skipped as unchanged, 172 min under the host's other load. usb-net (4), mem (1: the sleep selftest 3 ms late), self-build (4), go-demo (1, a hang) and 86box (4: the tone) were load: each passes alone. No smoke that logs burrow in with DEVDATA noticed GNU's tools ahead of busybox.
Next:      W46-S04, coreutils' own tests.
Links:     BUG-0181, E45.F03

## 2026-12-08 — W46-S02: bash's own tests
Did:       `scripts/bash-suite.sh` packs bash 5.3's tests/ and its static helpers (recho, zecho, printenv, xcase) with `tests/bash/run-tests.sh` into the ext2 BASHSUITE disk (`mkext2.py --keep-modes`: subscripts without `#!` keep their exec bit); run-tests.sh runs every run-* script one at a time under busybox sh with a 300 s limit, HOME and TMPDIR of its own and descriptors 3-19 closed. `make bash-host-tests` runs it on the host on a pty of its own (`tests/bash/onpty.py`, SIGPIPE and SIGXFSZ back to their defaults), `make bash-tests` as burrow on go-unix.img (about 3 min under KVM, so in `make test`), and `tests/bash/compare.py` compares each script's output and status, paths and job numbers masked: 83 of 86 as on the host, 3 named in `tests/bash/skips.txt` (no getconf, no /usr/bin/printf, read7's 10 us race). Kernel: BUG-0178 (memfs atime at creation), BUG-0179 (search permission for "."), BUG-0180 (F_DUPFD past RLIMIT_NOFILE is EINVAL), RLIMIT_NPROC starts at Linux's threads-max / 2 (2048).
Surprise:  Most of the first run's differences were the host's: WSL leaks descriptors 5 and 10 into every process, `wsl -e` has no controlling terminal (the host's own bash died with SIGFPE in history4.sub's `bash -i`), and Python's pty.spawn passes on its ignored SIGPIPE, so the host printed "write error: Broken pipe" where bash's .right files want nothing. read7.sub's `read -t 0.00001 -e` from /dev/null goes either way on Linux too (36 EOF, 4 timeouts in 40).
Learned:   Compare against the host only after giving the host the conditions Burrow's run has: a terminal, clean descriptors, default signals.
Suite:     `make ACCEL=kvm test-par`: 193 jobs, 8 failed and 1 hung, 120 min under the host's other load (prerequisites 36). busybox (1), uefi-ktest (4) and pod (1) were the timer self-tests under load, pod-demo (1), cache-demo (1), 86box (both) and go-demo (1, a typed line garbled) too: each passed alone. bash-tests on one CPU failed alone too, twice the same way: trap3.sub's `false | false | false` under `set -x` interleaves its children's trace lines (musl's bash writes each in three `writev`s, and on one CPU a round trip to the Go kernel lets the next child run), and ifs-posix runs past the 300 s limit. Neither is a kernel fault, so bash-tests always boots four CPUs (`ONCE` in tests/parallel.py); bash-smoke covers one.
Next:      W46-S03, GNU's tools on DEVDATA.
Links:     BUG-0178, BUG-0179, BUG-0180, E45.F02

## 2026-12-08 — W46-S01: bash
Did:       bash 5.3.20 static on every ext2 root as /bin/bash and burrow's login shell (`scripts/bash.sh`, `make bash`: musl-gcc over its own static ncursesw, so the roots need no ports; terminfo in /usr/share/terminfo; `mkroot.py`'s `login_shells`, /etc/shells); root and /bin/sh stay busybox ash. `make bash-census` (tests/bash/census.sh, 45 checks of a script's features; tests/bash/pty.py, job control, completion and history on a pty): 45 calls, all served (TestCensusBash). `make bash-smoke` into `make test`: census.sh's lines on Burrow as the host's (tests/go/compare.py -prefix bx -label BASH), Ctrl-Z, jobs, bg, fg, Tab, history read by su's login shell and <(...) on the console and in st under dwm. ROADMAP and BACKLOG brought up to W45's end and W46 with the user's OK.
Surprise:  No kernel change. Four of the 50 smokes that log burrow in noticed the new shell: unix-1's expect file quoted ash's refusal text (changed to bash's with the user's OK); bash's bracketed paste puts `ESC [ ? 2004 l` and a CR before a command's output, which broke `sshchecks.py`'s `stty size` match and go-demo-smoke's `grep -x` of uname (both now skip it); tmux-smoke's pixels sat below ash's banner, so its panes run `SHELL=/bin/sh`. bash 5.3 writes here-documents into a memfd. ncurses 6.5 builds only its wide library.
Learned:   A check anchored at a line's start is a check of the shell's escape codes too.
Suite:     `make ACCEL=kvm test-par`: 191 jobs, 12 failed, 183 min under the host's other load. ssh, go-demo and tmux (each on both CPU counts) were bash's and pass with the fixes; unix (4), hda, dosbox, 86box, emu-demo and go-kernel-tests (1, the selftest's sleep timing) passed alone.
Next:      The suite skips jobs whose inputs are unchanged (the user, 2026-12-08), then W46-S02, bash's own tests.
Links:     PIT-198, E45.F01

## 2026-12-08 — W45: Java (M45)
Did:       The whole of Temurin's JDK 25 for musl on the ext2 JAVADATA disk, unchanged but for the X library it lacks, and OpenJDK's own tests as a test of the kernel: about 4,700 tests from java/lang, java/util/concurrent, nio, io, net, the HTTP server, headless AWT and Swing and HotSpot's runtime, collector and serviceability suites, every host pass passing on Burrow or named in tests/java/skips.txt (S01-S04, S08). Then Java's network (S05), Maven offline (S06), AWT's X11 library built from the release's sources (S07), Swing in dwm (S08), and the M45 session and bench (S09).
Surprise:  How much the JDK's tests found that every earlier port had walked past: 4,096 nucleus threads, big ext2 directories, an open removed file, whole reads and writes past 1 MiB, racing O_CREAT, sparse shared maps, multicast membership, the interface ioctls (BUG-0154..0173). And after S04 nothing: the network, Maven and the demo needed no kernel change.
Learned:   Run a runtime's own test suite before its smokes; the smokes then confirm rather than discover. A library built apart from its runtime must share every define that changes a header's layout (BUG-0175).
Next:      W46, bash and a GNU userland (pencilled in).
Links:     BUG-0154..0177, RISKS R-24, ARCHITECTURE.md §7.30

## 2026-12-08 — W45-S09: M45
Did:       `make java-demo-smoke` into `make test`: burrow on go-unix.img builds and tests tests/java/demo with Maven from the host's mirror (378 files), keytool trusts the host's test CA, and in dwm the demo's new burrow.demo.Report fetches big.bin over HTTPS, counts the primes below 2,000,000 on one thread and on every CPU (444 ms and 149 ms on four under KVM), shows them in a Swing window waited for by pixel, and serves a report tests/smoke/javademo-host.py checks through hostfwd. `make java-bench` (tests/java/bench/Bench.java, tests/smoke/java-budgets.py): start-up 3.9x the host's, the JIT loop 1.09x, Serial, Parallel and G1 pauses 0.84x-1.68x, an HTTP round trip 1.4x, the pool 3.12x on four CPUs. run-unix and usb-all attach JAVADATA; ARCHITECTURE.md §7.30, PORTING.md's Java section, POSIX_COVERAGE.md, RISKS R-24.
Surprise:  Nothing in the kernel; the demo passed at its second boot (the first trial ran it without SMP, and the host wanted four CPUs).
Learned:   ZGC's and Shenandoah's pauses are under the millisecond the MXBeans count in, so a budget on them needs a floor.
Suite:     189 jobs, 185 passed in 148 min under KVM (`make ACCEL=kvm test-par`); 86box-smoke (1 and 4 CPUs) and dosbox-smoke (1) were load (a Sound Blaster tone cut in two, a black OpenGL frame), go-demo-smoke (1, stopped as a hang in `go run`) was load too; all four pass alone.
Next:      W46, bash and a GNU userland.
Links:     W45-S08, R-24

## 2026-12-08 — W45-S08: AWT and Swing on X
Did:       `make java-swing-smoke` into `make test`: SwingCheck.java in dwm takes "burrow" typed into its field and a tablet click on its button, each waited for by pixel. OpenJDK's headless java/awt and javax/swing tests joined the list (-k:!headful, java.awt.headless=true): 840 tests, 593 pass on each side, and 592 of the host's passes pass on Burrow; the other stops at `uname -s` saying Burrow (skips.txt).
Surprise:  Two things before the first pixel, neither the kernel's. AWT dlopens libfontconfig.so.1, and musl's dlopen looks in the program's rpath, not the calling library's (BUG-0176: /opt/gtk/lib ends the ext2 root's loader path). Then every AWT window stayed grey under dwm (BUG-0177): AWT and a non-reparenting manager traded configure requests; `_JAVA_AWT_WM_NONREPARENTING=1` in java.env. And make java never remade the disk with the new X library: cp -a kept the launcher's 2025 date, which is make's target (java.sh touches it now).
Learned:   Test a toolkit under the window manager the system ships, not on a bare X server: the census's Xvfb hid BUG-0177.
Suite:     with S09's.
Next:      W45-S09, M45.
Links:     BUG-0176, BUG-0177, W45-S07

## 2026-12-08 — W45-S07: AWT's X11 library
Did:       `scripts/java-xawt.sh` (`make java-xawt`) builds `libawt_xawt.so`, which Temurin's musl JDK does not ship, from the same release's pinned sources: 52 C files as `AwtLibraries.gmk` builds them, JNI headers from `javac -h` over java.desktop's classes with native code, W30's cross GCC, the GTK stage's X libraries, CUPS 2.4.16's headers; `make java` puts it in JAVADATA's `jdk/lib`. The runtimes census runs the Java list on an Xvfb of its own, and `tests/runtimes/java/Swing.java` opens a frame, clicks its button with Robot and reads the panel's pixel; X adds ten calls to census-java.txt, all served (SysV shared memory for MIT-SHM among them).
Surprise:  The first window took the click and drew nothing (BUG-0175): the headless-only `libawt.so` gives clip rectangles as four ints, and the X side read them as `XRectangle`s, so every fill was clipped away. Also, the GTK stage's musl libraries on `LD_LIBRARY_PATH` broke the host's own `mkdir` (libselinux found a musl libpcre2), so the X path goes to the Swing run alone (`JAVA_XLIB`); and Xvfb's `-displayfd` finds no socket under WSL, so the census takes `:57` as census-gtk.sh takes `:59`.
Learned:   When a library is built apart from the one it calls, the defines that change a shared header's layout matter as much as the symbols; diff the `#ifdef`s.
Suite:     no kernel change; the next suite runs with S08.
Next:      W45-S08, Swing in dwm on Burrow.
Links:     BUG-0175, W45-S06

## 2026-12-08 — W45-S06: Maven offline
Did:       `make java-maven-smoke` into `make test`: the host builds tests/java/demo from the pinned repository (scripts/maven-repo.sh, tests/java/m2.sha256) into a cache of its own, then burrow on go-unix.img builds and tests it with mvn from the host's copy of that repository (six JUnit 5 tests), runs the jar, and builds again offline from ~/.m2; tests/java/surefire-compare.py wants Burrow's surefire report, read back with debugfs, to have the host's test cases and outcomes (checked to fail on one changed outcome).
Surprise:  Like S05, nothing to fix: Maven is a JVM program, and S03 and S04 had run the JVM through thousands of tests.
Learned:   The host's build must not share the pinned repository as its local cache: Maven writes into a local repository, which would change files m2.sha256 pins.
Suite:     185 jobs, 179 passed in 155 min under KVM (`make ACCEL=kvm test-par`); busybox-smoke, geany-smoke (the sleep selftest), sdl-games-smoke and dosbox-smoke (1 CPU) were load and pass alone, go-demo-smoke (1, stopped as a hang) passes alone; java-net-smoke (1) hung after its TCP clients: NetCheck's Unix listener kept Java's backlog of 50, on one CPU the 64 clients filled it, a non-blocking connect got EAGAIN as on Linux, and the executor's close waited on an accept nobody closed. Both listeners now take twice the clients and the server is closed in a `finally`; three runs on one CPU pass.
Next:      W45-S07, AWT's X11 library.
Links:     W45-S05

## 2026-12-08 — W45-S05: Java on the network
Did:       `make java-net-smoke` into `make test` and the parallel suite: root on go-busybox-dhcp.img fetches net-smoke.sh's files with Java's HttpClient over HTTP and HTTPS (a 1 MiB file over each, the test CA in a keytool PKCS#12 truststore), refuses another name and an unknown CA, runs 64 clients against a TCP and a Unix-domain echo server, looks names up through /etc/hosts, localhost and DNS; then the host fetches NetCheck.java from com.sun.net.httpserver in Burrow through hostfwd.
Surprise:  It passed at its first boot. S04's thousand network tests had already found every call Java's network makes.
Learned:   A part of a port's own tests run before its smoke leaves the smoke little to find; keep that order for .NET.
Suite:     no kernel change since S04's suite at 8752337 (181 jobs, the six load failures passing alone); java-net-smoke passes alone; the next slice's suite runs it in the parallel suite.
Next:      W45-S06, Maven offline.
Links:     W45-S04, BUG-0174

## 2026-12-07 — W45-S04: OpenJDK's tests on Burrow: files, channels and sockets
Did:       the `java/nio`, `sun/nio`, `java/io`, `java/net` and httpserver part of tests/java/jtreg-list.txt: 1,537 of the host's 1,551 passes pass on Burrow, 14 named in skips.txt. The JDK's launchers are marked by `user.pax.flags` (PaX's attribute, `m`) instead of a note in their ELF, so jlink accepts the JDK. Eight bugs: `SIOCGIFCONF` and the address ioctls (BUG-0166, Java's localhost), writes past 1 MiB (BUG-0167), sparse files mapped shared (BUG-0168), a removed open ext2 file (BUG-0169), `SO_PEERCRED` with no peer (BUG-0170), one-byte `SOL_IP` values (BUG-0171), an `O_CREAT` that emptied a file another opener was appending to (BUG-0172), a multicast drop naming no interface (BUG-0173). New: multicast membership, `IP_MULTICAST_ALL` 0 applied per socket, keepalive and path-MTU options, `rmdir` of ".", `MAP_SYNC`'s refusal, `SO_LINGER` on Unix sockets.
Surprise:  AtomicAppend lost 193 of 10,000 bytes once in ten runs: an old race in `O_CREAT` (a "not there" decided before the lock), not anything S04 added. And the multicast tests that passed alone failed together because gVisor delivers a group's datagrams to every socket on the port, as Linux at its default `IP_MULTICAST_ALL` 1, while Java sets 0.
Learned:   a test that fails only among others points at shared state; run it with its neighbours, then with fewer, before reading its code. One hang (BUG-0174) needs the whole part and is left open, named.
Suite:     make ACCEL=kvm test-par: 181 jobs, 175 passed in 153 min on a busy host; go-kernel-tests and storage-smoke (1 CPU; the timing selftests), usb-net-smoke (4, a timeout), 86box-smoke and dosbox-smoke (1, pixels) and go-demo-smoke (1, a hang) were load and pass alone. test-go, docs-check and keys-lint pass.
Next:      W45-S05, Java on the network.
Links:     BUG-0166..BUG-0174

## 2026-12-07 — W45-S03: OpenJDK's tests on Burrow: lang, concurrency and HotSpot
Did:       `make java-tests` (not in `make test`: hours): a part of tests/java/jtreg-list.txt (`JAVA_TESTS_PART`, or a list of reruns, `JAVA_TESTS_LIST`) as burrow on go-unix.img with 8 CPUs and 12 GiB, six tests at a time, the results read back with debugfs and compared by tests/java/compare.py with tests/java/skips.txt (each entry with its reason after " #"). The lang, util and HotSpot parts: every one of the host's 2,310 passes passes on Burrow or is named (five: bash, jlink on a marked JDK, jhsdb's os.name, a 15 GB `@requires`, ThreadCountLimit's bash). Ten bugs: the nucleus's 512 threads (BUG-0156), ext2's whole seconds (BUG-0157), an epoll in an epoll (BUG-0158), a shared file cut short (BUG-0159), "missing/." (BUG-0160), times stamped over by the write-back (BUG-0161), vfork as a copying fork (BUG-0162), a big directory's creates (BUG-0163), btime (BUG-0164), and opening a directory reading all of it (BUG-0165). New calls: `mincore`, prctl's timer slack, `/proc/<pid>/smaps`, file names on shared file mappings in maps; busybox `pmap`.
Surprise:  the slowest test, 70,000 class files in one directory, needed two fixes, and my first guess at the second (a block cache too small) was wrong: timing 3,000, 10,000 and 30,000 files on Burrow showed the cost per file growing, and the VFS stats by opening, which read the whole directory.
Learned:   time the slow thing on the machine before fixing a layer; a host test of one layer only proves that layer.
Suite:     make ACCEL=kvm test-par: 181 jobs, 174 passed in 154 min on a busy host; usb-smoke, usb-net-smoke, virtio-smoke and java-smoke (1 CPU; the timing selftests), 86box-smoke (1) and dosbox-smoke (4; checkwav) and go-demo-smoke (1, a hang) were load and pass alone. test-go, docs-check and keys-lint pass.
Next:      W45-S04, the nio, net and io parts (367 differences in the first full run, all there).
Links:     BUG-0156..BUG-0165

## 2026-12-06 — W45-S01, S02: the JDK disk, jtreg, Java on Burrow
Did:       S01: `make java` (the JAVADATA disk: the whole pinned Temurin JDK 25 for musl, 29 launchers marked wxneeded, `/opt/java/jdk/bin` in PATH), `make jtreg` (Adoptium's test image and the JDK's test sources for the same release, jtreg 8.3 built from its pinned tag, W30's musl libstdc++ beside them for the C++ natives), `tests/java/jtreg-list.txt` (4,150 test files chosen for reach: processes, threads, locks, nio, net, io, zip, HotSpot's runtime and gc, attach and dcmd), `tests/java/run-jtreg.sh` and `make java-host-tests`: 3,861 of 3,871 pass on the host (the first run, 8 at a time in 105 min, then its 193 failures again once the natives found libstdc++; the 10 left are WSL's: ulimit -c, direct I/O, a timeout). The census grew a ZGC run, a jar, jshell and jcmd: 22 calls more, all served. S02: `make java-smoke` (JAVADATA, the 1 GiB ext2 JAVASUITE disk at /opt/jtreg, JAVATESTS): javac, Census with the JIT, C1 and -Xint, Gc under Serial, Parallel, G1, ZGC and Shenandoah, a jar, jshell, jps, jcmd, a SIGQUIT thread dump and ten of OpenJDK's tests through jtreg, each as on the host; 3.5 min on one CPU. One commit for both slices: their Makefile and disks.go changes are one block.
Surprise:  Java needed three kernel changes and found two bugs at its first full boot: ZGC commits its heap by fallocate on a memfd (ENODEV until now: `shmalloc.go` commits the frames and zeroes punched holes), Serial and Parallel lost their archived heap to a read cut at 1 MiB (BUG-0154), and jcmd was refused because HotSpot renames its attach socket into place (BUG-0155).
Learned:   the host's own run is the reference only once its environment is right: 184 of its 193 failures were the test image's C++ natives not finding libstdc++, which would have hidden the same tests on Burrow.
Suite:     make ACCEL=kvm test-par: 181 jobs (java-smoke on 4 CPUs and on 1 among them, both passed), 176 passed; virtio-smoke (4; kilo waited for keys lost under load), self-build-smoke (4), 86box-smoke, dosbox-smoke and go-demo-smoke (1, a hang) were load and pass alone. test-go, docs-check and keys-lint pass.
Next:      W45-S03, OpenJDK's tests on Burrow: lang, concurrency and HotSpot.
Links:     BUG-0154, BUG-0155, PIT-193, PIT-196

## 2026-12-06 — BUG-0153: two kills of one thread leaked a process's memory
Did:       found why "free memory: device or resource busy" broke gdb-smoke's compare: the second of two kills of one thread returned before the first had dropped the address space's thread count, so the exit's free of the space was refused and its memory kept. The reaper now drops the count before the slot is free (`thread_join_id_then`), whichever kill reaps; ktest `bug0153_second_kill_waits_for_the_count`.
Surprise:  my first fix left the plain join on the second kill: when that one reaped, the count was never dropped at all; the ktest caught it.
Learned:   a ktest that races two real kills 100 times fails reliably even on one CPU.
Suite:     make ACCEL=kvm test-par: 179 jobs, 171 passed, and no "free memory" line in any log; oci-smoke, storage-smoke (the timing selftests), amiberry-smoke, dosbox-smoke and pod-smoke (1 CPU), pod-smoke and doom-smoke (4; pod-smoke's first boot ran out of time while podman was still working) were load and pass alone; debug-demo-smoke passed on the suite's own second try. test-go, docs-check and keys-lint pass.
Next:      the next wave, to be chosen with the user.
Links:     BUG-0153, BUG-0023

## 2026-12-05 — W44 done: M44, ready for the runtimes
Did:       the wave: faults reported as Linux reports them (S01), the censuses of Temurin JDK 25, the .NET 10 SDK and Rust stable (S02), the memory calls they make (S03), the CPUs, caches and signals as they read them (S04), core dumps (S05), and the M44 demo, a trimmed JDK on Burrow (S06).
Surprise:  that HotSpot ran on Burrow at its first boot: the version with class-data sharing, a JIT-compiled loop, a GC and a deliberate crash with hs_err and a core, with no change for Java itself; the one bug the demo found was in a C pattern program run where it had never run before (BUG-0152).
Learned:   proving the groundwork with small C programs on the host's Linux first made each slice's failures plain; the runtimes then had little left to find. Their own test suites in W45-W47 are the real census.
Next:      the next wave to be chosen with the user (W45 Java, W46 .NET, W47 Rust pencilled in).
Links:     M44, E43, BUG-0152, R-23

## 2026-12-05 — W44-S06: M44
Did:       `make runtime-groundwork-smoke`: burrow on go-unix.img (a fresh 512 MiB ext2 root, DEVDATA, the JAVAMIN and JAVATESTS disks) runs `tests/javamin/check.sh`: `rtpatterns` and `rtmemory` print the host's lines on the ext2 root; S02's JDK 25 trimmed to `java.base` with its CDS archives by `scripts/javamin.sh` (`make javamin`, 69 MB, `bin/java` exempt from W^X) says its version with `sharing` and runs `Hello` with the JIT and `-Xint` as on the host; `Hoard`'s `-XX:+CrashOnOutOfMemoryError` leaves hs_err and a core gdb on Burrow opens (13 threads); `JAVAMIN` mounts at `/opt/java` (`disks.go`). ARCHITECTURE.md §7.29, RISKS R-23.
Surprise:  rtpatterns failed on the ext2 root (BUG-0152): a file written, mapped, closed and unlinked lost its blocks under the mapping, since only descriptions held a written file's contents; `/tmp` had hidden it. And the JVM's core (about 100 MB) filled the 64 MiB test root.
Learned:   Java needed nothing from this slice: the groundwork was enough for HotSpot to start, share its archive, compile, collect and crash as on the host.
Suite:     make ACCEL=kvm test-par: 179 jobs, 171 passed; self-build-smoke, mem-smoke, 86box-smoke, cache-demo-smoke, dosbox-smoke and go-demo-smoke (1 CPU; slow timers, a 60 s boot, a screen check, over 20 min), pod-demo-smoke (4, a rootless netns removal refused) and gdb-smoke (4, the pre-existing "free memory: device or resource busy" line printed into a compared line) were load or races and pass alone; make test-go, docs-check and keys-lint pass.
Next:      W44's exit.
Links:     M44, E43, BUG-0152

## 2026-12-05 — W44-S05: core dumps
Did:       core dumps as Linux's `do_coredump` (`kernel/proc/coredump.go`): a process ended by a signal whose default action dumps core writes an ELF core first, when `RLIMIT_CORE` (now Linux's default, 0 soft) allows a page, it is dumpable and `/proc/sys/kernel/core_pattern` (`procfs/core.go`, "core" at boot, Linux's specifiers in `corepattern.go`, no pipes) names a file; the other threads are interrupted and held unanswered while it is written (the dispatcher drops a dumping process's requests, the quick paths decline), so each thread's registers are read once it stops; `corefile.go` builds the header, the PT_LOADs and the notes in Linux's order (NT_PRSTATUS and NT_FPREGSET per thread, NT_PRPSINFO, NT_SIGINFO, NT_AUXV kept by `BuildStack`, NT_FILE); `corememory.go` picks the bytes as `/proc/<pid>/coredump_filter` (0x33, kept by fork and execve) and `MADV_DONTDUMP` say, never filling a page (holes for untouched ones); the file is 0600 as the process, never through a link or over another's file, cut at the limit; `WCOREDUMP` and `CLD_DUMPED` after. `make core-smoke` (`tests/core/coretest.c`, `check.sh`): gdb on Burrow reads a three-thread SIGSEGV core, and the host's gdb reads the copy debugfs takes out, with the same frames as Linux's core of the same program.
Surprise:  the first smoke found the MADV_DONTDUMP page's text in the core: sprintf had left a copy on the stack, which Linux's core of the same program holds too when nothing overwrites it; the test now writes the secret a byte at a time. And `rm -f core*` takes `coretest` with it.
Learned:   the nucleus already gives the registers of any thread whose request Go holds, so holding a thread is just not answering it: a core needed no nucleus change.
Suite:     make ACCEL=kvm test-par: 177 jobs, 174 passed; mem-smoke (1 CPU, an irq selftest over its window), 86box-smoke (4, a recorded tone) and go-demo-smoke (1, over 20 min) were load and pass alone; make test-go, docs-check and keys-lint pass.
Next:      W44-S06, M44.
Links:     E43, PIT-191

## 2026-12-05 — W44-S04: threads and the system
Did:       the `getcpu` system call (`kernel/proc/getcpu.go`, `nu_uthread_cpu` 0x1038, ktest `uthread_cpu`); `/sys/devices/system/cpu` and `node` from `kernel/syscpu` (the CPUs online, their caches from CPUID, one node); `/proc/net/if_inet6` through the caller's network namespace (`procfs/procnet.go`, `proc/procnet.go`); `user/rtsystem` reads the CPUs, caches, getcpu, sysconf, `/proc`, cgroup and if_inet6 files the runtimes read, and stops a spinning thread with tgkill 100 times, on the host and in `make ports-smoke`.
Surprise:  the AMD host under KVM gives the guest no 0x8000001D caches, so the first boot had no `cache/` at all; Linux falls back to AMD's older 0x80000005/6 leaves, and now so does Burrow. The host's `/proc/self/statm` said 0 resident pages (Linux's per-thread RSS counters lag), so the check could not ask for more. A thread often wakes on another CPU after a system call, so getcpu is judged only where the vDSO's readings either side agree.
Learned:   the cgroup files, `/proc`'s formats and thread-directed signals were already what the runtimes read; the gaps were whole files nobody had asked for. Look at the real CPU's leaves before trusting a decoder written from the manual's.
Suite:     make ACCEL=kvm test-par, 175 jobs: 171 passed; the four failures were load, all on 1 CPU (ports-smoke, proctest's CPU times; cache-demo-smoke, a selftest one-shot at 164 ms; self-build-smoke, a boot past 60 s; go-demo-smoke past the runner's 20 min) and each passed alone (157.3 min wall). ktest user on 1 and 4 CPUs, ports-smoke on 4 and 1 and go-smoke passed before it.
Next:      W44-S05, core dumps.
Links:     E43, PIT-188

## 2026-12-05 — W44-S03: memory the runtimes ask for
Did:       real `membarrier` (`kernel/proc/membarrier.go`; the barrier is `nu_as_barrier` 0x1037, a TLB shootdown of an empty range, ktest `uspace_barrier`), `get_mempolicy` as one node, Linux's `madvise` (`madvise.go`: unknown advice `EINVAL`, holes `ENOMEM`, `POPULATE_*`, `DONTFORK`/`WIPEONFORK` honoured by fork, `DONTDUMP` kept for S05), range walks by area and page (`rangewalk.go`), `/sys/kernel/mm` with THP `never`, `/proc/sys/vm/mmap_min_addr`; `user/rtmemory` (reserve, doublemap, barrier, safepoint) on the host and in `make ports-smoke`.
Surprise:  a reservation was already only an area, but six range walks visited every page address: `MADV_DONTNEED` or `munmap` of .NET's 256 GiB would have been 64 million map lookups. The first barrier test could not fail: with the main thread both starting the round and storing, the two sides never overlapped (0 misses in 200000 rounds without the call); two workers released together miss up to 12% of rounds on the host.
Learned:   the nucleus already had the hard part of a membarrier: a shootdown waits for every CPU whose CR3 is the space's, and an empty range makes it a pure barrier. Prove a concurrency test can fail before trusting its pass (`rtmemory nobarrier`). W^X judges mappings, so .NET's double mapping needs no exemption.
Suite:     make ACCEL=kvm test-par, 175 jobs: 170 passed; the five failures were load (self-build-smoke on 4 CPUs, a boot past 60 s; go-demo-smoke on 1, a selftest sleep of 110.9 ms; 86box-smoke on 1, its tone; x11-smoke on 1, a screen; audit-smoke on 1, a 300 s timeout) and each passed alone. ktest user, ports-smoke on 4 and 1 CPUs, go-smoke and fault-bench (first read 2.73 us, cow 3.58 us) passed before it.
Next:      W44-S04, threads and the system.

## 2026-12-05 — W44-S02: the censuses
Did:       `scripts/runtimes.sh` pins Temurin JDK 25.0.5.1+2 (Alpine), the .NET SDK 10.0.404 (`linux-musl-x64`) and Rust 1.100.1's musl host tools, and builds OpenSSL 3.5.9 shared; `tests/runtimes/` runs javac and a Java program with the JIT and `-Xint`, `dotnet new`/`build`/`run`, and cargo's new, build, run and test, each fetching from a local server; `make runtimes-census` counts 64, 100 and 65 calls; `TestCensusJava`, `Dotnet`, `Rust`; the gaps by argument and by file written into the wave file for S03-S05.
Surprise:  only one call had no handler (`get_mempolicy`, .NET's NUMA probe). The real gaps are in arguments and files: `membarrier`'s expedited commands, `madvise` advice accepted and ignored (`POPULATE_WRITE`, `DONTFORK`, `DONTDUMP`), and `/sys/devices/system/cpu/possible`, which .NET opened 215 times. The .NET SDK aborts at start without `libssl.so.3`, even for an offline `dotnet --version`, so `make runtimes` builds one.
Learned:   a census of names is the cheap half; reading the strace for arguments and paths is what tells a slice its work. musl programs run on the glibc host through `/lib/ld-musl-x86_64.so.1` with `LD_LIBRARY_PATH` naming W30's musl libraries. A heredoc halves `\b` into a backspace byte, as it does other escapes: one turned `checkCensus`'s new regex into a pattern that never matched.
Suite:     test-par under KVM, 175 jobs: 170 passed; the five failures were load (golang-smoke (4) and go-demo-smoke (1) a selftest sleep overslept, self-build-smoke (4) its boot timed out, 86box-smoke (1) its tone, dosbox-smoke (1) a pixel), and each passes alone; make runtimes-census found tkill on one .NET run (restart_syscall on another), both served, tkill added to census-dotnet.txt; it passes alone after (152.6 min wall).
Next:      W44-S03, memory the runtimes ask for.

## 2026-12-05 — W44-S01: faults as Linux reports them
Did:       `kernel/proc/faultinfo.go`: each fault's signal, `si_code` and `si_addr` as Linux gives them (`SEGV_MAPERR`/`SEGV_ACCERR` by whether an area is there, `SI_KERNEL` for #GP, `ILL_ILLOPN`, `FPE_INTDIV`, SIGBUS for #NP/#SS/#AC), the frame's `err`, `trapno` and `cr2`, and SIGBUS for a file page past the end; `user/rtpatterns.c` on the host and in `make ports-smoke`; `fault_test.go`.
Surprise:  most of it was there: since W10 a fault reached its handler with `si_addr`, and `rt_sigreturn` took any register the handler set, RIP among them. Only the report was wrong: `si_code` always `SI_KERNEL`, `trapno` holding the code, `err` empty, and a page past a file's end read as zeros.
Learned:   Linux's `cr2` after a fault that is not a page fault is the thread's last page fault's address, so tests must not check it there.
Suite:     test-par under KVM, 175 jobs: 161 passed; two failures were the slice's own: go-smoke (1 and 4 CPUs) wanted 93 initrd files, now 94 with rtpatterns, and go-demo-smoke (4) had W43 in go-demo-boot.txt, which WAVE-44's file changed (the expect file keeps the prefix, the Makefile checks `uname -r` exactly beside `uname -v`); both pass alone after the fix, as do go-kernel-tests, usb-smoke, pod-smoke, storage-smoke, self-build-smoke, audit-smoke (1), pod-demo-smoke and self-build-smoke (4) and devices-smoke (1 and 4), which failed on the selftests' timing and timeouts under load (157.3 min wall).
Next:      W44-S02, the censuses.
Links:     E43, PIT-187

## 2026-12-04 — W43 done: M43, Burrow builds Burrow
Did:       the wave: the official Go 1.27.3 on GODATA with its census (S01), `flock` kept (S02), go building, testing and fetching modules from a proxy on Burrow (S03), the kernel built on Burrow byte for byte and booted (S04), the kernel's own tests on Burrow (S05), cgo with Burrow's GCC (S06), and the M43 demo and bench (S07).
Surprise:  how little the kernel needed: one bug (BUG-0150, writable shared maps of files for Go's linker) and `flock`; once the host and Burrow shared one set of flags (`-buildvcs=false`: the Makefile's kernel had carried git stamps), every sum matched on Burrow's first boot, so no short read or listing order ever reached a build's output.
Learned:   a reproducible build is the strictest file system test there is: thousands of files read, written, mapped and renamed, and one wrong byte anywhere shows as a different sum.
Next:      the next wave to be chosen with the user.
Links:     M43, E36.F04, BUG-0150, R-22

## 2026-12-04 — W43-S07: M43
Did:       `make go-demo-smoke`: `tests/go/demo.sh` on the host and on Burrow (the GODEMO disk; `tests/smoke/go-demo.sh` serves the proxy) builds the kernel and nine Go user programs, runs ten packages' tests, a module from the proxy and the cgo program; `compare.py -prefix demo` wants the host's 49 lines; the kernel Burrow built is copied out, boots and says `#1 W43 <commit>`. `make go-bench` (`tests/go/bench.sh`, `tests/smoke/go-budgets.py`) with KVM budgets. ARCHITECTURE.md §7.28, PORTING.md's "Go on Burrow", RISKS R-22.
Surprise:  the only failure was the test's: the serial log ends its lines with a carriage return, so the second boot's `uname -v` did not match a whole line until the check dropped it.
Learned:   under KVM with four CPUs Burrow builds the kernel cold in 62 s (2.1 times the host's on 16) and warm in 9 s; the whole demo is 3 min 34 s.
Suite:     test-par under KVM, 175 jobs: 170 passed; go-kernel-tests (1 CPU, TestRunOnHost's timing), reboot-smoke (1, the irq selftest took 134 ms), emu-demo-smoke and 86box-smoke (1, checkwav), self-build-smoke (4, its last boot timed out at 60 s) pass alone (158.4 min wall).
Next:      W43's exit.
Links:     M43, E36.F04, R-22

## 2026-12-04 — W43-S06: cgo with Burrow's GCC
Did:       `tests/go/cgo` (callbacks both ways, a static C library, C strings, a pthread, 64 goroutines in C) built three ways by `tests/go/cgo/cgo.sh` (go's linker and external, dynamic on musl's loader; static); `golang-smoke`'s second boot runs it with Burrow's gcc and `tests/go/compare.py -prefix cgo` wants the host's lines (W30's cross GCC); the census's cgo run.
Surprise:  it all worked on the first boot; the only fix was the keys file's: busybox `time` is a program, so `time CC=gcc ...` ran a command named `CC=gcc`.
Learned:   the cgo programs add `membarrier` to the toolchain's census; Burrow's QUERY-only answer is enough, musl falls back.
Suite:     test-par under KVM, 173 jobs: 169 passed; pod-smoke (1 CPU, the sleep selftest overslept), self-build-smoke (1, its last boot timed out at 60 s), 86box-smoke and dosbox-smoke (1, screens) pass alone (153.5 min wall).
Next:      S07: M43.
Links:     W43, E36.F04

## 2026-12-04 — W43-S05: the kernel's tests on Burrow
Did:       `tests/go/run-kernel-tests.sh` (`go test -json -p 4` over `kernel/...`), `tests/go/test-compare.py` and `tests/go/skips.txt`; `make go-kernel-host-tests`, `make go-kernel-tests` (in `make test`): every one of the host's 822 passes passes on Burrow but `fs/ext2`'s 33, which need e2fsprogs.
Surprise:  nothing failed on Burrow; the only failures were the host's own at first, from tests reading files outside `kernel/` (the census lists, the audit rules, the C font), now on the KERNELSRC disk too.
Learned:   the whole run is 2 min 44 s on Burrow under KVM (a 230 MiB cache), quick enough for `make test` instead of a short list.
Suite:     test-par under KVM, 173 jobs: 168 passed; usb-smoke (4 CPUs), gcc-smoke (1, the irq selftest's timing) and scummvm-smoke (1) pass alone; 86box-smoke (1) failed its screen, then its tone alone, and passes on a third run; emu-demo-smoke (4) timed out twice on ScummVM's dropped Ctrl-Q, BUG-0151, and passes with its fix (142.5 min wall).
Next:      S06: cgo with Burrow's GCC.
Links:     W43, E36.F04

## 2026-12-04 — W43-S04: the kernel built on Burrow
Did:       `scripts/kernel-build-flags.sh` for the Makefile, the census and `tests/go/kernel-build.sh`; the KERNELSRC disk; `make self-build-smoke` (in `make test`): Burrow builds the kernel and nine Go user programs, every sha256 the host's, the kernel `build/kernel.elf` byte for byte and booted.
Surprise:  the Makefile's kernel carried git stamps (`vcs.revision`, `vcs.modified`), so no build from a copy without `.git` could have matched it; `-buildvcs=false` in the shared flags. Burrow passed on the first boot: 79 s cold against the host's 68.
Learned:   the host's `GOTOOLCHAIN=auto` download of 1.27.3 and the release tarball on GODATA build the same bytes; `user/go` asks for 1.26, so its programs are compared with the host's run of the same toolchain, not with `build/user`.
Suite:     test-par under KVM, 171 jobs, 0 failed (126 min wall).
Next:      S05: the kernel's tests on Burrow.
Links:     W43, E36.F04

## 2026-12-04 — W43-S03: go on Burrow
Did:       `make go-modules` (a pinned module proxy tree), `tests/smoke/go-proxy.py`, `tests/go/mod`, `tests/go/list.sh`'s two builds at once and the module half, `make golang-smoke` (in `make test`) with `tests/go/compare.py`; the census runs the module half.
Surprise:  nothing in the kernel: the list printed the host's 30 lines on the first boot that got that far. The three failed runs before it were the smoke's own: FAT32's 34 MiB minimum for the test disk, busybox's `time` not taking `NAME=value`, and its `command -v` naming only the first program.
Learned:   the go command's lock files make a concurrent download a real flock test with no extra code; the module cache is read-only, so cleanups need `chmod -R u+w` first.
Suite:     test-par under KVM, 169 jobs: 168 passed; emu-demo-smoke on 4 CPUs failed at boot on the sleep selftest (a 100 ms sleep took 320 ms on the loaded host) and passes alone.
Next:      S04: the kernel built on Burrow, byte for byte.
Links:     W43, E36.F04

## 2026-12-04 — W43-S02: flock kept
Did:       `kernel/proc/flock.go` keeps whole-file locks with Linux's rules (owned by the description, keyed by device and inode, conversion not atomic, `EWOULDBLOCK`, `EINTR` restarted by `SA_RESTART`, apart from record locks); `flock_test.go`, `user/flocktest` on the host and in ports-smoke, busybox `flock` in busybox-smoke.
Surprise:  flocktest's first run failed on Linux, not on Burrow: a forked waiter inherits the holder's descriptor, so the parent's close was not the last one. Burrow's host test had no fork there and could not have shown it.
Learned:   run a new user test on the host's Linux before Burrow; Linux is the oracle for the test as much as for the kernel.
Suite:     test-par under KVM, 167 jobs: 165 passed; go-smoke failed on 1 and 4 CPUs because /bin/flocktest made the initrd 93 files and boot_to_go.txt still said 92; with the count bumped it passes alone.
Next:      S03: `go` on Burrow (the list in a smoke, two `go build`s on one cache).
Links:     W43, E36.F04

## 2026-12-04 — W43-S01: the Go toolchain and its census
Did:       `make go-toolchain` (the official go1.27.3, pinned, static, `build/go-root`, the GODATA ext2 disk at `/opt/go` with Burrow's `go.env` as the release's own), `/etc/profile`'s `/opt/go/bin`, `tests/go/list.sh`, `make go-census` with a cold kernel build (`TestCensusGoTools`: 54 calls, all served).
Surprise:  the census found nothing missing, and the first `go run` on Burrow failed at every link: the linker writes its output through a writable shared mapping, which Burrow had refused since W14 and put off in W33 (BUG-0150). With shared file mappings the list printed the host's lines at once; `go run hello.go` took 19.4 s cold and 1.9 warm under KVM on four CPUs, where the host takes 12.3 and 2.8.
Learned:   a census of calls cannot see a missing kind of an existing call (mmap's flags); one boot of the real workload finds it in a minute.
Suite:     test-par under KVM, 167 jobs: 163 passed; ports-smoke and desk-smoke failed on 1 and 4 CPUs because user/mmaptest still wanted ENODEV for a writable MAP_SHARED of a read-only descriptor; it now wants EACCES, as Linux, and both pass alone on 1 and 4.
Next:      S02: `flock` kept with Linux's rules.
Links:     W43, E36.F04, BUG-0150

## 2026-12-04 — W42 done: M42 in QEMU, USB tethering
Did:       the wave: every configuration read and chosen as Linux does, with CDC-ECM on a usbnet card (S01), cards joining and leaving the running stack with a lease each and routes by link (S02), RNDIS (S03), CDC-NCM against a fake device (S04), hot-plug (S05), `/sys/block` and util-linux's lsblk, blkid and findmnt (S06), and the M42 demo and bench in QEMU (S07).
Surprise:  how little the stack needed for hot-plug once cards could come and go (S05 changed only tests), and how much the xHCI's one-transfer-at-a-time pipe cost once a network card used it for minutes (BUG-0148). The phone itself had to wait: no cable to hand on the day.
Learned:   QEMU's usb-net, with set_link on a second card and device_del/device_add behind a hub, models a tethered phone well enough to find real bugs (BUG-0148, BUG-0149) before the phone is plugged in; the parts it cannot model (NCM, high speed, a phone's own subnet) are named in R-21.
Next:      the E73 with the user's Android phone when a cable turns up (REAL_HARDWARE.md); the next wave to be chosen with the user.
Links:     M42, E39, BUG-0147..0149, R-21

## 2026-12-03 — W42-S07: M42 in QEMU
Did:       `make tether-demo-smoke`: the all-programs stick on q35 from usb-storage with its e1000e's link cut and usb-net in RNDIS mode behind a hub, the phone: HTTPS, git clone, pip, npm and dbclient through it, the card pulled and plugged in again and git fetch, the cable back taking the route; e2fsck of the stick's root. `make tether-bench`: down and up through each card in one QEMU, budgets per ACCEL. ARCHITECTURE.md §7.27, NETWORKING.md's tethering section, REAL_HARDWARE.md's instructions for the phone, RISKS R-21.
Surprise:  usb-net moved 1.4 MB/s where S03 had measured 3.5 the same morning, and S03's own kernel, rebuilt, did the same: the code had not changed, the host's wake-up time had, because the xHCI ran one transfer at a time and every frame waited for the kernel's round trip (BUG-0148). With 8 queued each way: 7.2 MB/s down and 7.0 up. The first try stalled: the waiter for a TRB was set after the TRB, and a running endpoint finished it first. And a stick's root comes after the card, so the lease's DNS servers never reached /etc/resolv.conf (BUG-0149); the demo had passed only because QEMU's DNS server is the initrd's.
Learned:   a driver that waits for each transfer is as fast as the host wakes it; keep the device fed. A test passing on QEMU's defaults can hide a value that never got written: check the file, not the effect.
Suite:     `make ACCEL=kvm test-par`: 167 jobs, 135 passed; 32 failed while the host was busy (163 min wall: the sleep, irq and tick-rate selftests overslept, boots timed out, screens and a tone missed) and every one passed alone.
Next:      W42's exit; M42's real proof on the E73 with the user's Android phone (REAL_HARDWARE.md) is left open.
Links:     W42, E39, BUG-0148, BUG-0149

## 2026-12-03 — W42-S06: `/sys/block` and `lsblk`
Did:       `/sys/block` and its links from a snapshot of the disks rebuilt when one comes or goes, `/dev` block nodes with Linux's numbers, `/proc/partitions`, mounts named by their disk; util-linux 2.41.6's lsblk, blkid and findmnt on DEVDATA with a census; `make util-linux-smoke` compares them with the images read on the host.
Surprise:  a stick pulled from a root port was never released (only a hub's ports were), so it would have stayed in `/sys/block`; xhci's root-port watcher now releases it. Burrow's blkid finds a partition's place in its disk through `/sys` and prints `PART_ENTRY_*`, which the host's probe of an image at an offset cannot: the comparison takes them from sfdisk's table. The host has no passwordless root for loop devices, and findmnt says `fat32` for FAT.
Learned:   lsblk matches a mount point to its disk by mountinfo's major:minor, so naming the source is not enough; findmnt has no configure switch and comes only with every program configured.
Suite:     `make ACCEL=kvm test-par`: 165 jobs, 162 passed; dosbox-smoke, 86box-smoke and scummvm-smoke on one CPU failed under load (a screen, a tone, a timeout) and passed alone.
Next:      W42-S07, M42: a phone's tethering.
Links:     W42, E39

## 2026-12-03 — W42-S05: hot-plug
Did:       `usb-net-smoke`'s hot-plug boots for CDC-ECM and RNDIS: `usb-net` behind a hub, a `wget` loop, the card pulled and plugged into another port, then pulled during a download and plugged in again; a failed notification pipe now ends the card, so a pull warns once.
Surprise:  `jail-demo-smoke` on four CPUs failed for a third suite running, and it was not load: BUG-0147, a process's other threads stayed counted in its cgroup's pids after it ended (each `jail exec` leaked a few), fixed here. Otherwise nothing in the stack needed changing: S01's `lost`, S02's `RemoveCard` and the hub driver's detach already did it; the only surprises were the test's: the port's "disconnected" line races the card's leaving, musl says "Network unreachable", and busybox here has no `dmesg` (the console's does).
Learned:   as on Linux, pulling the card resets nothing: a new connection is refused at once, one in flight waits for its own timeout.
Suite:     `make ACCEL=kvm test-par`: 163 jobs, 162 passed; jail-demo-smoke on 4 CPUs failed (BUG-0147), and with the fix passed alone on one CPU and four (pids.current 8-9 where it had been 20-25).
Next:      W42-S06, `/sys/block` and `lsblk`.
Links:     W42, E39

## 2026-12-03 — W42-S04: CDC-NCM
Did:       `kernel/usb/ncm` (NTB parameters, NTH16 and NDP16 built at the device's divisor, remainder and alignment, received blocks split with every index checked), the NCM card on the usbnet core in NCM 1.0's set-up order, a `gatherer` that sends whatever is queued in one block; host tests against Linux's f_ncm descriptors.
Surprise:  `functional` hands back a descriptor without its length byte, so the capabilities byte was read one late and the filter and the 8-byte input size were never asked; the fake's order check caught it.
Learned:   gathering what is queued when the sender wakes batches under load and adds no latency when idle; Linux's 400 us timer is not needed for that.
Suite:     `make ACCEL=kvm test-par`: 163 jobs, 162 passed; jail-demo-smoke on 4 CPUs timed out under load and passed alone.
Next:      W42-S05, hot-plug.
Links:     W42, E39

## 2026-12-03 — W42-S03: RNDIS
Did:       `kernel/usb/rndis` (messages, the control channel, packet headers), the RNDIS card on the usbnet core for Linux's three class triples, a fake Android device in the host tests, `usb-net-smoke`'s RNDIS boots (kargs `usbnet=rndis`), `net-bench` on usb-net with budgets of its own.
Surprise:  the padding byte that ECM puts after a frame filling its last packet broke RNDIS on QEMU: QEMU read it as the start of the next message and lost the next frame, so TLS timed out and every fetch took a second; padding inside the message fixed it. And then fetches still took half a second: QEMU's user network, not the driver, answers a new connection only when its main loop wakes, which ECM's busy interrupt endpoint hid.
Learned:   trace before theorising: `-trace usb_xhci_xfer*` with `-msg timestamp=on` beside a `filter-dump` pcap showed the frames read at once and the host's answers late; a reader I wrote for a "QEMU sends no zero-length packet" theory made it slower and went.
Suite:     `make ACCEL=kvm test-par`: 163 jobs, 159 passed; mem-smoke, 86box-smoke and dosbox-smoke on 1 CPU and jail-demo-smoke on 4 failed under load (a sleep selftest overslept, a tone split, a screen, a timeout) and each passed alone.
Next:      W42-S04, CDC-NCM.
Links:     W42, E39

## 2026-12-03 — W42-S02: several cards, taken while running
Did:       cards join and leave the running stack with routes chosen per card (no link, no routes; wired 100 before USB 200), a DHCP lease and net.conf lines per card, rtnetlink's link, address and route notifications, `user/netmon`; usb-net-smoke's third boot moves the route from an e1000e to usb-net and back with `set_link`.
Surprise:  re-adding the cards' routes one by one left a moment with no default route, and a ping under traffic found it; one `SetRouteTable` closes it. And busybox has no `ip monitor`, hence netmon.
Learned:   two QEMU user networks can both hand out 10.0.2.15: the same address on two cards is fine for gVisor, and wget to the host works whichever card routes.
Suite:     `make ACCEL=kvm test-par`: 163 jobs, 162 passed; 86box-smoke on 4 CPUs heard its tone split by a stall under load and passed alone.
Next:      W42-S03, RNDIS.
Links:     W42, E39

## 2026-12-03 — W42-S01: configurations and CDC-ECM
Did:       every USB configuration read and chosen as Linux does (kargs `usbnet=rndis`), a USB network card over a framing (`kernel/usb/usbnet.go`), CDC-ECM, `make usb-net-smoke` with QEMU's `usb-net` as eth0.
Surprise:  QEMU's `-nic` cannot make a `usb-net` (it warns and makes nothing), so the first boot had no card at all; and xHCI's bulk transfers give up after 10 s, which a network card's quiet line would hit, hence `usb.Patient`.
Learned:   the rest of the stack needed nothing: a card that registers as eth0 before the network starts gets net-smoke's lease, fetches and served pages unchanged.
Suite:     test-par under KVM, 163 jobs on 4 and 1 CPUs: 162 passed; emu-demo-smoke on 1 CPU timed out in its 86Box boot under load and passed alone.
Next:      W42-S02, cards taken while running.
Links:     W42, E39

## 2026-12-03 — W41 done: M41, OCI containers and podman
Did:       the wave: podman 6.2 and its helpers on PODDATA (S01), extended attributes (S02), overlayfs and device nodes (S03), mount propagation (S04), Burrow's own OCI runtime `burrow-oci` (S05), nftables over gVisor's engine (S06), podman's networks (S07), user namespaces (S08), rootless podman (S09), and the M41 demo and bench (S10).
Surprise:  how much of Linux's container ABI real podman, conmon, netavark and pasta lean on, and how exactly: each slice met a handful of corners (netlink acks, vfork sharing, `TCP_INFO`, robust mutexes, `tcsetpgrp` without a terminal), each a one-line error in their logs and a Linux rule in the kernel.
Learned:   a runtime of our own over Linux's calls was the right size: podman needed no patch, and every gap was the kernel's to close. The slowest part of a container on Burrow is not Burrow but an emulated IDE disk under nested virtualisation.
Next:      W42, USB tethering, to be drafted with the user; lsblk on the radar for it.
Links:     M41, ADR-0019, BUG-0137..0146, R-20

## 2026-12-03 — W41-S10: M41
Did:       `make pod-demo-smoke`: root's, svc's and burrow's containers, published ports the host fetches, a client by name, every container's execs under its name in the verified audit log; `make pod-bench` against the host's podman; ADR-0019, CONTAINERS.md, ARCHITECTURE §7.26, R-20.
Surprise:  the demo was a census of its own: a dead podman's robust lock (BUG-0142), sleeps that took a tick (BUG-0143), catatonit taking the console's foreground and ending root's shell (BUG-0144), symlinks on reused ext2 blocks (BUG-0145), a container's file held in the kernel's memory (BUG-0146), and `splice`. And the slow pulls were the IDE disk, not the network: 171 s against 17 on virtio-blk.
Learned:   trace before fixing: `strace -c` pointed at 89,651 sleeps, but `strace -f -tt` showed the time went into the disk; the sleep fix was right and small, the disk was the cause.
Suite:     `make ACCEL=kvm test-par` on 4 and 1 CPUs: 157 of 161 jobs passed in 135 min (every job-control and terminal smoke on both); 86box-smoke (both), dosbox-smoke (1) and cache-demo-smoke (4, gedit warm slower than cold) failed under the host's load and passed alone.
Next:      W42 with the user.
Links:     W41, M41

## 2026-12-02 — W41-S09: rootless podman
Did:       burrow runs podman: login gives them a run directory and a delegated cgroup, their images live in their home, a container is root inside and burrow outside, pasta gives it a network through a new /dev/net/tun, a published port reaches the host, a memory limit holds in burrow's own cgroup, and `podman system reset` cleans up.
Surprise:  Each step met a missing piece of Linux: shared clone memory and descriptors (pasta's vfork child), a tmpfs root owned by the host's root, an ack after a netlink dump, `statfs` of a namespace file, sysfs asked the wrong thread's network, and `TCP_INFO`, whose failure pasta treats as a reset. podman 6 also reads one `storage.conf` for root and users, so a path in it is everyone's.
Learned:   pasta is a good census of a kernel's corners: it trusts Linux's exact behaviour (vfork sharing, netlink sequence numbers, TCP_INFO) and fails loudly where it differs, which made each gap quick to find with `--trace`.
Suite:     make ACCEL=kvm test-par: 159 jobs, 27 failed under the host's load (selftest sleeps over budget, boots past their first prompt's timeout, regress timeouts); alone 21 passed, then usb-smoke, 86box-smoke and dosbox-smoke on a second try. Two were real: strace-smoke's compare.py named every number equal to a pid, so `write(1, .., 12) = 12` became P1 once the traced program was pid 12 (now only where a pid stands); and pod-smoke on one CPU read `pids.max` as `max` inside a container, since burrow-oci's start wrote it after the exec (S05; the init now writes it with a raw write just before `execve`, `burrow-oci/pidslimit.go`). Then pod-smoke and oci-smoke pass on 1 and 4 CPUs.
Next:      S10, M41.
Links:     W41

## 2026-12-02 — W41-S08: user namespaces
Did:       Anyone may now make a user namespace: root inside, themselves outside. Maps are written once with Linux's rules, ids are translated wherever they cross, capabilities hold only inside, and every namespace part records its owner. `newuidmap` and `newgidmap` are on every ext2 root. `usernstest` passes the same 25 cases on the host's Linux and on Burrow, burrow's `unshare -r` and `-rm` work, and a jail's root gains nothing outside from a user namespace of its own.
Surprise:  Three escapes, each closed before it shipped: audit's control lines read the cred's effective capabilities, which a user namespace's root fills; `execve` honoured set-user-id bits inside a namespace, so a bind-mounted `/etc/passwd` and `su` would have made the kernel's root; and `setns`'s owner check skipped a part a jail lacks, which is the host's network or cgroup namespace.
Learned:   Keeping every id as the kernel's and translating only at the crossings (Linux's kuid) kept the change to the crossings: file systems, the page cache and the audit log never learned about namespaces.
Suite:     `make ACCEL=kvm test-par`: 159 jobs, 9 failed on a loaded host (120.5 min); go-smoke wanted the initrd's new file counted, and jail-demo-smoke was the demo's own flaw: work's pid 1 was a `sleep` that never reaped the fork bomb's orphans, so `jailescape` met `pids.max` (now a shell that reaps, from `/etc/init.sh`, and a bounded wait for room); both pass alone on 1 and 4 CPUs, as do the other seven (dosbox on 1 and 4, virtio, reboot, 86box, emu-demo).
Next:      S09, rootless podman.
Links:     W41

## 2026-12-01 — W41-S07: podman's networks
Did:       podman's bridge networks work with netavark's nftables driver and aardvark-dns, unchanged: containers on the default network and a second one reach each other by name and the host through the masquerade, a published port is fetched by the host through QEMU's forward, host and none networks, an internal network cut off from outside, and nothing left behind by `podman network rm`. `make pod-smoke` has a third boot for it.
Surprise:  Linux keeps a network namespace per thread and podman depends on it: it unshares on a locked thread that then dies, so Burrow's per-process namespaces moved all of podman into the container's network (`proc/threadnet.go` gives a thread its own). gVisor's nftables lacked plain sets, marks and `ct mark`, kept `__set%d` as a name and looked a batch's set ids up as handles (patched in `kernel/vendor-patches`). And glibc in a container found two old gaps: its loader through `/lib64` at "/" (BUG-0140) and overlay files with no `ReadAt` (BUG-0141).
Learned:   Logging gVisor's refusals (`[nft]` lines) turned "Not supported" from nft into the exact expression each time; the thread-level namespace was only visible by logging which tid bound which namespace.
Suite:     make ACCEL=kvm test-par: 159 jobs, 24 failed on a loaded host (131 min); 21 passed alone, and the other three found two faults in this slice's thread namespaces, fixed before the commit: /proc/<pid>/ns shows the leader thread's (oci-smoke's linux_ns_path), and a process's exit and execve give up its threads' own namespaces (jail-demo-smoke: a jail exec's join kept web's namespace and its veth alive); then jail-demo and oci-smoke on 1 and 4 CPUs, jail-, pod- and svc-smoke pass.
Next:      S08, user namespaces.
Links:     W41, BUG-0140, BUG-0141

## 2026-12-01 — W41-S06: nftables
Did:       `nft` works on Burrow: `NETLINK_NETFILTER` sockets answered by gVisor's own nftables on every network namespace's stack, the message handling adapted from gVisor's sentry, `/proc/sys/net` per namespace. `make nft-smoke` runs one script on the host and on Burrow: three namespaces on veth, a ruleset with a verdict map, DNAT, masquerade and conntrack, its JSON round trip, a refused batch; Burrow's 37 lines are the host's.
Surprise:  Most of the work was found by comparing with Linux, not written: gVisor's nftables dumps tables and chains in map order, sends GETGEN's numbers in host order and cannot dump its nat expression at all (so `nft -j -f` refused its own listing); its safecopy, under `syserr`, panics at start unless `rt_sigaction` returns the runtime's handler (BUG-0138); and every veth had read as up since W39, so busybox `ip link set up` was a no-op (BUG-0139).
Learned:   Running the same script on the host first turns every difference into a named line; the namespaces' own plumbing (BUG-0139) failed before any rule was loaded, which a pre-rule fetch showed at once.
Suite:     `make ACCEL=kvm test-par`: 159 jobs, 3 failed (115.6 min): `4/virtio-smoke` (busybox httpd slow to restart under load in net-serve), `1/86box-smoke` (checkwav) and `4/gcc-smoke` (the sleep selftest overslept on a busy host); all three passed alone.
Next:      S07, podman's networks.
Links:     W41, BUG-0138, BUG-0139

## 2026-12-01 — W41-S05: burrow-oci
Did:       Burrow's own OCI runtime, `burrow-oci`, and podman running containers through it: removed and detached runs, a terminal, exec, logs, stop, capabilities dropped, a seccomp profile, memory and pids limits. runtime-tools' validation programs run on Burrow in `make oci-smoke`: 3187 of 3259 cases pass, the rest named.
Surprise:  The kernel, not the runtime, was most of the work: conmon needed a subreaper and SIGCHLD from a signalfd (BUG-0137: Burrow dropped a blocked, default-ignored signal), podman `O_PATH`, every container 1048576 descriptors where Burrow had a fixed 256. Go restores its own start-up `RLIMIT_NOFILE` in `syscall.Exec` unless the limit is set through `syscall.Setrlimit`. A static glibc refuses to start on a kernel whose release reads `0.41`.
Learned:   Booting `podman run` again after each fix found the gaps in the order a real container meets them; runtime-tools then found the details podman never looks at (device numbers, mountinfo's order, hooks after a changed config).
Suite:     `make ACCEL=kvm test-par`: 157 jobs, 7 failed (114.8 min). usb-smoke, storage-smoke (the irq selftest's one-shots under load), 86box-smoke (checkwav), dosbox-smoke and emu-demo-smoke passed alone; pod-smoke failed on both: a line typed after `podman run -it` reached the terminal before podman gave it back (now typed on the same line), and `--pids-limit 5` refused the Go init a thread (pids.max now written by `start` after the process's `execve`); pod-smoke and oci-smoke then passed on 4 and 1 CPUs.
Next:      S06, nftables.
Links:     W41, BUG-0137

## 2026-12-01 — W41-S04: mount propagation
Did:       Shared subtrees in `kernel/vfs` (`propagate.go`, `spread.go`): peer groups, slaves, private and unbindable mounts, mounts and unmounts carried as trees to peers and slaves in every mount namespace, `mountinfo`'s fields, and four new `mounttest` cases that pass on the host's Linux and on Burrow.
Surprise:  The four cases need no real root on Linux: in `unshare -rm` they pass while W39's older cases (nodev, proc, a set-user-id copy) do not, so ports-smoke now runs them on a host without sudo. A recursive make-rslave of `/` must reach mounts by place too: a mount made before `/` has no parent.
Learned:   Carrying a recursive bind as one tree, not mount by mount, is what keeps its submounts from being copied back to the source's peers; Linux attaches the whole tree first for the same reason.
Suite:     `make ACCEL=kvm test-par`: 155 jobs, 3 failed, 93.4 min: `1/emu-demo-smoke` read a go-unix.img another job was rewriting (the loader's kernel CRC mismatch), `1/go-smoke`'s irq selftest took 163 ms for its one-shots on one busy CPU, and `1/dosbox-smoke`'s screen missed a pixel; all three passed alone on one CPU.
Next:      S05, burrow-oci.
Links:     W41

## 2026-12-01 — W41-S03: overlayfs
Did:       `kernel/fs/overlay` and `mount -t overlay`, device nodes (whiteouts are character devices 0/0) on memfs and ext2 with `mknod`, `user/overlaytest`, and podman on its overlay driver: alpine pulled, a container created and mounted in pod-smoke.
Surprise:  Linux agreed with the host tests' table on every case overlaytest tried but one: Linux 6.6 lists `user.overlay.*` through a `userxattr` overlay while refusing to read it. podman's own needs were small: `CONTAINERS_POLICY_JSON` and a `/var/tmp`. `ext2.freeData` would have freed a device node's number as a block.
Learned:   Writing the overlay over an interface the VFS already met (`Tree`) let one package run on memfs in the host tests and on the mounter's own view in the kernel; checking each rule on the host's Linux first settled every question of what an overlay should do.
Suite:     `make ACCEL=kvm test-par`: 155 jobs, 8 failed, 85.7 min: BUG-0120's gc_stress in seven one-CPU jobs (`dev-smoke`, `storage-smoke`, `virtio-smoke`, `usb-smoke`, `cache-demo-smoke`, `amiberry-smoke`, `mesa-smoke`; heaps of 131 to 143 MiB), which then got its fix, and `1/86box-smoke`'s Pentium timed out; all eight passed alone on one CPU with the fix (and S04's first kernel code in the tree).
Next:      S04, mount propagation.
Links:     W41, PIT-172

## 2026-12-01 — W41-S02: extended attributes
Did:       The twelve xattr calls over `fsattr.Xattrer`: ext2 keeps attributes in the inode's extra space or a refcounted attribute block, memfs per node; Linux's namespace and permission checks; `user/xattrtest` on the host and in ports- and dev-smoke.
Surprise:  e2fsprogs 1.47 gives even an 8 MiB volume 256-byte inodes, so a "block" test had its attribute in the inode and no block to share. Linux answers `listxattr` with an empty list on a file system without attributes, not EOPNOTSUPP: W29's stub said EOPNOTSUPP. An edit through a heredoc turned xattrtest's `\n` into a line break, and the failed build sank S01's reruns, which build from the same tree.
Learned:   Writing all attributes to one place (the inode when they fit, else a block) keeps the code small and both Linux's ext2 and e2fsck content.
Suite:     `make ACCEL=kvm test-par` (with S03's overlay kernel code in the tree, not yet in a smoke): 155 jobs, 8 failed, 87.8 min: `go-smoke` on both CPU counts wanted the initrd's old file count (xattrtest and overlaytest: 90 files; passed alone after the line was updated), BUG-0120's gc_stress in `1/x11-smoke`, `1/dev-smoke`, `1/nic-smoke`, `1/sdl-smoke` and `1/virtio-smoke`, and `1/emu-demo-smoke`'s 86Box half timed out; all passed alone (virtio-smoke after a second gc_stress, sdl-smoke after dwm missed its quit chord sent the moment sdltest left).
Next:      S03, overlayfs.
Links:     W41

## 2026-12-01 — W41-S01: the ports and their census
Did:       `make podman` (podman 6.2.1, conmon, netavark, aardvark-dns, catatonit, passt and nft, static, on the ext2 PODDATA disk), `burrow-oci`'s first lines, `make pod-images` and the test registry, `make pod-census`, and the kernel calls podman's first boots asked for (`signalfd`, `close_range`, `get_robust_list`, `capget`'s probe, `statfs` magics, `/proc`'s user namespace files and links); `make pod-smoke`.
Surprise:  netavark 2.0 dropped `iptables` (the user chose podman 6.2 over nftables), and gVisor already has an nftables engine and its netlink handler. The host could not run a container: no passwordless sudo, and WSL gives a user no cgroup, so the census stops at runc and the rest is found on Burrow. podman's `buildInfo` must be a timestamp; podman with no `seccomp` tag refuses every run. aardvark-dns calls `close_range` through a crate binding musl's `libc` lacks.
Learned:   Burrow's "unimplemented syscall" lines were the second census: each first boot named the next call.
Suite:     `make ACCEL=kvm test-par`: 155 jobs, 4 failed, 88.5 min: `1/storage-smoke` (a selftest's sleep over its 110 ms), `1/virtio-smoke` (BUG-0120 again: gc_stress at 143 MiB) and `1/cache-demo-smoke` (a hang on one CPU) passed alone; `4/audit-ship-smoke` failed alone three times at one place, BUG-0135, whose cause it found (auditshipd's cursor at the last line written; fixed after this slice).
Next:      S02, extended attributes.
Links:     W41, PIT-171, PIT-175

## 2026-12-01 — W40: the owner's own stick
Did:       `make usb-mine` (`build/burrow-mine-usb.img`: the all-programs stick with a `--player` root, EMUDATA and the owner's USERROMS with `nvr/` and `whd/` theirs to write), the owner's Amiga games on it: three from ADFs (Chuck Rock II, Gods, Superfrog) and seven WHDLoad installs (Body Blows AGA, Dungeon Master, Elvira I and II, Eye of the Beholder I and II, Waxworks), each a configuration `amiberry-run` finds in `/opt/roms/amiga`, WHDLoad from whdload.de, skick's RTBs and XPK from Aminet; all ten boot. The USERROMS disk is 512 MiB and made again when anything below the folder changes; a failed build no longer leaves its half-written image.
Surprise:  booted from the stick on q35, which has no sound card, Amiberry aborted: `SDL_AUDIODRIVER=dsp` alone makes `SDL_Init` fail without `/dev/dsp` (now `dsp,dummy`: silent). XPK's catalogs carry Latin-1 file names, which `mkext2.py` could not write (now byte for byte). Chuck Rock II's two disk images were named the other way round (the boot block says which). WHDLoad wants Kickstart 3.1 40.68 exactly: the owner dumped one from a chip.
Learned:   a machine without a sound card is a real PC's case too; the smokes all have one.
Next:      the next wave, to be decided with the user.
Links:     W40, ADR-0018

## 2026-12-01 — W40 done: M40, SDL and emulators
Did:       the wave: SDL2 in X (S01) and on the console through `burrowfb` (S02), pads through evdev, joydev, uinput and USB HID (S03), Chocolate Doom and OpenTyrian (S04), Mesa's llvmpipe (S05), DOSBox Staging (S06), ScummVM (S07), Amiberry on AROS (S08), 86Box with the user's own ROMs on a disk of their own (S09), and the M40 demo and bench (S10).
Surprise:  the ports needed little of the kernel: `mmap` hints, `sched_setscheduler`, the pad devices, and at the end the devices' groups, without which no user could play on the console. What cost most was firmware: no free VGA BIOS for 86Box, so the user's own ROMs became a disk that never leaves their machine.
Learned:   Linux's interfaces again paid for themselves: SDL, DOSBox, 86Box and Amiberry found pads, sound and the screen with one Burrow-only SDL driver. The console is faster than X for SDL (783 against 303 fps in Chocolate Doom's timedemo).
Next:      the user's own USB stick with every program and their ROMs; then the next wave, to be decided with the user (W41 OCI and podman pencilled in).
Links:     M40, ADR-0018, PIT-166..170, R-19

## 2026-12-01 — W40-S10: M40
Did:       `make emu-demo-smoke` (burrow, put in `video` and `input` by root, plays Chocolate Doom, DOSBox Staging with a uinput pad, ScummVM, Amiberry's JIT and glxgears in one dwm session, then Chocolate Doom by a pad and DOSBox on the console; a second boot plays 86Box with the user's ROMs), devfs's device groups, `padtest` on EMUDATA, `make emu-bench` with `spin.asm`; ARCHITECTURE.md §7.25, ADR-0018, GAMES.md, R-19.
Surprise:  as burrow, nothing could open `/dev/fb0`, the event devices or `/dev/uinput`: every SDL smoke so far ran as root. devfs now gives them Linux's groups. Chocolate Doom's timedemo waited in an X message box when its output went to a pipe (`-nogui`). `padtest` was only in the initrd, which an ext2 root hides. And a test that depends on the date: OpenTyrian's Christmas question on 1 December.
Learned:   the console beats X for SDL by 2.6 times in the timedemo; X's software path, not llvmpipe or the emulators, is the slow part of a windowed game.
Suite:     `make ACCEL=kvm test-par`: 153 jobs, 3 failed, 90.5 min. `sdl-games-smoke` failed on both CPU counts because it was 1 December: OpenTyrian asks whether to activate Christmas before its title, and the boot had the host's date (now `FIXED_RTC`, as the dev and busybox smokes have); `1/emu-demo-smoke` heard DOSBox's tones and then other programs' notes at 440 Hz, which the `tone` check (one program's file) refuses (checkwav.py's new `tone-among`), its 86Box boot's Sound Blaster came out in pieces on one CPU (86box-smoke keeps the tone check; the demo hears a sound), and a slow FreeDOS boot matched a scrolling line (the keys look again after 10 s). All passed alone after: sdl-games on 4 and 1 CPUs, emu-demo on 1 and 4.
Next:      W40 done; the user's USB image.
Links:     W40, ADR-0018

## 2026-11-30 — W40-S09: 86Box
Did:       `make 86box` (86Box 6.0's SDL front end with FAudio and libsndfile, SLiRP refused, the dynarec marked for W^X), the user's own ROMs on a disk of their own (`USER_ROMS`, `make pc-roms`, `make user-roms`, the USERROMS label at `/opt/roms`), eight 86Box machines from an 8088 to a Pentium and the user's Deca-Tiny-OS, four FreeDOS floppies, CMOS kept per machine, Amiberry on the user's four Kickstarts, `sb2tone.asm`, 86Box in `make sdl-census`, `make 86box-smoke`.
Surprise:  86Box's plain VGA reads IBM's BIOS 8 KiB into its file, and the LGPL VGABIOS (the Bochs PCI build) never drew a frame on it however loaded, on an 8088, a V20 or a 286: so no free BIOS gives a free PC with a screen, and the user chose their own ROMs on a disk that never leaves their machine. Old BIOSes boot only the drives they knew (the XT 720 KB, the PC1640 360 KB, the AT and the 1990 AMI boards 1.2 MB), and every AT-class BIOS stops at an empty CMOS: the IBM AT's has no setup in ROM, so the build writes its 64 bytes (512 KiB: more needs a memory card in 86Box); AMI's checksum covers more than the standard bytes, so its CMOS is what its own setup wrote, kept in the user's `nvr/`. `86box-run` first began `#!/bin/sh`, which on Burrow is `user/sh.c`, not a script shell. dwm floats 86Box's fixed-size window and a guest's mode change left it hanging off the screen's left edge; SDL's own centring put it off the screen altogether, so 86Box starts fullscreen. The user's `kick35.rom` is Amiga Technologies' 40.071 with the A4000T's SCSI: black on an A1200, its insert-disk screen on an A4000T.
Learned:   A Windows Python writes cp1252 without `encoding='utf-8'` (the Makefile's `§` became 0xA7). 86Box's monitor (`screenshot`, `exit` on a pty) shows whether a guest draws frames at all: none meant the VGA BIOS never set a mode.
Suite:     `make ACCEL=kvm test-par`: 151 jobs, 0 failed, 87.9 min (86box-smoke with the user's ROMs on both 4 and 1 CPUs).
Next:      S10, the M40 demo; then the user's USB image with their ROMs.
Links:     W40

## 2026-11-30 — W40-S08: Amiberry and AROS
Did:       `make amiberry` (Amiberry 7.1.1 with FLAC and mpg123, AROS's m68k Live CD system unpacked by `scripts/isoextract.py`), `mmap` address hints, `MAP_FIXED_NOREPLACE` and `MAP_32BIT` (`kernel/proc/mmaphint.go`), relative mouse mode in burrowfb, Amiberry in `make sdl-census`, `make amiberry-smoke`.
Surprise:  Burrow ignored `mmap` hints, and Amiberry reserves the Amiga's memory with them below 4 GiB; the next-free search also looked only at a range's first page (now all of it, `busyEnd`). AROS's nightly boot floppy wants the Live CD, and the 2025 ROMs Amiberry ships crash the 2026 system; the Live CD's own ROMs boot it. Wanderer needs an FPU, and fails opening a drawer on a 68020, 68030 and 68040 alike, on the host too, so the smoke opens a Shell from its menu. Amiberry sizes its reservation from the RAM, so a 1 GiB guest leaves Zorro III memory outside it and the JIT faults. Amiberry runs `wget` for WHDLoad files and `cp` through `system()` unless their folders exist, asks SDL only for an accelerated renderer, and captures the mouse only in a focused window: on the console it runs fullscreen. Its standard output is block-buffered on a pipe, so the smoke reads its log from a file after each run. QEMU's `mouse_move` goes to the tablet when there is one, so this smoke has none.
Learned:   An emulated Amiga wants a relative mouse: after the capture click a PS/2 move of (dx, dy) moves the pointer (dx, 2dy) on the screen. `CPU=..., JIT=` in Amiberry's log tells the interpreter from the JIT; "JIT: Installing" appears either way.
Suite:     `make ACCEL=kvm test-par`: 149 jobs, 13 failed, 109.8 min, on a host shared with a transcription that held half its CPUs for the first hour: eight boots failed the Go kernel's timing self-tests (sleep 111-120 ms against 100-110), `cache-demo-smoke` went over its warm budgets, `qt-smoke` timed out twice, `mesa-smoke` lost its emu-data.img to a build writing the tree beside it, and `1/amiberry-smoke` typed into AROS's Shell before it read keys (the keys now wait 4 s and then for echo's answer); all 13 passed alone, one at a time, `1/amiberry-smoke` with the new waits.
Next:      S09, 86Box.
Links:     W40

## 2026-11-30 — W40-S07: ScummVM
Did:       `make scummvm` (ScummVM 2026.4.0 with two engines, libvorbis, Beneath a Steel Sky's CD and Flight of the Amazon Queen's floppy freeware releases), ScummVM in `make sdl-census`, `make scummvm-smoke`.
Surprise:  Both of FOTAQ's talkie releases are MP3 inside (the `queen.1c` header's compression byte), so the floppy release it is. Exploratory boots run by hand outside make lost `ACCEL=kvm` and `SMP=4`: on TCG FOTAQ sat on its copyright screen and Ctrl-Q seemed not to quit, both only slowness. On the console burrowfb draws the game one pixel up and left of where X puts it in its window.
Learned:   ScummVM's launcher takes a game's first letter and Enter, so a smoke needs no launcher pixels to start a game; `keyuntil esc` with a pixel of the first room skips an intro of any length.
Suite:     `make ACCEL=kvm test-par`: 147 jobs, 2 failed, 75.1 min: `4/audit-ship-smoke` (BUG-0135 again: the collector's copy out of order under the load) and `1/devices-smoke` (BUG-0120 again: gc_stress at 143 MiB), both passed alone; scummvm-smoke passed on both CPU counts.
Next:      S08, Amiberry and AROS.
Links:     W40, PIT-169

## 2026-11-30 — W40-S06: DOSBox Staging
Did:       `make dosbox` (DOSBox Staging 0.83.1 with eight libraries it needed, FreeDOS's TREE and MEM, three DOS programs of our own), DOSBox in `make sdl-census`, `make dosbox-smoke`.
Surprise:  0.83 still ships meson files, but they are stale, and its CMake insists on ALSA, Munt and FluidSynth; two small patches and a FluidSynth without glib. W^X caught DOSBox's dynamic core as PIT-166 expected, but only its first map: the core already flips each page between writable and executable, so one line keeps the recompiler. The game port read a press before the pad made one: presses from before DOSBox's window opened reach it as it starts, so `joy.com` lets 3 s pass first.
Learned:   DOSBox's own log on standard output is the easiest way to follow it from a smoke (its mode changes are logged); a DOS program reports back through a file on the mounted directory.
Suite:     `make ACCEL=kvm test-par`: 145 jobs, 0 failed (dosbox-smoke on both CPU counts), 74.2 min.
Next:      S07, ScummVM.
Links:     W40, PIT-166, PIT-169

## 2026-11-30 — W40-S05: Mesa's software OpenGL
Did:       `make mesa` (LLVM 22's X86 back end for musl, Mesa 26.2 with llvmpipe and softpipe behind GLX over Xlib, GLU, glxinfo, glxgears), SDL with GLX, sdltest through SDL's OpenGL renderer, `sched_setscheduler`/`sched_setparam`, `make mesa-smoke`, `make mesa-bench`, sendkeys' `keyuntil`.
Surprise:  W^X caught Mesa on the first boot, as PIT-166 said it might, but not LLVM: LLVM's JIT writes and then makes code read-execute, while Mesa's old SSE vertex translator keeps a 10 MiB heap mapped writable and executable at once; one line of a patch picks the generic translator. The build was the rest: LLVM's host tablegen built with the cross compiler from the environment, Mesa wanting libxshmfence and bison for a GLX that uses neither, mesa-demos wanting libglvnd's glx.pc. And once SDL had OpenGL, the games smoke lost an Esc now and then while Doom was still loading.
Learned:   llvmpipe on four CPUs under KVM draws glxgears at a third of the host's rate (227 against 672 frames a second), drawn into Xorg's framebuffer through Xlib; a smoke that drives a game must expect a key to be dropped while the game is busy and press it again.
Suite:     `make ACCEL=kvm test-par`: 143 jobs, 0 failed, 73.1 min.
Next:      S06, DOSBox Staging.
Links:     W40, PIT-166

## 2026-11-29 — W40-S04: SDL games
Did:       `make sdl-games` (Chocolate Doom 3.1.1 with Freedoom and its OPL music, OpenTyrian 2.1 with Tyrian's freeware data; `scripts/sdl-games.sh`, launchers `cdoom` and `tyrian`, Doom's configs in `user/emu/doom`), `padtest play` with steps, both games in the SDL census, `make sdl-games-smoke`.
Surprise:  every snag was in the games' setup, none in Burrow: a launcher on `#!/bin/sh` ran Burrow's own small shell, which waited on its input; Chocolate Doom's quit sat on its ENDOOM screen waiting for a key (it looked like a spin: SDL's subsystems going up and down for each poll), and it looks for a gamepad only with `use_joystick 1` and a GUID set; SDL2_mixer's CMake file named `/opt/emu/lib` on the build machine; OpenTyrian's intro eats a variable number of Enters, so the smoke waits for each menu's pixels.
Learned:   E1M1's first frame is the same whether reached by keys in X or by a gamepad on the console, so one set of pixels checks both drivers.
Suite:     `make ACCEL=kvm test-par`: 141 of 141 jobs passed (sdl-games-smoke on both CPU counts), 72.7 min; the five jobs that failed under load in S03's run all passed.
Next:      S05, Mesa's software OpenGL.
Links:     W40

## 2026-11-29 — W40-S03: gamepads
Did:       run-time input devices (`kernel/evdev/pad.go`), joydev (`joydev.go`), `/dev/uinput` (`uinput.go`), a registry that names them and tells inotify (`cmd/kernel/inputs.go`, devfs's `Unregister`, `proc.System.DeviceNode`), a HID report descriptor parser and Linux's hid-input mapping for USB gamepads and joysticks (`kernel/usb/report.go`, `padmap.go`, `pad.go`); `user/padtest` in ports-smoke; sdltest opens game controllers, and sdl-smoke's second boot plugs a uinput pad in under it.
Surprise:  two Linux details padtest found by running the same checks on the host first: joydev's INIT events describe the state at the first read, not at the open, and a removed device's readers get ENODEV before any events still queued. WSL's kernel has uinput and evdev but no joydev and no udev, so the host run takes devtmpfs's nodes in a mount namespace of its own and skips the js half.
Learned:   SDL without udev needed nothing from Burrow but inotify on `/dev/input`, which W31 had; making the kernel raise IN_CREATE for nodes no process made was the only new piece.
Suite:     `make ACCEL=kvm test-par`: 134 of 139 jobs passed, in 82.8 min against the usual 70 (the host was slower throughout). sdl-smoke on one CPU (dwm missed Alt+Shift+Q after sdltest quit), qt-x11-smoke (no qtdemo window), and python-net-smoke, unix-desktop-smoke and debug-demo-smoke on four (hung) failed; each passed alone (`SMP=1 make ACCEL=kvm sdl-smoke`, `make ACCEL=kvm qt-x11-smoke python-net-smoke unix-desktop-smoke debug-demo-smoke` one at a time). Three of the five use no input device, so the load, not the pads, is the suspect; the next slice's suite checks again.
Next:      S04, SDL games.
Links:     W40, PIT-168

## 2026-11-29 — W40-S02: SDL on the console
Did:       `burrowfb`, a video driver of Burrow's in SDL (`user/emu/sdl/SDL_burrowfb.c`, `burrowfb.patch`: registered after X11, and SDL's evdev code finds devices without udev by scanning `/dev/input`); `sdl-smoke`'s console half and a second boot at 1280x1024 with a padded pitch.
Surprise:  it worked on the first boot: video, keys, the tablet's absolute clicks (a window at the top-left corner keeps screen and window coordinates the same, which is what SDL's evdev assumes) and the console's return even after a SIGKILL, all from W11's and W14's devices as they were. The one gap was in SDL: without udev its evdev code has a "scan like a caveman" TODO and finds nothing.
Learned:   a framebuffer driver for SDL is two hundred lines when the kernel already behaves like Linux's fbdev and evdev; the work is in deciding where a window sits.
Suite:     `make ACCEL=kvm test-par`: 138 of 139 jobs passed (sdl-smoke with its second boot on both CPU counts). jail-demo-smoke on one CPU timed out waiting for web after svc restarted it (its wget to 10.99.0.2 timed out under the suite's load); it passed alone, `SMP=1 make ACCEL=kvm jail-demo-smoke`.
Next:      S03, gamepads.
Links:     W40, PIT-167

## 2026-11-29 — W40-S01: SDL2 on X11 and OSS
Did:       `make sdl` (SDL2 2.32 with X11 and OSS, SDL2_mixer, _net, _image and _ttf, the X client libraries again under `/opt/emu`; `scripts/sdl.sh`, `emu-build.sh`, `sdl-libs.sh`), the ext2 `EMUDATA` disk at `/opt/emu` with `emu.env`, `user/emu/sdltest.c`, `make sdl-census` (44 calls, all served), `make sdl-smoke`.
Surprise:  Burrow needed nothing: sdltest drew, took a key and a tablet click and played its tone on the first boot. The time went to the build: SDL builds its tests only against its static library, CMake gave the installed tests no rpath, `pkg-config --libs sdl2` names the staging tree in its rpath, and under `env -i` an SDL window has no `WM_NAME`, so the census looks for it by class.
Learned:   linking SDL to libX11 rather than letting it `dlopen` it keeps musl's loader on the library's own rpath; every later port on EMUDATA gets that for free.
Suite:     `make ACCEL=kvm test-par`: 139 of 139 jobs passed (sdl-smoke on both CPU counts), 70.6 min.
Next:      S02, SDL on the console.
Links:     W40, PIT-169

## 2026-11-29 — W39 done: M39, jails
Did:       the wave: `mount(2)`, `umount2` and `chroot` (S01), one `Jail` with mount, UTS and IPC namespaces, `unshare`, `setns` and `pivot_root` (S02), pid namespaces (S03), cgroup v2's `pids` and `memory` (S04) and `cpu` in the nucleus (S05), network namespaces with veth (S06), a bridge, NAT and the `jail` tool (S07), and the M39 demo and bench (S08).
Surprise:  the parts mostly worked the first time they met; what broke was older. busybox httpd's children were never reaped under a process ignoring SIGCHLD (BUG-0136), auditshipd's cursor is still open (BUG-0135), and svc's restart of a jail killed with `kill -9` found its cgroup and port forward still there.
Learned:   one `Jail` with Linux's interfaces as views kept every check in one place, and Linux's own tools (busybox `unshare`, `nsenter`, `ip`, the test programs run on the host's Linux as root) were the tests again. A jail costs nothing a single boot can see under KVM (getpid 8.3 us inside, 8.7 outside).
Next:      the next wave, to be decided with the user (named in this wave: OCI containers with podman, user namespaces and propagation; then trusted boot).
Links:     M39, ADR-0017, BUG-0135, BUG-0136, PIT-161..165, R-18

## 2026-11-29 — W39-S08: M39
Did:       `make jail-demo-smoke` (two jails under svc: `web` reached from the host and from `work`, `work` held to a quarter of a CPU and its `pids.max`, a memory hog in `web` killed alone, `user/jailescape` refused nine times, svc's restart, every refusal recorded with its jail), audit's `subj.jail`, `make jail-bench`; ARCHITECTURE.md §7.24, ADR-0017, JAILS.md, R-18.
Surprise:  the demo's own scripts were the bugs: a `pgrep -f` that matched `jail run` too left a cgroup and a forward behind for svc's next run (now cleared by `jail run`), ash gives up a `-c` script at the first fork `pids.max` refuses, so the bomb is checked by `pids.events`, and musl's `settimeofday` is `clock_settime`.
Learned:   naming the jail in the subject took one field; the records were already there, with the key as a list.
Suite:     `make ACCEL=kvm test-par`: 137 of 137 jobs passed (jail-demo-smoke on both CPU counts), 69.7 min.
Next:      W39 done.
Links:     W39, M39, ADR-0017, R-18

## 2026-11-29 — W39-S07: a bridge, NAT and the jail tool
Did:       a learning bridge and NAT on gVisor's iptables (`kernel/netstack/bridge.go`, `nat.go`), rtnetlink's `bridge` kind and `IFLA_MASTER`, Burrow's NAT call 0x4012, the `jail` tool (`user/go/root/jail`: run, list, exec, stop), svc's `jail` key, busybox's `ip`; `make jail-smoke`.
Surprise:  the bridge and NAT host test passed at once (masquerade out, a forward in), and so did the first jail-smoke boot's jail checks; what it showed instead was a bug of every Burrow so far: busybox httpd ignores SIGCHLD, and its children stayed zombies (BUG-0136). busybox's `ip` needed the UAPI headers its build had never been given, then `SIOCGIFTXQLEN`.
Learned:   making each namespace a whole gVisor stack paid off again: forwarding, conntrack and masquerade were gVisor's, and the bridge was a hundred lines of Go between channel endpoints.
Suite:     `make ACCEL=kvm test-par`: 134 of 135 jobs passed (jail-smoke on both CPU counts). cache-demo-smoke on one CPU read the 1 GiB file warm only 1.3 times faster than cold under the suite's load (it wants 1.5); it passed alone at 2.3x, `SMP=1 make ACCEL=kvm cache-demo-smoke`.
Next:      S08, M39.
Links:     W39, BUG-0136, PIT-162, PIT-165

## 2026-11-29 — W39-S06: network namespaces and veth
Did:       network namespaces as gVisor stacks of their own (`kernel/proc/netns.go`), veth pairs (`kernel/netstack/veth.go`), rtnetlink's changes and the interface-flag ioctls (`netlinkset.go`); `user/netnstest` in ports-smoke.
Surprise:  a veth end moved to a second stack carried nothing: gVisor closes a NIC's link endpoint when the NIC is removed, so each attach now makes a new one (the host test found it before any boot). Otherwise netnstest passed on Linux and on Burrow at the first try.
Learned:   the stack was reached in only three places (socket creation, netlink, the ioctls), so a namespace's stack was a matter of asking the caller's jail; the work was in netlink's message shapes, which netnstest builds by hand so the same bytes are checked against Linux.
Suite:     `make ACCEL=kvm test-par`: 132 of 133 jobs passed. storage-smoke on 4 CPUs lost a line typed into kilo under load (as in W38-S05); it passed alone, `SMP=4 make ACCEL=kvm storage-smoke`.
Next:      S07, a bridge, NAT and the jail tool.
Links:     W39, PIT-165

## 2026-11-29 — W39-S05: cgroup v2's cpu controller
Did:       cpu groups in the nucleus (`nucleus/cgsched.c`, pure; `sched_pick.c` compares a grouped thread by its group's weighted virtual run time and skips a throttled group; `cgcalls.c`, `nu_cgroup_*` 0x1033-0x1036), Go's half (`arch/amd64/cgsched.go`, `kernel/proc/cgcpu.go`: a nucleus slot per group that uses cpu, threads placed as they start and move); ktest suite `cgsched`, `user/cputest` in ports-smoke.
Surprise:  the first ktest hung in `cgroup_move`: `thread_find` takes the scheduler's lock itself, and the call held it already. And cputest's first form pinned two spinners to CPU 0 with `sched_setaffinity`, which Burrow keeps without applying, so on four CPUs each had a CPU to itself (150 : 150 ticks); it now runs a spinner per CPU in each group.
Learned:   making a group one entity beside the ungrouped threads, rather than weighing each thread, was a change to the pick's key alone: 1:3.06 in the ktest and 1:3.05 between real processes, and a quarter quota held to 25%.
Suite:     `make ACCEL=kvm test-par`: all 133 jobs passed (67.5 min); ktest's `cgsched` on both CPU counts.
Next:      S06, network namespaces and veth.
Links:     W39, PIT-163

## 2026-11-29 — W39-S04: cgroup v2's pids and memory
Did:       `kernel/cgroup` (the tree, subtree_control, hierarchical charges, the cgroup2 file system), memory charged at the frame (`kernel/proc/cgcharge.go`: a wrapper of every Mem's nucleus and a table of charged frames), pids at fork and thread start, cgroup2 files opened by proc (`cgfiles.go`), `CLONE_NEWCGROUP`, `/proc/<pid>/cgroup`, `/sys/fs/cgroup`; `user/cgtest` in ports-smoke.
Surprise:  Linux disagreed with the plan on two points, and cgtest on the host found both: "no internal processes" holds only for domain controllers (`memory`), so a group with processes may enable `pids`; and a host with swap pushes a hog out instead of killing it (`memory.swap.max` 0 in the test, a file Burrow does not have). On Burrow cgtest passed at its first boot.
Learned:   charging at `PageAlloc` through a wrapper kept the change to one file: the fault paths, copy-on-write, fork and exit already go through the Mem's nucleus, and a table of charged frames makes the free give the charge back to the right group whoever frees it.
Suite:     `make ACCEL=kvm test-par`: all 133 jobs passed (67.5 min).
Next:      S05, the cpu controller in the nucleus.
Links:     W39, PIT-164

## 2026-11-29 — W39-S03: pid namespaces
Did:       pid namespaces (`kernel/proc/pidns.go`: numbers both ways per namespace, translation at every crossing, init's adoption, signal rule and death), `CLONE_NEWPID` through unshare, clone, `clone3` (`clone3.go`) and setns, `/proc` per pid namespace (`procview.go`); `user/pidnstest` in ports-smoke, `unshare -p -f --mount-proc` in proc-smoke.
Surprise:  pidnstest's first boot failed three cases that the host tests passed: a wait in a namespace answered 0, because the reap released the child's number before the answer was translated; the host tests never waited. The fix takes the waiter's number first. Also found in passing: `/proc/<pid>/task/<tid>/mem` unlocked a nil process when the tid was not the process's.
Learned:   keeping global numbers inside and translating only at the edges kept the change to the crossings (about 40 places, each one line); PIT-161's danger is the places that compute a number late, after a lookup or a reap, not the ones that read it.
Suite:     `make ACCEL=kvm test-par`: 132 of 133 jobs passed. audit-ship-smoke on four CPUs failed: the shipped copy missed records 51..66 (BUG-0135, open: auditshipd's cursor passed what the collector received). It passed alone three times, `SMP=4 make ACCEL=kvm audit-ship-smoke`; nothing in S03 touches auditshipd or the network.
Next:      S04, cgroup v2's pids and memory.
Links:     W39, PIT-161, BUG-0135

## 2026-11-29 — W39-S02: the jail: mount, UTS and IPC namespaces
Did:       a `Jail` per process with mount, UTS and IPC parts (`kernel/proc/jail.go`), mount namespaces as copied VFS views (`kernel/vfs/views.go`), `unshare`, `setns` (ns descriptors and pidfds), `pivot_root` and `clone`'s `CLONE_NEW*` (`jailcalls.go`), `/proc/<pid>/ns`; busybox `unshare`, `nsenter`; `user/nstest` in ports-smoke.
Surprise:  nothing broke on the first run of nstest on Burrow; the work was in moving the system-wide state (the tree, the names, SysV and `/dev/shm`) behind the process, 47 places and five `System` methods that had read `s.files` for a caller. Unmounting by "made after it" stopped working once pivot_root moves mounts, so descendants are now found by parent links, which also makes crun's `pivot_root(".", ".")` and `umount2(".", MNT_DETACH)` work.
Learned:   a view per namespace needs the registry for more than mount numbers: a file system mounted only inside a jail must still be synced, and weak pointers let `Sync` reach it without keeping a dead namespace alive.
Suite:     `make ACCEL=kvm test-par`: 132 of 133 jobs passed. ports-smoke on one CPU ran out of its 120 s while nstest ran (every case had passed; the dump was at the budget, not a hang): alone it takes about 110 s on one CPU, and with mounttest and nstest it no longer fits under the suite's load. Its budget is 180 s now; it passed alone, `SMP=1 make ACCEL=kvm ports-smoke`.
Next:      S03, pid namespaces (and `clone3`).
Links:     W39, PIT-161, PIT-162

## 2026-11-29 — W39-S01: mount, umount2 and chroot
Did:       `mount(2)` (tmpfs, proc, sysfs, ext2 and vfat on a free data volume, binds of directories and files with `MS_REC`, remounts with `MS_RDONLY`/`NOSUID`/`NODEV`/`NOEXEC`, stacked mounts, every mount private) and `umount2(2)` (`MNT_DETACH`) over the VFS's mount table (`vfs/mounts.go`, `proc/mountcalls.go`, `cmd/kernel/mounttypes.go`), `chroot(2)` with the walker's root (`proc/chroot.go`, `vfs.Caller.Root`), `/proc/<pid>/mountinfo`; busybox `mount`, `umount`, `chroot`, `switch_root`; `user/mounttest` in ports-smoke, busybox-smoke's mount and chroot.
Surprise:  a bind mount of a file read as a directory: the VFS names a mount's root after its point with a wrapper that offers `ReadDir`, which the read path takes to mean `EISDIR`. Only directories are renamed now; a bound file keeps its own name, as Linux's stat has none. And since a working directory is a path here, not an inode, a cwd at a mount point is inside whatever is mounted there now, so that mount is busy (Linux would keep the directory below).
Learned:   one base path per mount made bind mounts nearly free: every operation already went through `resolve`, which now joins the base. `wsl -u root` with `unshare -m` runs mounttest as Linux's root without sudo, so its cases were checked on Linux even though the suite skips them there.
Suite:     `make ACCEL=kvm test-par`: 128 of 133 jobs passed. Five on one CPU failed under the suite's load (76.7 min, 10 more than W38's): geany-smoke's sleep selftest and sandbox-demo-smoke's IRQ selftest took too long, ports-smoke and proc-smoke waited past their timeouts for lines that came, and regress had three cases time out; each passed alone, `SMP=1 make ACCEL=kvm ports-smoke` (proc-smoke, geany-smoke, sandbox-demo-smoke, regress).
Next:      S02, the jail and its mount, UTS and IPC namespaces.
Links:     W39, PIT-162

## 2026-11-28 — W38 done: M38, sandboxing
Did:       the wave: Linux's capabilities and `no_new_privs` on `Cred` (S01), seccomp-bpf with Linux's allow cache and Docker's JSON profiles (S02), Landlock at ABI 6 (S03), OpenBSD's `pledge` and `unveil` as front ends over them (S04), ASLR and W^X for programs (S05), the `svc` supervisor with four sandboxed services (S06), and the M38 demo and bench (S07).
Surprise:  most of what broke was in the seams between the pieces, not in them. An older Landlock struct panicked the kernel (BUG-0131). A service's Landlock file lacked its own program (BUG-0133). Docker's profile quietly refused httpd's pledge for a whole slice, because a program written to run on Linux too ignores the answer (BUG-0134).
Learned:   Linux's ABIs as the one mechanism paid off twice: Linux's own programs (Docker's profile, `sandboxer`, strace's `--seccomp-bpf`) were the tests, and pledge's and unveil's refusals are decided and recorded where seccomp's and Landlock's are. Under KVM the sandboxes cost nothing a single boot can see (getpid 7.5-8.7 us in all four runs).
Next:      the next wave, to be decided with the user (named in this wave: namespaces, cgroups and jails; then trusted boot).
Links:     M38, ADR-0016, BUG-0131..0134, PIT-156..160, R-17

## 2026-11-28 — W38-S07: M38
Did:       `make sandbox-demo-smoke` (`tests/smoke/sandbox-demo.sh`, `sandbox-host.py`, `sandbox-check.py`; `user/cgipwn`, httpd's compromised CGI) and `make sandbox-bench` (`sandbox-budgets.py`); busybox with `FEATURE_HTTPD_CGI` and `SETARCH`; `scload -log`; `AllowNarrowing` in `user/go/seccomp`; the wave's docs (ARCHITECTURE.md §7.23, ADR-0016, `docs/06-guides/SANDBOXING.md`, RISKS R-17).
Surprise:  three misses before the demo passed. auditshipd could not execute itself under svc (BUG-0133). busybox 1.36.1's httpd with CGI answers 404 for every directory (BUG-0132, on Linux too). And the CGI's shell ran, because httpd had never been pledged under svc: Docker's profile answered `pledge` with `EPERM` (BUG-0134). Also, busybox `date -s` prints "can't set date" and still exits 0, so the host's first clock check said the clock was set when the kernel had refused.
Learned:   unveil is dropped by `execve`, so a CGI's own sandbox is the Landlock domain it inherits from svc, and the permission bits answer before Landlock, so a refusal of `/etc/shadow` to www is theirs (a rule records it). The demo now says which mechanism refused each step, rather than the plan's pledge/unveil/seccomp in order.
Suite:     `make ACCEL=kvm test-par`: 131 of 133 jobs passed (sandbox-demo-smoke on both CPU counts). go-smoke failed on both: `user/cgipwn` made the initrd 80 files, and `boot_to_go.txt`'s count said 79; with the count updated it passed alone, `SMP=4` and `SMP=1 make ACCEL=kvm go-smoke`.
Next:      the next wave, with the user.

## 2026-11-28 — W38-S06: a service supervisor
Did:       `svc` (`user/go/root/svc`: services' files in `/etc/svc`, each launched by `svc -launch` with rlimits, Landlock, the bounding set, ids, capabilities and ambient ones, `no_new_privs` and Docker's seccomp profile before `execve`; restarts with a back-off; output to syslogd; a control socket for root or `CAP_SYS_ADMIN`), the kernel starting and restarting it with kargs `svc`, `PR_SET_PDEATHSIG`; syslogd, auditshipd, dropbear and busybox `httpd` as services; `make svc-smoke`.
Surprise:  svc's first boot stopped the kernel: svc's struct for `landlock_create_ruleset` is ABI 4's 16 bytes (fs and net rights), and the check for a newer struct's fields sliced past it (BUG-0131). S03's tests and both landlock programs had only ever passed 24.
Learned:   doing every step in one short-lived `svc -launch` process, as root and in the order Linux needs (Landlock before the ids change, capabilities after, seccomp last), kept svc itself free of sandboxing state: the supervisor only forks, waits and answers its socket.
Suite:     `make ACCEL=kvm test-par`: 130 of 131 jobs passed (svc-smoke on both CPU counts). storage-smoke on 4 CPUs failed the IRQ selftest's timing under load (ten 10 ms one-shots took 460 ms); it passed alone, `SMP=4 make ACCEL=kvm storage-smoke`.
Next:      S07, M38.

## 2026-11-28 — W38-S05: ASLR and W^X for programs
Did:       a random layout per `execve` (`kernel/proc/layout.go`: the stack and vDSO, the mmap base, a PIE's and musl's loader's bases, `brk`'s start; `ADDR_NO_RANDOMIZE`, kargs `norandmaps`, `randomize_va_space`), W^X (`wx.go`: kargs `wx=off|log|enforce`, enforce by default, `.note.burrow.wxneeded` exempts a program, audit `wx` records), `PROT_NONE` unmapping touched pages (`page.none`); `user/aslrtest` and `user/wxtest` in ports-smoke, `vdsotest --fixed`.
Surprise:  the first `PROT_NONE` round trip faulted as it should and then failed to come back: `mprotect` to `PROT_READ` unmapped the page before mapping it again, and the nucleus refuses to unmap what is not mapped (`EINVAL` to the program). munmap, `MADV_DONTNEED` and mremap had the same step; `unmapPageLocked` skips it for a none page, and `TestProtNone*` cover each. vdsotest's pinned vDSO address moved with the stack; it now runs itself under `ADDR_NO_RANDOMIZE` so the line still checks the fixed layout. The suite named the programs W^X refuses: Node with the JIT (killed by a trap once V8's code space was refused) and Qt's static programs (one `mmap`, and they go on); node now carries the note, added when its disk is packed.
Learned:   one `Layout` value on the address space, read where the constants were, made ASLR a small change: fork copies it, and every place that named a region (maps, the vDSO, brk's ceiling) asks the same value.
Suite:     `make ACCEL=kvm test-par`: 126 of 129 jobs passed. node-smoke failed on both CPU counts: W^X refused V8's code space (node had no note yet); with the note it passed alone, `SMP=4` and `SMP=1 make ACCEL=kvm node-smoke`. storage-smoke on 4 CPUs lost a key typed into vi (16 of 24 characters saved), a flake: it passed alone, `SMP=4 make ACCEL=kvm storage-smoke`.
Next:      S06, the service supervisor.

## 2026-11-28 — W38-S04: pledge and unveil
Did:       `kernel/pledge` (promises over Linux's calls and arguments, compiled into a seccomp program; `Lacks`), pledge and unveil as calls 0x4010 and 0x4011 (`kernel/proc/pledge.go`; `<burrow/pledge.h>`), the promises' program on the process and checked before the threads' chains, unveil as a Landlock domain of its own beside S03's; `user/pledgetest` in `make ports-smoke`; busybox `httpd` pledged after start.
Surprise:  the first boot's kill messages named the wrong promise: an `O_WRONLY` open "wanted rpath" and an `AF_UNIX` socket "inet", because a call whose arguments decide was named by its rule's first promise. `Lacks` now asks which one promise, added to the set, the compiled program would let through. And the host's landlocktest step from S03 failed when run twice: its directory survived the run before, so `mkdir` was `EEXIST`; the step now starts from an empty directory.
Learned:   keeping pledge's program on the process, not on a thread's chain, is what makes execpromises simple: `execve` swaps one pointer, and seccomp's own chains, which `execve` must keep, are never touched.
Suite:     `make ACCEL=kvm test-par`: all 129 jobs passed (66.4 min).
Next:      S05, ASLR and W^X for programs.

## 2026-11-28 — W38-S03: Landlock
Did:       `kernel/landlock` (rulesets, a domain of up to 16 layers, `REFER`'s rule, ports, scopes), Landlock's three calls at ABI 6 with the domain on `Cred`, and the checks at each place a right is asked: `execve`, `open`, the calls that make, remove, link and rename, truncate, a device's ioctl, TCP bind and connect, kill, an abstract socket's connect; audit `landlock` records. `user/landlocktest` and Linux's own `sandboxer` sample in `make ports-smoke`.
Surprise:  Burrow passed all fourteen landlocktest cases on its first boot, including the three the host's Linux 6.6 (ABI 3) cannot run. The one bug was in the draft's error mapping (`llErrno(nil)` was `EINVAL`, so every `landlock_add_rule` failed), and the host test in `kernel/proc` caught it before any boot. Rules on resolved paths, not inodes, were enough for every case, because one walker makes every path canonical.
Learned:   a test that runs the real calls through the dispatcher on a real VFS finds what a pure package's tests cannot: the glue's error mapping.
Suite:     `make ACCEL=kvm test-par`: 127 of 129 jobs passed. usb-desktop-smoke failed on both CPU counts: S02's 64 MiB boot partition made the M27 stick 289 MiB, and `usb-desktop.txt` named its old 259 (S02's suite had used a stick built before the change). With the size line corrected it passed alone: `SMP=4 make ACCEL=kvm usb-desktop-smoke`, and `SMP=1`.
Next:      S04, pledge and unveil.

## 2026-11-28 — W38-S02: seccomp-bpf
Did:       `kernel/seccomp` (Linux's checker, an interpreter, a chain whose strictest answer wins, Linux's allow cache), `seccomp(2)` and `PR_SET_SECCOMP` per thread (`kernel/proc/seccomp.go`), every action at the top of `Thread.syscall` (`secdecide.go`: SIGSYS forced with its `_sigsys`, TRACE stops, audit `seccomp` records), `/proc` status lines; `user/go/seccomp`, a compiler for Docker's JSON profiles, and `scload`; `user/seccomptest`; `strace --seccomp-bpf` in strace-smoke.
Surprise:  everything was written and checked against the host's Linux while S01's suite ran, outside the tree: the compiled Docker profile was accepted by the host's kernel and gave Docker's answers before Burrow ran it, and on Burrow seccomptest's sixteen cases, scload's probes and strace's own filter passed on their first boot. The profile compiles to 1171 instructions; without Linux's allow cache every call would run them in Go.
Learned:   draft a slice in a scratch module while the suite runs: nothing under `kernel/` or `user/` changes under a running job, and the host's kernel is the oracle for a filter compiler.
Suite:     `make ACCEL=kvm test-par`: 120 of 129 jobs passed. scload (2.2 MB) took go-dev's kernel and initrd past mkfat's 34 MiB boot partition, so uefi-smoke and usb-smoke could not make go-dev-uefi.img: every UEFI twin's boot partition is now 64 MiB. ports-smoke failed on both CPU counts with BUG-0130 (randtest's own read). go-smoke, devices-smoke and ports-dl-smoke stalled mid-boot on 4 CPUs under the suite's load. Every one passed when run again alone: `SMP=4 make ACCEL=kvm go-smoke devices-smoke ports-dl-smoke ports-smoke`, `make ACCEL=kvm uefi-smoke usb-smoke`.
Next:      S03, Landlock.
Links:     PIT-157, PIT-158, BUG-0130

## 2026-11-28 — W38-S01: capabilities and no_new_privs
Did:       Linux's five capability sets, securebits and `no_new_privs` on `Cred` (`kernel/proc/capability.go`; the zero value is still root), every root check turned into `capable(CAP_...)` with Linux's capability, `execve`'s and the id calls' transformations, real `capget`/`capset`, prctl's capability options (`capprctl.go`), `/proc/<pid>/status`'s lines, and `/dev/audit`'s control and user lines behind `CAP_AUDIT_CONTROL` and `CAP_AUDIT_WRITE`. `user/captest` in `make ports-smoke`.
Surprise:  only two of captest's checks failed on the host's Linux at first, and both were the test's: root owns the file it reads, so its owner bits let it in with no capability at all; a mode-0 file makes every read a capability's. Burrow then passed all twelve cases on its first boot. The checks were few to find: two functions (`Root()`, the fs-uid `root()`) and a dozen `UID[1] == 0`.
Learned:   `wsl -u root` runs a root-only test against the host's Linux when `sudo` asks for a password; storing permitted, effective and bounding as what is missing keeps "the zero Cred is root" true, so no code that makes a process had to change.
Suite:     `make ACCEL=kvm test-par`: 127 of 129 jobs passed; go-smoke on both CPU counts wanted the initrd's old file count (captest is its 70th file), and passed on both once `boot_to_go.txt` said so.
Next:      S02, seccomp-bpf.
Links:     PIT-156

## 2026-11-28 — W37 done: M37, audit
Did:       the wave: a random generator fit for cryptography (S01: ChaCha20 with fast key erasure in `kernel/random` and the nucleus), audit records from the dispatcher (S02), auditctl's rule language in the kernel (S03), an append-only, hash-chained, sealed store on the ext2 root with `auditverify` (S04), `auditshipd` over RFC 5425 TLS with a cursor and anchors (S05), deny rules and user records from login, su, passwd and dropbear (S06), and M37 (S07): `make audit-demo-smoke` does PCI DSS 10.2.1.1-10.2.1.7 and the STIG's items in one boot, restarts, ships the log, and the host finds every item's record in a verified, sealed copy and names each tampered copy's bad line; `make audit-bench`; ARCHITECTURE.md §7.22, ADR-0015, `docs/06-guides/AUDIT.md`, RISKS R-16.
Surprise:  the demo's two misses were both the test's: busybox has `mkfifo` but no `mknod`, and busybox `login` records a name that is not an account as `UNKNOWN` (so a password typed as a name never reaches the log), which is what the check now wants. The kernel needed nothing in S07. Earlier in the wave two ext2 bugs surfaced only because the store writes from inside the kernel (BUG-0128, BUG-0129).
Learned:   one place every call passes made audit cheap to get right: with no rule a call pays an atomic load (getpid 8.5 us under KVM either way, 8.7 with the STIG's rules), and only a record costs (14 us). The chain names a changed line but not a cut tail, so the shipped copy with its anchors is part of the design, not an extra.
Next:      the next server wave, to be decided with the user (the sandboxing wave: capabilities, `no_new_privs`, seccomp, a service supervisor).
Links:     M37, ADR-0015, BUG-0128, BUG-0129, PIT-152..155, R-16

## 2026-11-28 — W37-S07: M37
Did:       `make audit-demo-smoke` (`tests/smoke/audit-demo.sh`, `audit-check.py`) and `make audit-bench` (`audit-budgets.py`), the wave's docs.
Surprise:  only the test's own mistakes (no `mknod` in busybox; an unknown login name recorded as `UNKNOWN`).
Learned:   measure the cost in one boot: four runs of `lat` side by side leave TCG's and KVM's noise between boots out of the comparison.
Suite:     `make ACCEL=kvm test-par`: 128 of 129 jobs passed; 1/strace-smoke's fork case traced the child's SIGCHLD before the parent's `wait4` (the child exited first on one CPU), and passed alone.
Next:      W37 done.

## 2026-11-28 — W37-S06: refusals and user records
Did:       deny rules (`-a always,deny -S ...`, refused with EACCES before the call and recorded with `action: deny`; `kernel/audit/deny.go`), user records written to `/dev/audit` with the writer's subject added by the kernel (`user.go`, `audit.SubjectWriter`), patches to busybox login/su/passwd and dropbear that write them, `/etc/audit/audit.rules` loaded at boot; `unix-smoke` and `ssh-smoke` check the records.
Surprise:  nothing in the kernel; the busybox patch first named a value with a space unquoted (`op=change password`), which the kernel's parser rightly refused, and called a helper busybox does not export.
Learned:   a program should never be trusted to say who it is: taking the subject from the writing thread, as Linux's netlink does from the socket's credentials, leaves the program to say only what happened, and `-m` from a shell is as good a record as login's.
Suite:     127 jobs; two timing selftests on one CPU ran over under the suite's load (mem-smoke's sleep, 114 ms for 100..110; ports-dl-smoke's one-shots, 183 ms for 90..130) and passed when run alone.
Next:      W37-S07, M37.

## 2026-11-28 — W37-S05: shipping the record
Did:       `user/go/root/auditshipd`: the stored log's lines in RFC 5424 frames over RFC 5425 TLS, a cursor by mac, the window sent again on a new connection, anchors every minute and at a stop; root sets the wall clock (`proc/setclock.go`) and busybox `ntpd` steps it; `make audit-ship-smoke` with a Python collector and NTP responder on the host. BUG-0129 fixed on the way.
Surprise:  the shipper saw the log's first lines and never another: an ext2 file open for reading had kept its inode from the open since W19 (BUG-0129). Writers through system calls had hidden it, sharing their contents with readers; the audit store writes from the kernel and shares nothing. And S04's prefill for `audit-smoke` had never filled anything: debugfs writes a file of zeros as a hole, so the guest still filled the whole disk and the suite timed it out on both CPU counts; the prefill is now bytes that are not zero.
Learned:   TLS gives no acknowledgement, so "delivered" is only knowable on the collector's side: the shipper sends again everything it sent on a lost connection and the collector keeps a line once by its mac; anchors make what the collector should hold checkable. Shipping the chained lines, not the ring's, lets the host run the same `auditverify`.
Next:      W37-S06, refusals and user records.
Links:     BUG-0129

## 2026-11-28 — W37-S04: the store and the chain
Did:       ext2's append-only and immutable flags on every write path, `FS_IOC_GETFLAGS`/`SETFLAGS`, busybox `chattr`/`lsattr`; the store (`kernel/audit/store.go`, `chain.go`, `seal.go`, `filesink.go`) writing `/var/log/audit/audit.log` on the ext2 root from the kernel, every line with its place, prev and mac, the key moving forward every 256 lines, K(0) sealed for the verifier's X25519 key; rotation; `audit=halt|block|fail-open`; `kernel/cmd/auditverify`; `make audit-smoke`. BUG-0128 fixed on the way.
Surprise:  filling the disk to test `audit=halt` hung `dd` instead: since W33 a failed write-back on ext2 never reached the writer (BUG-0128). And the first rotation chained the new file's log-start after the lines written ahead of it, so rotation has to be decided when a line is chained, not when it is written.
Learned:   a `prev` link alone names the line after an edit; giving each line its own mac names the edited one, and leaves `prev` for removals and moves. An append-only file still has to take a write-back of its last page whole, so the rule ext2 keeps is "no byte it has changes", not "no write below its end".
Next:      W37-S05, shipping the record off the machine over TLS.
Links:     BUG-0128, PIT-153

## 2026-11-28 — W37-S03: rules
Did:       auditctl's rule language parsed and listed in the kernel (`kernel/audit/rule.go`, `fields.go`, `match.go`, `filter.go`; names from the host's headers by `scripts/audit-tables.py`), watches matched by Linux's perm classes on paths resolved before the call, `-e 2`'s lock, keys on records, `user/auditctl`, `/etc/audit/stig.rules` and `pci.rules` listed against auditctl's form, ports-smoke's watch, call rule, PCI load and STIG lock.
Surprise:  `auditctl -l` sorts `-S` by call number, not as written (`chown,fchown,lchown,fchownat`), and lists a rule of every call with only a path and perm as a `-w` watch whatever form it was given in.
Learned:   with `-F exit=` and `-F success=` a rule can only decide after the call, so the hook splits in two: a bit per call number before (still one load with no rule), the rules after. The STIG's checks quote `auditctl -l` lines, which made a good reference for the listing.
Next:      W37-S04, the store on the ext2 root and the hash chain.
Links:     PIT-152, PIT-155

## 2026-11-28 — W37-S02: audit records from the dispatcher
Did:       `kernel/audit` (JSON-line records, a ring with a cursor per reader and `lost` records, a filter, `/dev/audit`); the hook in `Thread.syscall`; arguments decoded into paths, socket addresses and argv; `/proc/<pid>/loginuid` and `sessionid`; `power` and `start` records; `user/audittest` in `make ports-smoke`. Also `uname` now says 0.37 and the commit, set by the Makefile.
Surprise:  every path to a call (`handle`, `quick`, a traced call) already met in `Thread.syscall`, so one hook covers them all. And a device opened `O_NONBLOCK` refuses writes unless its `Poll` says writable: `/dev/audit` said only readable at first.
Learned:   reading a call's arguments before it runs, as Linux's audit does, beats a note in each handler: handlers that take a process cannot tell which thread's record a note is for.
Next:      W37-S03, the rest of the rule language and `auditctl`.
Links:     PIT-152

## 2026-11-28 — W37-S01: a random generator fit for cryptography
Did:       W37 planned (audit, the server track's first wave); `kernel/random` as ChaCha20 with fast key erasure, seeded from RDSEED/RDRAND and TSC jitter and reseeded every minute; the nucleus's `getrandom` for the Go kernel from the same kind of generator in C (`nucleus/chacha.c`, `entropy.c`); `AT_RANDOM` from it; `user/randtest` in `make ports-smoke`.
Surprise:  QEMU's TCG gives RDSEED on Broadwell-noTSX-IBRS, so the reference runs use the strongest source. And the smoke checker matched two expect lines against one log line in order, so a second, stricter line for the same output can never pass: the stricter marker went on the nucleus's own line instead.
Learned:   a generator inside the kernel needs no reseed at fork; only user-space generators do. What it does need is to never write caller memory under its spinlock, since the Go kernel's pages fill on a fault.
Next:      W37-S02, audit records from the dispatcher.
Links:     PIT-154

## 2026-11-27 — BUG-0127: threads placed by core
Did:       `nucleus/smt.c` (pure: the hyperthread bits of an APIC ID from CPUID, an idle CPU on an idle core first, a move off a shared core), each CPU's `core` in `smp.c`, `sched_kick` choosing by core, and `smt_balance` on a busy CPU's tick handing its thread to an idle core; unit tests and a ktest suite `smt` on QEMU's `-smp 4,cores=2,threads=2`.
Surprise:  QEMU gives a guest the hyperthread topology it is asked for under TCG and under KVM alike, so the move can be tested without a PC that has SMT; speed cannot (a vCPU pair is not a real core), so the test checks where the threads run, not how fast.
Learned:   placing work at a wake-up is not enough when the threads that will stay busy are not yet known; a cheap check on each tick fixes what placement guessed wrong.
Next:      the server track to plan. (2026-11-28: on the Athlon the stick printed `smp: 2 threads a core` and `primes` gained 2x, up from 1.01x.)
Links:     BUG-0127

## 2026-11-27 — W36 done: M36, bare metal and speed
Did:       the wave: a page fault's cost measured (S01: `user/faultbench`, `make fault-bench`, a fault's steps through `/dev/lattrace`), first touches answered on the dispatcher and filled in windows of 16 (S02), copy-on-write breaks in windows (S03), a Realtek RTL8111/8168 driver tested against a fake card, then on the E73's home network (S04), and M36 (S05): the benches re-run and Python's and Node's KVM budgets tightened, ARCHITECTURE.md §7.21, RISKS R-06, and the DATATOM demos again on the Athlon 200GE: Node's AES-GCM 112 to 420 MiB/s (the host 635), the pool 2.08x on four processes with 20 million points.
Surprise:  the demo that started the wave was half a wrong measurement: with its 2 million points the host's Linux is slower on four processes too (0.35x), so "the pool faster on four" needed enough work to be fair. And `primes`' fall from 1.51x to 1.01x was its own two busy threads landing on one core's hyperthreads (BUG-0127), not a lost wake-up: masking idle CPUs' ticks under KVM lost nothing.
Learned:   run the host's Linux beside every bare-metal number before calling it slow; and a diagnostic script on the user's stick (`smpdiag.sh`: `/proc/stat` per CPU, processes against threads) answers in one run what guessing at the scheduler could not.
Next:      W37: the server track, to be planned with the user; BUG-0127 (placement by core) when a real PC's threads need it.
Links:     M36, BUG-0104, BUG-0105, BUG-0127, PIT-148..151, R-06

## 2026-11-27 — W36-S04 A Realtek RTL8111 driver
Did:       `kernel/drivers/r8169` for the RTL8111/8168 and RTL8169: ownership-bit rings, the PHY over PHYAR or the OCP window, MSI, the XID logged; a fake card with DMA above 4 GiB and a PHY on either bus; `burrow-all-usb.img` boots with `net=dhcp`; REAL_HARDWARE.md's section on the card.
Surprise:  `/etc/net.conf` on the stick's root would never have been read: the network starts before the disks are mounted, so DHCP had to be a kargs word on the stick's own boot partition.
Learned:   with no emulator, let the hardware say which way it works (the PHY's identifier on each bus) rather than carry a table of chip versions from memory.
Result:    the E73's first run (the user's): a DHCP lease of 192.168.0.100/24 from a home router, 81 frames received with none dropped, MSI, `ping` of the router 3 of 3 at 0.95-0.98 ms.
Next:      W36-S05, M36.
Links:     PIT-151

## 2026-11-27 — W36-S03 Copy-on-write breaks and the process pool
Did:       copy-on-write breaks in windows (`kernel/proc/cowaround.go`: up to 16 private cow pages beside a page the process owns, copied under one hold of `frameRefs` or reused when no one else shares them, one `Unmap` and one `MapBatch`), answered on the dispatcher by `quickfault.go`; a pool's start timed apart from its work in `tests/py/bench.py` (`poolstart`, `poolstartfork`) with budgets; `make fault-bench`'s copy-on-write budget tightened to 6 us under KVM.
Surprise:  a copy-on-write break went from 15.5 us to 2.7, below the host's 3.7, yet a fork pool's start stayed four times the host's: the faults were no longer the cost, fork and exit themselves were, each about three times Linux's.
Learned:   time each part of a slow thing before tuning the part you came for; a host benchmark of Clone and Close over the fake nucleus hung instead of profiling, and was not the real fork anyway (untouched memory has nothing to copy).
Next:      W36-S04: a Realtek RTL8111 driver.
Links:     BUG-0104, BUG-0105

## 2026-11-27 — W36-S02 Cheaper first touches
Did:       a first touch of anonymous memory answered on the dispatcher (`kernel/proc/quickfault.go`: only when the process's `Mem` lock is free at once, its answer sent with the next wait) and fault-around for anonymous memory (`anonaround.go`: 16 pages with one `MapBatch` once a neighbour is backed, upward or downward); `make fault-bench`'s budgets tightened (the traced first touches must take 100 to 300 faults); the DATATOM Node benches booted under KVM before and after; PIT-148..151 for the wave's pitfalls.
Surprise:  how far the two steps went together: the dispatcher alone took a first write from 16 us to 9.5, fault-around took it to 2.25, below the host's 2.6, and on one CPU from 33 to 1.8. Node's AES-GCM, BUG-0104's symptom, went from 113-119 MiB/s to the host's 386-399; a pool of zeroed frames was never needed.
Learned:   the cheapest fault is the one not taken: dividing the round trip by sixteen did more than any step of it could, and following only sequential use keeps a sparse toucher from paying in memory.
Next:      W36-S03: copy-on-write breaks (still 18 us) and Python's pool.
Links:     BUG-0104, PIT-148, PIT-149, PIT-150

## 2026-11-27 — W36-S01 A page fault's cost, measured
Did:       planned W36 (`docs/04-plan/waves/WAVE-36-bare-metal-speed.md`: BUG-0104's faults, BUG-0105's pool, a Realtek RTL8111 driver, M36 on a real PC); `user/faultbench` (first writes and reads of fresh pages, copy-on-write breaks, fresh and reused fills) on WSL's Linux and on go.img; the nucleus stamps a page fault's steps as it stamps a call's (`uthread_fault`, `lat_gate`), so `/dev/lattrace` traces `UREQ_FAULT | 14`; `make fault-bench` with budgets per ACCEL and CPU count (`tests/smoke/fault-budgets.py`).
Surprise:  a first touch under KVM costs 15-17 us, not the 55 the bare metal's Node numbers suggested, and on one CPU it costs twice what it costs on four: 27.5 of its 33 us are Go running the request's goroutine, which on four CPUs is handed to another thread with 3.6 `futex` calls a fault.
Learned:   measure the fault before fixing it: the plan's first candidate was fault-around, but the steps say the goroutine per request is the larger cost, and fault-around only divides it.
Next:      W36-S02: a first touch answered on the dispatcher, then fault-around.
Links:     BUG-0104

## 2026-11-27 — W35 done: M35, debugging on Burrow
Did:       the wave: stopped processes and job control (S01), `ptrace` with registers and memory (S02), system-call stops, single steps and the fork/clone/exec/exit events (S03), strace 7.3 (S04), gdb 16.3 and its census (S05), gdb on Burrow with the host's gdb through gdbserver and hardware watchpoints (S06), and the M35 run (S07): `make debug-demo-smoke` builds a threaded program that crashes, gdb's backtrace and a hardware watchpoint find the thread that broke its pointer, Neovim fixes it, `strace -f` and `strace -c` trace the fixed program, the count as on the host; `make debug-bench` (a traced call 80 us under KVM, the host's WSL 130; 18,800 single steps a second). DEBUGGING.md gained a section 6 for programs on Burrow; ARCHITECTURE.md §7.20; RISKS R-15.
Surprise:  how little strace asked for once `ptrace` was right (one field of one siginfo, BUG-0122), and how much gdb asked for that a census cannot show, because it opens files rather than calling (`task/<tid>/mem`, `/proc/<lwp>/status`). The plan had left hardware breakpoints out of the wave; gdb 16 would not watch by stepping, so S06 did them.
Learned:   tracing a tracer needs care: an outer `strace -f` takes the inner tracer's children, so the censuses traced strace and gdb alone. And on Burrow a traced call is no slower than on the host, because a stop costs about what any blocking round trip costs (R-09): the round trip, not tracing, is what to make faster.
Next:      W36: bare metal and speed.
Links:     M35, BUG-0122, BUG-0123, BUG-0124, BUG-0125, BUG-0126, R-15

## 2026-11-27 — W35-S07 M35
Did:       `make debug-demo-smoke` (`tests/smoke/debug-demo.sh`, `tests/debugdemo`: `buggy.c`, `find.gdb`, `count.py`), passed at its first boot under KVM; under TCG it hung: QEMU's TCG never finishes a single step onto a watched store (BUG-0126; find.gdb now sets the watchpoint before the second `run`), and looking into it found a real race in S06's code (BUG-0125: the debug registers were loaded only at a switch, and a thread Go answers before it blocks never switches); `make debug-bench` (`dbench.c`, `bench.sh`, `tests/smoke/debug-budgets.py`); the docs of the wave.
Surprise:  that `strace -c`'s counts for a two-thread program are the same on Burrow and on the host for every call but futex.
Learned:   a demo's bug should break something that a different place then uses: then the backtrace and the watchpoint each tell half the story.
Next:      W36.
Links:     M35, BUG-0125, BUG-0126

## 2026-11-27 — W35-S06 gdb on Burrow
Did:       `make gdb-smoke`: tests/gdb's programs built by Burrow's GCC and debugged by its gdb (65 lines as on the host: breakpoints, step, finish, a hardware watchpoint, threads, ymm0, a crash, attach), the host's own gdb through gdbserver over hostfwd, gdb's TUI in st. For it: BUG-0123 (`task/<tid>/mem`), BUG-0124 (`/proc/<tid>/`), and hardware breakpoints end to end (`nu_uthread_debugregs` 0x1032, `drclean.c`, `debugregs.c`, `ptracedr.go`).
Surprise:  gdb never falls back to `PTRACE_PEEKDATA`: without `/proc/<pid>/task/<tid>/mem` it cannot read a single byte, so the first boot set no breakpoint at all. And S02's "DR7 arming is EIO, gdb then watches by stepping" was wrong for gdb 16: it reported a hardware watchpoint and waited.
Learned:   the debug registers cost nothing to threads that have none if the switch loads them only when the incoming thread has one armed or the CPU still holds another's: a per-CPU DR7 says which.
Next:      W35-S07: M35.
Links:     BUG-0123, BUG-0124

## 2026-11-27 — W35-S05 gdb for musl, and its census
Did:       gdb 16.3 and gdbserver static-pie for musl on DEVDATA (`scripts/gdb.sh`, `make gdb`; the TUI over tmux's ncurses), `tests/gdb` (a threaded program, a crashing one, three gdb scripts), `make gdb-census` (50 calls, `TestCensusGdb`), and `personality` (`kernel/proc/personality.go`), the one call nothing served.
Surprise:  libtool strips `-static` even from inside `CXX` when it links gdb, so the first two builds came out dynamic; `-static-pie` it passes on. And gdb, a static musl program, ran the host's glibc `iconv -l` to list character sets, which is where the census's `rseq` came from.
Learned:   a debugger's census is two runs: the debugger alone (an outer tracer cannot follow it into its inferior) with its worker threads off, and once under `-f` with no inferior for the threads.
Next:      W35-S06: gdb on Burrow.
Links:     W35-S05

## 2026-11-27 — W35-S04 strace on Burrow
Did:       strace 7.3 static for musl on DEVDATA (`scripts/strace.sh`, `make strace`); `make strace-smoke`: a fixed program traced plain, filtered and with `-f` on the host and on Burrow by the same strace, compared line by line by `tests/strace/compare.py`, then `-f` of a pipeline, `-c`, `-p` and `-e trace=` checks; `make strace-census` (29 calls). BUG-0122: SIGCHLD's `si_uid` was 0.
Surprise:  that S02 and S03 left strace nothing to want: everything but one field of one siginfo matched the host's at the first boot. The host's own run needed `/tmp`, since DrvFs shows every file 0777.
Learned:   a census of a tracer cannot use `strace -f`: the outer tracer takes the children the inner one wants to seize. Tracing strace alone is enough, since its children's calls are the traced program's.
Next:      W35-S05: gdb for musl, and its census.
Links:     BUG-0122

## 2026-11-26 — W35-S03 ptrace: system-call stops, single step, children and threads
Did:       `PTRACE_SYSCALL` (entry and exit stops, `TRACESYSGOOD`, `GET_SYSCALL_INFO`, a call changed or skipped at its entry), `SINGLESTEP`, `LISTEN`, and the options strace -f and gdb follow children with: `TRACEFORK`, `TRACEVFORK`, `TRACECLONE`, `TRACEEXEC`, `TRACEEXIT`, `EXITKILL`, with `GETEVENTMSG`; a traced group stop its tracer sees; a traced thread's own exit. All in Go (`ptracesys.go`, `ptraceevent.go`) but one nucleus flag: `nu_uthread_create_from`'s pad word is now flags, and `UREGS_START_HELD` makes a new thread post an interrupt request before its first instruction (`thread_start_held` in `switch.asm`; ktest `uthread_start_held`), so a followed child stops for its tracer before it runs. `user/ptracetest2` (13 checks: a syscall tracer, a stepper counting 204 instructions across a SYSCALL, fork/thread/exec/exit events, EXITKILL, LISTEN) was written against the host's Linux and then passed on Burrow at its first boot.
Surprise:  that the nucleus could only stop a thread at a return to ring 3, and a brand-new thread never passes there before its first instruction (it leaves through `trap_resume`), so a "stop it at once" for a fork child would have let it run until its first tick. Linux also gives a skipped call an exit stop, and a seized tracee no legacy SIGTRAP after execve; the host showed both before Burrow had to.
Learned:   a step over SYSCALL is easiest as a signal: queue SIGTRAP for the thread at the end of the call, and the usual end-of-call delivery makes the stop where the call returns, while the TF left in the registers traps after the next instruction, exactly one step later.
Next:      W35-S04: strace on Burrow.
Links:     PIT-145, PIT-146, PIT-147

## 2026-11-26 — W35-S02 ptrace: attach, registers and memory
Did:       `ptrace` as strace and gdb need it to start: TRACEME, ATTACH, SEIZE, INTERRUPT, CONT and DETACH with a signal, KILL, signal-delivery stops, execve's SIGTRAP, PEEK/POKE, PEEKUSER/POKEUSER, GETREGS/SETREGS, GETFPREGS, GETREGSET/SETREGSET with the AVX state, GETSIGINFO; `/proc/<pid>/mem`, `process_vm_readv`/`writev`, `PR_SET_DUMPABLE`. A ptrace stop reuses S01's hold (a goroutine with the registers), so most of it is Go. The nucleus gained one call, `nu_uthread_xstate` (0x1031): Go only ever saw the 512-byte FXSAVE image, and gdb's `info registers` wants ymm. `user/ptracetest` passed its 15 checks on the host and on Burrow at the first boot.
Surprise:  every IDT gate was DPL 0, so an `int3` in a user program was a #GP and SIGSEGV, never a breakpoint; and `wait4` had written two bytes of a four-byte status since W10 (BUG-0121), which only ptrace's event bits notice. Under Yama's ptrace_scope 1 on the host, a test whose tracer is a sibling cannot pass as a user, so every tracer in ptracetest is an ancestor of its tracee (the parent-not-told case uses a grandparent).
Learned:   the restart rules belong after the tracer's choice: the call's fate depends on the signal finally delivered, so the stop shows -ERESTARTSYS and `restartFor` decides afterwards; the untraced path now uses the same two functions.
Next:      W35-S03: PTRACE_SYSCALL stops, SINGLESTEP (TF), the fork/clone/exec/exit events, group stops while traced.
Links:     BUG-0121, PIT-144, PIT-146, PIT-147

## 2026-11-26 — W35-S01 Stopped processes and job control
Did:       SIGSTOP, SIGTSTP, SIGTTIN and SIGTTOU stop a whole process and SIGCONT continues it (`kernel/proc/stop.go`), with `wait4`'s WUNTRACED/WCONTINUED, `waitid`'s WSTOPPED/WCONTINUED, SIGCHLD's CLD_STOPPED/CLD_CONTINUED, `/proc`'s T, SIGTTIN on a background read and SIGTTOU on a background write with TOSTOP; `user/stoptest` on the host and in `make ports-smoke`; busybox ash's Ctrl-Z, `jobs`, `bg`, `fg` in busybox-smoke and in st in x11-smoke.
Surprise:  how little the nucleus needed: nothing. A stopped thread is one whose answer Go has not sent, so the stop is a goroutine holding the saved registers. And the first SIGTSTP test passed by doing nothing: the child's group was orphaned (its parent's parent is init, in another session), where Linux drops terminal stops too. The suite: 116 of 117 jobs passed; storage-smoke on one CPU failed the Go kernel's gc_stress boot check under the load (BUG-0120, open, BUG-0021 again) and passed alone. A helper script's edit of ports.keys had failed on a trailing space in the file, and its run went on and passed without stoptest: caught before the commit.
Learned:   keep a stop off the dispatcher by construction (a goroutine for every held thread), not by checks at each caller.
Next:      W35-S02, ptrace: attach, registers and memory.
Links:     WAVE-35-debugging.md, PIT-142, PIT-143

## 2026-11-26 — W34 done: developer tools (M34)

**Did:** the wave in seven slices. git static with HTTPS over mbedTLS (S01), on Burrow against the host over HTTPS and ssh, with git's own 4871 test cases passing as on the host (S02); Neovim for musl (S03) on the screen console as a `TERM=linux` terminal and in st (S04); Geany building and running C with Burrow's gcc (S05); tmux, fzf, ripgrep and fd (S06); the M34 demo, less, the guide and the wave's docs (S07).

**Surprise:** how much of the work was the terminal, not the programs: the console had to answer queries, swallow strings it did not know, scroll in memory and stop waiting for the serial line before Neovim looked right on it. The kernel gaps were small and Linux-shaped: `restart_syscall`, file names in `/proc/<pid>/maps`, `waitid(P_PIDFD)` with `CLONE_PIDFD`, and a new session with no controlling terminal.

**Learned:** a program's own debug log (tmux `-vv`) or its own test suite (git's `t/`) found more, faster, than our traces; and a probe-based library (Qt's forkfd) means a system call is served whole or not at all.

**Next:** W35, debugging: stopped processes, `ptrace`, strace and gdb (the order the user set on 2026-11-26).

## 2026-11-26 — W34-S07 M34
Did:       `make dev-demo-smoke` (in `make test`): Burrow clones `tests/devdemo` from the host over HTTPS, adds a line to README.md in Neovim on the console, adds two lines to msg.h in Geany and builds and runs it with Geany's Make, runs make on the console, commits and pushes over ssh; the host's git fscks the push and checks it, and its gcc runs it; 12 pixel checks, 2.7 minutes under KVM. GNU less on DEVDATA (BUG-0118). `make run-unix` and `make usb-all` carry DEVDATA. ARCHITECTURE.md §7.19, PORTING.md's "Developer tools", DEVELOPING.md, RISKS R-14.
Surprise:  `git log` on the console stopped the first run: git pages through less, and Burrow had no pager at all. The suite: 116 of 117 jobs passed; cache-demo-smoke on one CPU read its warm file only 1.4 times faster than cold under the load (BUG-0119, open) and passed alone.
Learned:   a demo that types what a person would type finds what a scripted test pipes around.
Next:      W35, debugging.
Links:     WAVE-34-dev-tools.md, BUG-0118, R-14

## 2026-11-26 — W34-S06 tmux, fzf, ripgrep and fd
Did:       tmux 3.5a (over libevent and ncurses, with terminfo entries), fzf 0.67 (Go), ripgrep 16 and fd 10.5 (Rust, cross-built for musl with rustup's stable toolchain, installed in WSL with the user's go-ahead), all static on the DEVDATA disk; `make tmux-census` (76 calls, all served); `make tmux-smoke`: rg and fd's checks, tmux split and detached on the console and attached again from st, fzf's pick from rg's list opened in Neovim; 14 pixel checks.
Surprise:  tmux's client said "server exited unexpectedly" at once, yet the server lived: it got EIO reading the client's terminal, because Burrow took a process with no controlling terminal to have the console (BUG-0117). `tmux -vv`'s logs said so in one boot. On the host the census counted python3's `close_range` as tmux's: strace logged the vforked child's calls before its parent's `clone3` returned (`census-own.py` now learns parents first). tmux's release still asks configure for a yacc it never runs.
Learned:   a program's own debug log on Burrow is often quicker than any trace of ours: tmux named the failing read and its errno.
Next:      W34-S07, M34: the developer demo in one boot.
Links:     WAVE-34-dev-tools.md, BUG-0117

## 2026-11-26 — W34-S05 Geany
Did:       Geany 2.1 on the GTK disk (`scripts/gtk-geany.sh`, shared under `/opt/gtk`), its census folded into the GTK census (F9 and Shift+F9 on `tests/geany` under Xvfb), `make geany-smoke`: Geany in dwm builds `hello.c` with Burrow's gcc and runs its Makefile, "Compilation finished successfully." checked by pixel each time; 14 pixel checks.
Surprise:  Geany finds its data from where `libgeany` is mapped. On the host its binreloc took only `r-xp` lines of `/proc/self/maps`, and the string it looks up lies in an `r--p` segment now (a patch). On Burrow no file mapping had a name at all (BUG-0115). Then every build said "Compilation failed." though `hello` was there: GLib 2.90 reaps its children with `waitid(P_PIDFD)`, which W29 had left `-EINVAL` (BUG-0116). Serving it broke Qt in the suite: forkfd took the new answer to mean "pidfds here" and forked with `CLONE_PIDFD`, which Burrow ignored; that is served now too. On the host the census hung for two hours: Geany outlived its closed window and the script waited for it (now killed), and the host's gcc failed under the tree's `LD_LIBRARY_PATH` (wrappers).
Learned:   a census that waits for a program to exit needs a hard stop of its own; and a toolkit's view of a child's status is only as good as the wait call it chose, so check the call, not the output.
Next:      W34-S06, tmux, fzf, ripgrep and fd.
Links:     WAVE-34-dev-tools.md, BUG-0115, BUG-0116

## 2026-11-26 — W34-S04 Neovim on Burrow, and TERM=linux
Did:       `make nvim-smoke`: a login on the console with `TERM=linux` (the boot's `/bin/login` only), nvim with the user's own `init.lua` edits, saves and reopens a file on the screen console and in st under dwm, `:terminal` runs busybox sh; 15 pixel checks. The console answers device status reports and DA1 as Linux's console does, swallows DCS strings (BUG-0113), and scrolls in memory (BUG-0112); the serial line is asynchronous (PIT-141).
Surprise:  the console scrolled at 16 ms a line, every scroll reading 2.7 MB back from write-combining memory: `seq 1 3000` took 51 s. Once that was gone, the serial line was the console's limit, 0.2 ms a byte here, and it was why nvim still showed E1568 there: the TUI could read the console's answer only after its whole frame had gone out on COM1, past nvim's 100 ms. With the user's go-ahead the serial line is now written by a goroutine of its own (`uart.Queue`), flushed before every stop: no E1568, and a crash may lose the queue's tail. st answers in time. The suite then lost keys typed while a program exited, in go-smoke and in nvim-smoke on one CPU (BUG-0114): the keys files now wait for the next prompt. On one CPU E1568 stayed: the drainer's port writes never enter a scheduler and held Go's only P, so it now yields after every 16 bytes. With `TERM=linux` at the console's login node colours its numbers, so node-smoke's waits sat behind `ESC [ 33 m`: its keys (and `usb-all-node.keys`) export `NO_COLOR=1`.
Learned:   time the plain path before blaming the program: two `awk` loops (with and without `ESC [ H`) told the scroll from the serial line in one boot.
Next:      W34-S05, Geany.
Links:     WAVE-34-dev-tools.md, BUG-0112, BUG-0113, BUG-0114, PIT-140, PIT-141

## 2026-11-26 — W34-S03 Neovim for musl, and its census
Did:       `make nvim` (`scripts/nvim.sh`): Neovim 0.12.6 with its bundled dependencies, built with the ports' musl toolchain into `build/dev-root` (the DEVDATA disk). The dependencies are static; nvim runs on musl's loader so it can `dlopen` its seven tree-sitter parsers. `make nvim-census`: `tests/nvim/census.lua` headless and `tests/nvim/pty.py` (the TUI on a pty, `TERM=linux`) under strace, 57 calls, every one already served (`TestCensusNvim`).
Surprise:  CMake found iconv's header in the host's `/usr/include` and put it on every compile line, so glibc's headers broke nvim's build; the script now names musl's and refuses a host include path. My own cleanup of LuaJIT's shared library (`find -name '*.so*' -delete`) also took the parsers. nvim waits about a second for an answer to its background-colour query before it draws (PIT-141).
Learned:   a terminal program's census needs a pty run as well as a headless one: the TUI's start-up, its queries and SIGWINCH only show there.
Next:      W34-S04, Neovim on Burrow in st and on the screen console with `TERM=linux`.
Links:     WAVE-34-dev-tools.md, PIT-139, PIT-141

## 2026-11-26 — W34-S02 git on Burrow
Did:       `make git-smoke`: burrow clones list.sh's repository from the host over HTTPS and over ssh, commits, diffs and pushes back; every line matches the host's run, and the host's own git fscks the push. Burrow's static dropbear serves ssh on the host's loopback without root. `make git-tests`: 48 of git's own t/ files on Burrow under busybox, compared case by case with the host's run: all 4871 host passes pass.
Surprise:  test-lib takes Perl from `GIT-BUILD-OPTIONS` (`PERL_PATH`), not from PATH, so the host's run used `/usr/bin/perl` even with busybox alone in PATH: blanked for both sides. dropbear refuses an authorized_keys directory below a world-writable one (`/tmp`), so the test key lives under `$HOME`. No kernel change.
Learned:   the same busybox on both sides makes a test suite's differences the kernel's; anything the host has beyond it has to be taken away explicitly.
Next:      W34-S03, Neovim for musl and its census.
Links:     WAVE-34-dev-tools.md, PIT-137, PIT-138

## 2026-11-25 — W34-S01 git for musl, and its census
Did:       `make git` (`scripts/git.sh`): git 2.56.1 static for musl with HTTPS over the net ports' libcurl and mbedTLS, into `build/dev-root` and the ext2 DEVDATA disk at `/opt/dev` (its own CA bundle, `/opt/dev/bin` first in a login's PATH). `make git-census` runs `tests/git/list.sh` (commits, a merge, tags, gc of a hundred small files, clones, a push, a dumb-HTTP clone) under strace: 66 calls, only `restart_syscall` new (`proc/restart.go`, `-EINTR`). A trial boot ran the same list on Burrow in 8.3 s with the host's 32 lines exactly.
Surprise:  git 2.56 builds Rust by default (`NO_RUST`; Git 3.0 will need it), and git's Makefile clears `CURL_CFLAGS` unless `CURLDIR` is set. Nothing on Burrow needed changing: W33's ext2 writes made git's small files ordinary.
Learned:   fixed authors and dates make a git list's output a byte-for-byte test anywhere.
Next:      W34-S02, git on Burrow over HTTPS and ssh.
Links:     WAVE-34-dev-tools.md, PIT-137, PIT-138

## 2026-11-25 — W33 done: a file cache (M33)

**Did:** the wave in five slices. A page cache for ext2's and FAT's reads, with read-ahead, an LRU and generations so nothing stale is kept (S01); programs and private file mappings map its frames, shared and copy-on-write (S02); ext2 files written in place, only their changed pages, in the background (S03); the cache taking all free memory above a low mark and giving it back before the out-of-memory killer (S04); the M33 demo and the benches' budgets (S05).

**Surprise:** how little of a start was the CPU: gedit went from 4.2 s to 0.8 s and Node's start from 0.7 s to 0.19 s with no change to the loader, only by not reading the same bytes twice. The design changed once: dirty pages wait in the open file, not in the cache (S03), which kept the cache's coherence as S01 made it.

**Learned:** the Go kernel's heap is the one consumer of memory that cannot ask the cache to give way, so it gets a margin and a watcher; and a 1 GiB file read through busybox is now system calls, not the disk (R-09).

**Next:** W34, developer tools: git, Neovim, Geany.

## 2026-11-25 — W33-S05 M33
Did:       `make cache-demo-smoke` (in `make test`; `keys/cache-demo.keys`, `tests/smoke/cache-demo-check.py`): go-dev.img on a 2 GiB guest, every disk on virtio-blk. Under KVM: node -e 0 910 ms cold and 180 ms warm, python3 -c pass 220 and 90 ms, gedit 3.2 s and 1.2 s to its window; a 1 GiB file written from a 1 MiB chunk in 26 s with the kernel's own memory at 166 MB (no second copy), read back in 29 s cold and 11 s warm with 1 GiB cached, its md5 the host's three times; memtest 1200 MiB beside the full cache. The benches re-run under KVM: gtk-bench's warm first frame 374 ms and gedit 817 ms, 1.2x the host's (W32: 2.1 s and 4.2 s); node-bench's start-up 189 ms, 4.9x (budget was 35x); python-bench's 105 ms, 1.13x (12x); gcc-bench 2.0-4.7x (7-13x); budgets tightened to about twice the measurements. ARCHITECTURE.md §7.18; RISKS R-11 and R-13 re-scored to 1; PIT-112 and PIT-127 closed. The parallel suite: 102 of 107 jobs passed; cache-demo-smoke's timings went over budgets set from a quiet run (BUG-0109, budgets widened), go-smoke on one CPU lost two typed-ahead keys (BUG-0110, open), and regress and unix-smoke on four CPUs stalled with the host (BUG-0111, open); each passed alone.
Surprise:  the first boot waited out its whole limit: the cache held exactly the 1 GiB file after `drop_caches`, and the check wanted more than that.
Learned:   md5sum of a cached 1 GiB file takes 7-11 s: busybox reads it in small pieces, a system call each.
Next:      W34.
Links:     WAVE-33-file-cache.md, R-11, R-13, PIT-112, PIT-127, BUG-0109, BUG-0110, BUG-0111

## 2026-11-25 — W33-S04: memory pressure
Did:       the cache's low mark is the larger of RAM/8 and the nucleus's reserve plus 64 MiB (was a quarter of RAM); a watcher trims it back above the mark every 250 ms; `/proc/meminfo`'s `Slab` is the Go kernel's own memory. `make mem-smoke`'s second boot on a 1 GiB guest: a 900 MB file fills the cache to 740 MB, `memtest 700` gets its memory (57 MB left cached), the file still reads back, `memtest oom` is killed only with the cache empty. The suite: 103 of 105; the other two passed alone: usb-smoke's X half with Doom firing once again (BUG-0107, still open) and dev-smoke on one CPU reaching its power-off at the 120 s guard (BUG-0108: the guards doubled).
Surprise:  the new mem-smoke case passed before any S04 code: S01's reclaim on a failed allocation was already the whole of "the killer comes last"; S04's work was letting the cache grow further without starving the Go heap.
Learned:   the Go kernel's heap is the one consumer that cannot ask the cache for memory (it faults frames in through the nucleus), so its room is a margin and a quick watcher, not a request.
Next:      S05, the M33 demo.
Links:     WAVE-33-file-cache.md, PIT-135, BUG-0107, BUG-0108

## 2026-11-25 — W33-S03: writes in place
Did:       ext2 writes a file in place (`fs/ext2/blockfile.go`, `trunc.go`: only the blocks a range lacks are allocated, runs of blocks written at once, truncation frees what lies past the end); an open file on ext2 keeps only its changed pages (`proc/wblocks.go`) and writes them back in runs at 8 MiB, fsync, sync, last close, every 5 s from the syncer and before power-off (`System.FlushWrites`). FAT and memfs keep whole files. `gcc-ports-smoke` under KVM: busybox configured in 22 s (44), built in 111 s (235), the smoke 4 minutes (8); a 300 MB file written and its md5 checked, past the old 256 MiB cap. The suite: 103 of 105, the other two BUG-0106's one-shot check on a busy host, which passed alone; BUG-0106 is closed: such a timing is measured again once (`selftest.Within`).
Surprise:  the plan put dirty pages in the page cache; keeping them in the open file's contents was smaller and kept S01's generations as the whole coherence story.
Learned:   ext2 leaves a block's tail as it was past a file's end; growing a file must zero it, or old bytes come back.
Next:      S04, memory pressure.
Links:     WAVE-33-file-cache.md, R-11, PIT-134

## 2026-11-25 — W33-S02: programs mapped from the cache
Did:       `pagecache.Pin`, `Ref` and `Unpin`; ext2's and FAT's `CachedPage`; a fifth kind of user page in `kernel/proc` (`proc/cachemap.go`): a private file mapping or a program's segment maps the cache's own frame, copy-on-write, so programs that map a library share its frames; `Mapped` in `/proc/meminfo`. BUG-0103: echocheck takes a line whose start echoed and whose rest differs as garbled, lets Shift, Ctrl and Alt up and types it again (`SENDKEYS_GARBLE` tests it). The parallel suite passed 102 of 105 jobs; the three passed alone: two guest timing checks on a host busy with a side session's site build (BUG-0106) and Doom firing once on entering E1M1 in usb-smoke's X half (BUG-0107), both open.
Surprise:  the gain over S01 is small (gtkbench warm 366 to 342 ms, node 210 to 180 ms): once the pages are cached, copying 4 KiB is cheap next to a fault's round trip; what S02 saves is memory, one copy of a library for every process.
Learned:   the cache page fits the machinery W18 built for shared memory almost unchanged: an owner outside the process, counted while mapped, never freed here.
Next:      S03, writes through the cache.
Links:     WAVE-33-file-cache.md, PIT-133, BUG-0103, MEMORY_MAP.md

## 2026-11-25 — W33-S01: the page cache, for reads
Did:       measured first: gtkbench's first frame 2.2-2.6 s with its libraries on ext2, 0.41-0.43 s with the same 72 MB in `/tmp`. Then `kernel/pagecache` (pages of files in frames, read-ahead, an LRU, generations so nothing stale is kept), ext2 and FAT reading through it, a program's failed allocation reclaiming from it, `Cached` in `/proc/meminfo` and `/proc/sys/vm/drop_caches`. `make cache-bench`, KVM cold and warm: gtkbench 3159 and 366 ms, `node -e 0` 4800 and 210 ms, a 33 MB read 3890 and 330 ms; under TCG 10.6 and 9.1 s, 15.9 and 6.9 s, 10.5 and 5.3 s: there a start is mostly emulated CPU (relocating libraries), so the cache saves less. The suite's first run caught qt-x11-smoke's session racing (qtpad, faster now, opened its file before qtdemo's window was reported; qtpad now starts after that report) and BUG-0099 a second time (an overshooting sleep round is slept again once); the second suite passed 104 of 105 jobs, virtio-smoke on four CPUs losing a Shift release (BUG-0103, open), and that job passed alone. `make usb-all` adds a GTKDATA partition (gedit on the stick for a real PC).
Surprise:  Node gained most (23 times): its 110 MB binary is read by fault-around, 64 KiB a fault, and every fault went to the disk.
Learned:   reads take no lock against ext2's writes, so "invalidate on write" is not enough; a generation taken at open, which a fill must still match when it ends, is what keeps a stale page out.
Next:      S02, programs mapped from the cache's frames.
Links:     WAVE-33-file-cache.md, PIT-131..136, R-13

## 2026-11-25 — W32 done: GTK (M32)

**Did:** the wave in six slices. Xorg 21.1 in place of TinyX, with XKB and XInput 2, every X smoke passing on it (S01); the GTK 3 stack cross-built for musl as shared libraries on its own ext2 disk, its census (S02); GTK 3 on Burrow, typed into and clicked with the tablet (S03); gedit with Adwaita's icons as PNGs, saving to the ext2 home across a reboot (S04); W15's Qt drawing in X over xcb (S05); the M32 demo in one session and `make gtk-bench` (S06).

**Surprise:** the toolkits asked almost nothing of the kernel (an `inotify` flag, `faccessat2`'s no-follow, `recvmsg` past 1 MiB); the work was in the builds (meson and CMake cross files, ICU, icons without an SVG loader) and in the test harness: keys lost under load (BUG-0098) and dwm losing the first chord after X starts (BUG-0101), whose first fix rested on a cause never caught in the act.

**Learned:** a start-up of eight to ten times the host's is the loader reading shared libraries from disk every time; drawing is near the host's. The file cache is the next thing that makes the desktop faster.

**Next:** the file-cache wave (PIT-127, RISKS R-13), then the server track.

## 2026-11-25 — W32-S06 M32
Did:       `make gtk-demo-smoke` (in `make test`): the widget factory, st, qtpad over xcb, NetSurf and gedit tiled by dwm in one session started from `~/.xinitrc`, then one at a time in monocle (two files saved, a line run in st, a switch clicked with the tablet), Doom over NetSurf on tag 2; 24 pixel checks, e2fsck and debugfs; four CPUs and one. `make gtk-bench`: `user/gtk/gtkbench.c` and gedit's start through `stopwatch` (`xfocus -e`) on Burrow and on the host's Xvfb, budgets per ACCEL. `make run-unix` attaches the GTK and Qt disks.
Surprise:  the demo's first Alt+m did nothing in three boots of three, while every later chord worked: BUG-0101's real cause was dwm ungrabbing all its keys on the `MappingNotify` of Xorg's first key, not the bar's order. The morning's fix had passed two suites.
Learned:   NetSurf's libnsfb window has no name or class; wait for it by its log.
Next:      the file-cache wave.
Links:     WAVE-32-gtk.md, BUG-0101, R-13, PIT-127

## 2026-11-25 — BUG-0101, BUG-0098: the suite's last three flakes
Did:       dwm grabs its keys before it maps its bar (`user/x11/patches/dwm-grab-before-bar.patch`), so `xfocus -w dwm` means its chords work (BUG-0101); `echocheck.typed_ahead` takes a line typed while the program before it still ran as echoed (go-smoke's `c` + `hi\n$ ` + `d /etc...`); `smoke.sh` types a key every 0.1 s held 50 ms on boots with QEMU's usb-kbd (`SENDKEYS_KEY_DELAY_S`, `SENDKEYS_HOLD_MS`).
Surprise:  go-smoke's "invisible byte" was no lost key at all: the `c` had echoed before `cat`'s output, and the retype was the check's mistake.
Learned:   read the raw log byte by byte (`od -c`) before naming a cause; the cleaned log hid where the echo went.
Next:      W32-S06, the M32 demo.
Links:     BUG-0101, BUG-0098

## 2026-11-25 — W32-S05: Qt over xcb
Did:       Qt's xcb platform beside linuxfb in the same static binaries: `scripts/qt-xcb.sh` (the xcb-util libraries, libxkbcommon, a sysroot for Qt's CMake), qtbase rebuilt with `-xcb -xkbcommon`, `startx` sets `QT_QPA_PLATFORM=xcb`, qtdemo and qtpad as windows dwm tiles; `make qt-x11-smoke`; qtpad over xcb in `make qt-census`. BUG-0102: `recvmsg` past 1 MiB was `EINVAL`. Fetched: xcb-util-renderutil, xcb-util-cursor, libxkbcommon (GitHub's tag archive), bison, each pinned; W24's xcb-util sources reused.
Surprise:  the hard part was the build, not Burrow: CMake looks for every path under its roots (a root of `/` found the host's X headers), and Qt's FindXCB links libxcb.a alone, so its Xau and Xdmcp objects went into Qt's copy. Burrow's part was one limit shown as an error, and dwm keeping the focus on a full-screen window.
Learned:   the dump's per-thread history named the call (`recvmsg` = -22) before any logging did.
Next:      S06, M32: the demo on go-unix.img with GTK, gedit, Qt, NetSurf and st together.
Links:     BUG-0102, WAVE-32-gtk.md

## 2026-11-25 — W32-S04: gedit
Did:       gedit 51.1 and its eleven libraries for musl on the GTK disk (`scripts/gtk-gedit.sh`), Adwaita's icons as PNGs made by the host (`scripts/gtk-icons.sh`), `/opt/gtk/bin` in a login's `PATH`, gedit in the GTK census, and `make gtk-editor-smoke`: a line typed into gedit and saved to the ext2 home, there after a reboot, `e2fsck` clean. BUG-0100: `faccessat2` refused `AT_SYMLINK_NOFOLLOW`.
Surprise:  gedit ran on Burrow at the first boot and drew as on the host; the work was the build: ICU's data is built only with its tools, enchant's manual needs groff's HTML device, gedit always makes introspection data, and an index for hicolor hid GTK's own icons (the widget factory aborted). Fetched: gedit, libgedit-gfls, -amtk, -gtksourceview, -tepl (GitLab tag archives), libpeas, gspell, enchant, libhandy, gsettings-desktop-schemas, adwaita-icon-theme, ICU, gettext, each pinned.
Learned:   a small index file can hide a fallback; check what the toolkit itself carries before writing one.
Next:      S05, Qt's xcb platform beside GTK.
Links:     BUG-0100, WAVE-32-gtk.md

## 2026-11-25 — BUG-0098: typed lines checked before their Enter
Did:       `tests/smoke/echocheck.py`: sendkeys waits for a typed line's echo before the Enter, and types it again after Ctrl-U when it came back a key short; editors' lines between `echocheck: off`/`on`; smoke.sh's cleaned log drops what the console erased. Proven with `SENDKEYS_DROP` on go, busybox, dev and python smokes.
Surprise:  a report-only pass over three smokes found one line with no clean echo, vi's, and the first near-miss rule took vi's own drawing for a lost key; editors are now named in the keys files instead of guessed.
Learned:   check a lossy channel at the receiving end, and survey before acting on a heuristic.
Next:      W32-S04, gedit.
Links:     BUG-0098

## 2026-11-24 — W32-S03: GTK 3 on Burrow
Did:       `make gtk-smoke` (in `make test`): Xorg and dwm with GTK's widget factory, typed into and clicked with the tablet, its page changed, then gtk3-demo's Builder demo from st; every step waited for on the screen, 19 pixel checks, four runs on four CPUs and on one. BUG-0097: `inotify_add_watch` refused `IN_UNMOUNT`, and glib's file monitor asked again and again.
Surprise:  the smoke passed on its first run; the probes did the work: two screen dumps chose every pixel, and the keys that did not do what I expected (Ctrl+PageDown in an entry, a demo that runs another program by name) were found there, not in the suite.
Learned:   probe with screen dumps first, then write the checks from what is on the screen.
Next:      S04, gedit: its libraries, an icon theme and an SVG loader, and `/opt/gtk/bin` in `PATH`.
Links:     BUG-0097, WAVE-32-gtk.md

## 2026-11-24 — W32-S02: the GTK stack for musl, and its census
Did:       `scripts/gtk.sh` builds GTK 3.24.52 and its stack (glib 2.90, pango 1.58, cairo 1.18, HarfBuzz 15, gdk-pixbuf 2.44, atk, fontconfig 2.18, libxml2 2.15 and the X client libraries) as shared libraries under `/opt/gtk`, on the ext2 `GTKDATA` disk; `make gtk-census` runs the widget factory and the demo on the host's Xvfb: 64 calls, every one served. Downloads: those sources (GNOME's and fontconfig's sums checked), meson 1.12.1.
Surprise:  how little was Burrow's: the kernel needed nothing new, and a probe boot drew the widget factory exactly as the host's Xvfb did. The slice's work was the cross build: libffi installing into `lib64`, pango wanting a fontconfig newer than freedesktop's release page lists, meson 1.12 skipping its exe wrapper for sanity checks, GTK finding glib's tools through glib's pkg-config file.
Learned:   a host that can run the target's programs (musl's loader on the build machine) is worth having: meson's checks, the census and a first look all ran before Burrow booted.
Next:      S03, GTK on Burrow as a smoke: the widget factory and the demo driven by keys and the tablet, the inotify loop, icons. The two parallel suites after S02 each lost one job to keys dropped while a command line was typed (usb-smoke's X half, python-smoke), both passing alone; committed on the user's word with that noted.
Links:     PIT-127..130, WAVE-32-gtk.md

## 2026-11-24 — W32-S01: Xorg 21.1 in place of TinyX
Did:       Xorg 21.1.26 with fbdev and evdev, xkbcomp and xkeyboard-config cross-built for musl with W30's GCC (`scripts/xorg.sh`, `make xorg`); `/opt/x11/bin/X` starts it for `startx` and every smoke; `user/x11/xi2test` proves XKB and XInput 2 in `x11-smoke`'s second boot. Before starting, the sources showed kdrive has no `Xfbdev` since 1.20 and that GTK 3.24 and Qt 6.12 fall back without XKB and XInput 2; the user chose Xorg anyway, then gedit for S04 and Qt's xcb for S05. Downloads: the X.Org server (1.20.14 to read, 21.1.26), GTK 3.24.52 (to read), pixman, libxkbfile, libXfont2, libxcvt, xkbcomp, xkeyboard-config, the two drivers, libevdev, libpciaccess (its header and a static library), mtdev (Debian's mirror), libXi, libXfixes, meson 1.9.1 from PyPI.
Surprise:  Xorg needed almost nothing from the kernel: a `/sys` link for fb0 and event-device writes (BUG-0095). The real bug was a keymap: without hotplug Xorg gives the core keyboard xfree86's keycodes until the first key, and NetSurf, which reads the map once, lost PageDown (BUG-0094). Found by running the same NetSurf binary on the host's Xvfb, where it worked. Then the parallel suite's one-CPU X runs lost Xorg to BUG-0096, a kernel bug older than W32: a signal pending when `rt_sigreturn` finished made Burrow restart it as a call when the restored RAX was `-EINTR`; Xorg's SIGALRM around `epoll_wait` hit it every few seconds.
Learned:   when a client works on one server and not another, run the same binary on both before reading either's source.
Next:      S02, the GTK stack for musl and its census.
Links:     BUG-0094, BUG-0095, BUG-0096, PIT-126..130, WAVE-32-gtk.md

## 2026-11-24 — R-11: ext2's metadata waits for a sync
Did:       the first step of faster small-file writes (between W31 and W32, the user's call). An ext2 operation still writes its inodes, directories and data at once, but its bitmaps, the group descriptors and the superblock wait in memory, and the disk is flushed only by `FS.Sync` (`fs/ext2/sync.go`): `vfs.Sync` asks every mounted file system for `sync`, `syncfs`, `fsync` and `fdatasync`, before a restart or a power-off (`cmd/kernel/power.go`, the console's poweroff), and every 5 s (`cmd/kernel/syncer.go`). `TestMetadataWaitsForSync` counts no flush and an unchanged superblock until `Sync`, then e2fsck; the tests' `mountRW` syncs when done, as an unmount would. The all-programs stick gained NODEDATA earlier the same day.
Surprise:  `gcc-ports-smoke` under KVM: busybox's tarball unpacks in 20 s instead of 62, configure 44 s instead of 57, make 235 s instead of 316; the smoke 6 min 54 s. Every ext2 smoke's e2fsck still passes after power-off.
Learned:   the flush and the two metadata writes, not the data, were two thirds of an unpack.
Next:      real write-back of dirty blocks when it matters (R-11's step 1); W32, GTK.
Links:     R-11, ADR-0010

## 2026-11-24 — W31 done: Node.js (M31)

**Did:** the wave in six slices. Node 24 cross-built for musl with W30's compiler on its own ext2 disk, its census with and without the JIT (S01); Node on Burrow, the JIT included, with nothing new asked of memory (S02); 2052 of the 2059 `test/parallel` files that pass on the host pass on Burrow, the rest named, through BUG-0085..BUG-0092 and inotify (S03); http, https, fetch and DNS with no kernel change (S04); npm from a registry on the host with a C++ addon built on Burrow, Node made dynamic for it (S05); the M31 demo in one boot and `make node-bench` (S06).

**Surprise:** V8's JIT, the wave's biggest risk, needed nothing: W18's areas and W20's shootdown carried it. What Node found was ordinary Unix: terminals, FAT lookups, `/dev/stdin`, argument strings, socket options, stat's nanoseconds.

**Learned:** run the upstream suite before the smokes: after S03 the network and npm needed nothing from the kernel.

**Next:** W32, GTK (E29); BUG-0093 stays open (RISKS R-12); ext2 write-back (R-11) is the user's call.

## 2026-11-24 — W31-S06 M31
Did:       `make node-demo-smoke` (in `make test`): burrow npm-installs from the host's registry (`tests/smoke/npm-serve.sh`, now shared with node-npm.sh), node-gyp builds the addon, `tests/node/demo.js` fetches over HTTPS, runs a worker pool on every CPU, uses semver and the addon and serves a report `tests/smoke/nodedemo-host.py` checks (the pool's sum by its closed form); 93 s under KVM. `make node-bench` (not in make test): start-up, a JIT loop, JSON, an HTTP round trip and the pool beside the host's, KVM budgets from two runs. ARCHITECTURE.md §7.16, PORTING.md's Node section, RISKS R-12, the roadmap and backlog.
Surprise:  start-up is 24 times the host's, and 0.7 s of it is reading node's pages from ext2 again at every start (PIT-112): from `/tmp` it starts in 0.17 s. The first demo run failed on an expired certificate (a fixed 2030 clock against a certificate made today) and then waited 25 minutes for its timeout; `sendkeys.py` now stops at the first PANIC or FAIL line and quits QEMU after the dump.
Learned:   a failure the log already shows should end the run; a timeout should be for hangs.
Next:      W32, GTK.
Links:     WAVE-31-node.md, R-12, PIT-112

## 2026-11-24 — W31-S05: npm and a native addon
Did:       `make node-npm-smoke` (in `make test`): `scripts/npm-packages.sh` pins semver, debug and chalk with their dependencies (nine tarballs, sha512) and `tests/smoke/npm-registry.py` serves them on the host as registry.npmjs.org would, with `tests/node/addon` packed beside them; burrow on go-unix.img `npm install`s the ten packages into a home (about 12 s under KVM), node-gyp builds the N-API addon with Burrow's `g++`, make and python3, `tests/node/npm_check.js` loads every package and the addon, and `npx semver` runs. Node is now built `--partly-static` (musl dynamic, libstdc++ inside), and the ext2 root's `/etc/ld-musl-x86_64.path` names `/opt/gcc/lib64`.
Surprise:  a `--fully-static` Node cannot load any addon: static musl has no `dlopen` ("Dynamic loading not supported"), which the census never touched. Then the addon built but would not load: `libstdc++.so.6` sat outside musl's default path, and W30's C++ test had hidden that with `LD_LIBRARY_PATH`. Busybox's `time` is an applet in ash, so `time npm ... > log 2>&1` put time's report into the log. A keys file keyslint refused cost a 30-minute timeout; smoke.sh now lints it before the boot.
Learned:   a test that sets up its own environment can hide exactly what a user's program will meet; the addon test loads with nothing set.
Next:      W31-S06 (M31): the demo in one boot, `make node-bench`, the docs.
Links:     W31-S05

## 2026-11-23 — W31-S04: Node on the network
Did:       `make node-net-smoke` (in `make test`): `tests/smoke/node-net.sh`, W29's `python-net.sh` with Node's names, boots go-busybox-dhcp.img with NODEDATA and NODETESTS on virtio-blk beside net-smoke.sh's host servers. `tests/node/net_check.js` fetches over http and https with the test CA, sees another name and an unknown CA refused, runs `fetch` (undici) over http and, in a child with `NODE_EXTRA_CA_CERTS`, over https, echoes 64 clients at once over TCP and over a Unix socket, and looks names up with `dns.lookup` (getaddrinfo, `/etc/hosts`) and `dns.resolve4` (c-ares, `/etc/resolv.conf`). Then `tests/node/serve.js` serves the disk on 8000 and the host fetches through hostfwd (`fetch.py sha` now takes the closing path). 40 s under KVM, 101 s under TCG on one CPU.
Surprise:  nothing in the kernel needed changing: Node's own network tests in S03 (BUG-0086..BUG-0088, the multicast options) had already found what its network asks of Burrow.
Learned:   running an upstream suite before writing a smoke turns the smoke into a check that stays fixed, not a bug hunt.
Next:      W31-S05, npm and a native addon (the pinned packages from a local registry; node-gyp with Burrow's g++).
Links:     WAVE-31-node.md, W29-S04

## 2026-11-23 — W31-S03: Node's own tests on Burrow
Did:       `tests/node/run.js` runs Node's `test/parallel` files the way `tools/test.py` does (each with its `// Flags:`, several at once, a timeout each); `tests/node/test-list.txt` is the 2059 files that pass on the host with this build (`make node-host-tests`, 43 s); `make node-tests` (not in `make test`) runs them on Burrow from the NODESUITE disk, results in the home read back with debugfs and a lower-case `nt:` line per file on the serial line (so a hung run still reports), and `tests/node/compare.py` wants each host pass to pass or be named in `tests/node/skips.txt`. 96 files differed at first; now 2052 pass and 7 are named (BUG-0093, open; busybox's `pwd`; no `python3` on that boot; two 2 GiB `/tmp` checks; no IPv6 on eth0; a 2 s spawn under load). Kernel: BUG-0085 (FAT lookups reread big directories a sector at a time: 36 s for a trivial test, now 1 s; the run 2 h 43 min to 35 min), inotify for `fs.watch` (52 files), BUG-0086 (`/dev/stdin` and friends, pipes through `/proc/self/fd`, `EISDIR`, short `writev`), BUG-0087 (socket permissions on `connect`), BUG-0088 (`SO_LINGER` resets, privileged ports), multicast options, BUG-0089 (argument strings laid out downwards: `node --title` crashed), BUG-0090 (`EXDEV` first), BUG-0091 (`RLIMIT_FSIZE`), BUG-0092 (stat's nanoseconds, statx's device). Userland: busybox `mkfifo`, fractional `sleep`, `touch -t`; `/usr/bin/env` and `nobody` on the ext2 root. `node-smoke` runs `tests/node/smoke-list.txt` (nine of them, 5 s under KVM).
Surprise:  the slowest thing about Node on Burrow was the FAT driver, not Node: every `stat` in a 2059-file directory read the whole directory again. And the bug with the widest reach was in `statx`, not `stat`: device 0 for every file, so Node could never tell two names of one file apart.
Learned:   a big upstream test suite finds what a census cannot: the census proves each call is served, the suite proves each answer is Linux's (errno order, struct options, the stack's layout, a magic link through another link).
Next:      W31-S04, Node on the network; BUG-0093 when a run catches it again.
Links:     BUG-0085..BUG-0093, WAVE-31-node.md

## 2026-11-23 — W31-S02: Node on Burrow, without the JIT and with it
Did:       `make node-smoke` (in `make test`): burrow logs in on go-unix.img with a fresh ext2 root, NODEDATA at `/opt/node` and the NODETESTS disk of `tests/node` at `/mnt` (`node-tests.img`), all on virtio-blk; `node -e` and `tests/node/census.js` with `--jitless` and then with V8's JIT (every area, about 6 s each under KVM), then the REPL typed into; e2fsck afterwards. Nothing V8 or libuv asked of memory or the scheduler was missing: the census's 87 calls were enough, generated code and all. The REPL found BUG-0084: a blocked `epoll_wait` on the console never counted as a reader, so the console kept the keys.
Surprise:  the JIT just worked on its first boot: `mprotect` between writable and executable, V8's huge reservations (PIT-121, PIT-122) and the worker threads on four CPUs needed nothing new.
Learned:   every way of waiting must count the same: a rule written for `poll` (a poller is a reader) was missing for epoll, the way libuv waits.
Next:      W31-S03, Node's own tests on Burrow.
Links:     BUG-0084, PIT-121, PIT-122

## 2026-11-23 — W31-S01: Node cross-built for musl, and its census
Did:       `scripts/node.sh` (`make node`): Node 24.22.3 (pinned by sha256 in `~/.cache/burrow-node`) built `--fully-static` with W30's cross GCC 14 into `build/node-root` (181 MiB); `build/node-data.img`, the ext2 NODEDATA disk, mounted at `/opt/node` (`kernel/cmd/kernel/disks.go`), `/etc/profile` reads its `node.env` and adds `/opt/node/bin`. `tests/node/census.js` (files, child processes, worker threads, TCP and Unix sockets, HTTP and fetch, crypto, zlib, timers and a signal, os) under strace on the host, `--jitless` and with the JIT: 87 calls (`tests/regression/census-node.txt`, `make node-census`, `TestCensusNode`). Three had no handler: `capget`/`capset` now answer what Linux does for the same ids (`kernel/proc/caps.go`), the io_uring calls `ENOSYS`.
Surprise:  gyp's ninja generator refuses V8's inspector headers, a target that lists both toolsets whatever configure decides, so the build uses gyp's make files. Two of census.js's own steps were wrong about Node, not Burrow: `--jitless` has no WebAssembly, so no `fetch` (undici's parser), and a signal listener does not hold the event loop open, so the host's Node exited before its own SIGUSR2 arrived.
Learned:   run a census on the host's own Node too before blaming the build: two of three failures were the test.
Next:      W31-S02, Node on Burrow, first `--jitless`, then with the JIT (PIT-121, PIT-122).
Links:     PIT-121..PIT-125, WAVE-31-node.md

## 2026-11-23 — E32.F01: the suite in parallel
Did:       `make ACCEL=kvm test-par` (docs/05-testing/PARALLEL_SUITE.md): every target of `make test` after the quick serial steps is a job, on 4 CPUs and on 1, in its own `build/par/<cpus>/<target>` (`OUT`, which the scripts see as `SMOKE_OUT`), with its own block of host ports (`PORT_BASE`, `tests/smoke/ports.sh`) and every disk it does not own attached `snapshot=on` by smoke.sh. `tests/parallel.py` builds the images first from make's own database, runs four jobs and at most twelve guest CPUs at once, longest first, never retries, and calls a job three times past its last time a hang; `tests/parcompare.py` checks a run against a serial log's PASS lines. 89 jobs in 51-53 minutes, where the serial suite takes about seven hours for both counts; runs 4, 5 and 6 green in a row with no serial PASS line missing, and the serial `make test` on 4 CPUs green with `OUT` unset.
Surprise:  the first run failed only where ssh met the Windows drive: a key under `/mnt/c` is mode 0777, which OpenSSH refuses, so the ssh folders stay on Linux's file system, one per job. The two waits that load found were both keys arriving early: the Enter after a long line on QEMU's USB keyboard (its queue holds 16 events; `keyslint: waits for the echo`) and `exit`'s first key echoed before ash's prompt.
Learned:   a parallel suite is a load test of every wait in every keys file; each failure was a wait that the serial suite's idle host had hidden.
Next:      W31-S01, Node 24 cross-built for musl, and its census.
Links:     E32.F01, BUG-0033

## 2026-11-22 — The first real PC boots Burrow to a login
Did:       a Lenovo ThinkCentre E73 (i5-4430S, Intel H81, AMI UEFI) boots `burrow-all-usb.img` from a USB stick to `burrow login:`; root runs Python 3.14, Freedoom and the X desktop with a USB keyboard and mouse. Twelve bugs from the firmware's first line to the login, each found from a photo of the screen: the loader's lines and the Go kernel's panic on the screen (BUG-0071, BUG-0073), memory the firmware keeps (BUG-0072), one CPU above 4 GiB (BUG-0074), the xHCI's BAR, port routing, port power and hot-plug (BUG-0075, BUG-0076, BUG-0078), enumeration tries, control-transfer errors and retries (BUG-0079..0081), the boot waiting for a late stick (BUG-0082), and a report of a missing root plus `dmesg` (BUG-0077). The stick now carries GCCDATA and PYDYN when they are built.
Surprise:  QEMU hid every one of them: its firmware leaves page 1 free, its xHCI keeps its capabilities in 16 KiB, powers its ports and never loses a packet, and its USB stick is there the moment the drivers start.
Learned:   On a machine with no serial cable, the first fix is always to make the failure visible; each photo then named the next bug.
Next:      BUG-0083 (Doom in X from st), a parallel test suite (E32.F01), then W31.
Links:     BUG-0071..BUG-0083, REAL_HARDWARE.md

## 2026-11-22 — W30 done: GCC (M30)

**Did:** the wave in six slices. GCC 14.3, binutils 2.44 and make 4.4.1 cross-built static for musl on their own ext2 disk, with a census of their calls on the host (S01); C compiled on Burrow and compared with the host's run of the same list (S02); Lua and busybox built from their tarballs with `make -j4` on Burrow, which found BUG-0069 (`pselect6`'s signal mask, make's jobserver) and BUG-0070 (Linux's 2 MiB of `execve` arguments) (S03); C++20 with libstdc++, static and dynamic, and `dlopen` (S04); a second CPython on musl's loader whose pip builds a C extension with Burrow's gcc, and both REPLs saying `on burrow` (S05); the M30 demo in one boot and `make gcc-bench` (S06).

**Surprise:** the compiler needed almost nothing new: two kernel bugs, both from make, and none from gcc, as, ld or libstdc++. Meanwhile the first real PC (a ThinkCentre E73) went from a still screen to the Go kernel's drivers through six bugs, each found by making the previous stop visible (BUG-0071 to BUG-0076).

**Learned:** a stop nobody can see is the worst bug a real machine has: each stage that owns the screen must hand its last words back when it dies.

**Next:** the E73's USB fixes (BUG-0077..0082: it boots to a login and runs Python, Doom and X), the GCC disk on the stick, then a parallel test suite (E32.F01, decided before Node so every Node slice gains from it), then W31, Node.js (E28), then W32, GTK (E29).

## 2026-11-22 — W30-S06 M30
Did:       `make gcc-demo-smoke` (in `make test`): one boot builds Lua with `make -j` on every CPU, the C++ list and pip's C extension (`tests/gcc/demo.sh`), compared line by line with the host's run; `make gcc-bench`: compile times beside the host's with KVM budgets (`tests/smoke/gcc-budgets.py`); the wave's docs; the waves index had W29 still "in progress".
Surprise:  `make -j4` makes Lua only 2.5 times faster on four CPUs: its archive and link steps run alone. A gcc-tests disk older than the Makefile's file list kept old files (S05); the image now depends on the Makefile.
Learned:   Measure a bench once before writing its budget, and write the budget as a margin over the measurement, never a guess.
Next:      the E73's next photo; then W31.
Links:     WAVE-30-gcc.md, BUG-0069..0076

## 2026-11-22 — W30-S05 A dynamic python3 builds a C extension
Did:       `make python-dyn` builds a second CPython 3.14 on musl's loader with its extension modules as shared objects (the `PYDYN` disk at `/opt/pydyn`, its sysconfig naming Burrow's `gcc`); `make gcc-pyext-smoke` (in `make test`) makes a venv on Burrow, pip builds `tests/gcc/pyext` (a C extension with its own PEP 517 backend) with Burrow's gcc, and `check.py` imports it beside the shared `zlib`, `sqlite3`, `ssl` and `hashlib`; `compare.py` wants the host's lines. Both pythons' REPL banners say `on burrow` (`scripts/python-banner.sh`); `sys.platform` stays `linux`.
Surprise:  Nothing in the kernel: `dlopen` of 60 shared modules, pip and a compile all worked on the first boot that reached them. Two test mistakes: a disk image older than the Makefile's new file list kept the old files, and `check.py`'s last line broke `compare.py`'s "ends in done" rule.
Learned:   A build backend in the package's own tree needs no setuptools, which keeps the test free of downloads; a real PyPI package needs setuptools and waits for one.
Next:      S06: the M30 demo in one boot and `make gcc-bench`.
Links:     WAVE-30-gcc.md

## 2026-11-22 — W30-S04 C++ on Burrow
Did:       `make gcc-smoke` boots a second time on the same ext2 root and runs `tests/gcc/cxx.sh`: a C++20 list (exceptions across frames and threads, `std::thread`/`async`/atomics, `std::filesystem`, iostreams) built static and dynamic against `libshapes.so` and `libstdc++.so.6`, a `dlopen` plugin, and `cxxtest` rebuilt from source; `compare.py` wants the host's 20 lines.
Surprise:  Nothing broke: S02 and S03 had already found what g++ needs (the loader in `/lib`, `pselect6`'s mask, Linux's argument sizes). A static C++20 program takes 50 s to compile under KVM, four times the host.
Learned:   A second boot on the same root is a cheap way to add checks to a smoke whose expect file is append-only, and it also proves the root survives a reboot after a build.
Next:      S05: a dynamic python3 built for musl's loader, and pip building a C extension with Burrow's gcc.
Links:     WAVE-30-gcc.md

## 2026-11-22 — W30-S03 make -j4 builds Lua and busybox on Burrow
Did:       `make gcc-ports-smoke` (not in `make test`): `tests/gcc/ports.sh` unpacks Lua's and busybox's source tarballs with busybox `tar` on the ext2 home and builds them with `make -j4` on four CPUs (busybox out of tree with Burrow's own configuration, `build/busybox.config`), runs what they built, and `compare.py` wants the host's `port:` lines. busybox gained the applets a build calls (`awk`, `cmp`, `diff`, `patch`, `install`, `find`'s predicates, `tar` with gzip and bzip2, ...).
Surprise:  Two kernel bugs a host simulation could not show: `make -j4` hung on its first four jobs, waiting in `pselect6` for a `SIGCHLD` only its mask argument unblocked, which was ignored (BUG-0069); and busybox built with no applets because `execve` refused `sed` with 600 file names (256 arguments at most, BUG-0070) and Kbuild went on. Burrow builds busybox 18 times slower than the host; unpacking its 4,500 files takes a minute.
Learned:   A script that ignores a failed command builds something broken rather than failing: check what a build made by running it.
Next:      S04: the C++ list (exceptions, threads, `std::filesystem`, streams, a shared library, `dlopen`) and `cxxtest` rebuilt in `gcc-smoke`.
Links:     BUG-0069, BUG-0070, WAVE-30-gcc.md

## 2026-11-22 — W30-S02 Compiling C on Burrow
Did:       `make gcc-smoke` (in `make test`): burrow logs in on go-unix.img with a fresh ext2 root, `GCCDATA` and the `GCCTESTS` disk of `tests/gcc` (at `/mnt`) on virtio-blk, and runs `tests/gcc/list.sh` in the home: a static hello, a static library through `ar` and `ranlib`, `-O2 -g -pthread` read back by `nm`, `objdump` and `readelf`, a dynamic hello on musl's loader, C++; `tests/gcc/compare.py` wants its lines the same as the host's run of the list with the same toolchain; e2fsck afterwards. Every root `scripts/mkroot.py` makes now has `/lib/ld-musl-x86_64.so.1` (`ROOT_LIB`, `--extra build/root-lib`).
Surprise:  Nothing in the kernel: the list runs in 16 s under KVM on four CPUs. busybox's `command -v` prints only its first name.
Learned:   Compare against the host's run of the same build rather than a hand-written expect list: a wrong answer shows as a difference.
Next:      S03: `make -j4` builds Lua and busybox on Burrow; busybox gets the applets a build calls.
Links:     WAVE-30-gcc.md, BUG-0068

## 2026-11-22 — W30-S01 GCC cross-built for musl, and its census
Did:       `scripts/gcc.sh` (`make gcc`): GCC 14.3.0, binutils 2.44, GMP, MPFR, MPC and make 4.4.1 from ftp.gnu.org, signatures checked against GNU's keyring once and sha256 pinned; a cross binutils and GCC 14 for the host, then the native toolchain built by them, every program static for musl, `--prefix=/opt/gcc` with musl in `/opt/gcc/sysroot`. The 229 MiB tree lives in `~/.cache/burrow-gcc/root` (`build/gcc-root` links to it); `scripts/mkext2.py` makes the ext2 `GCCDATA` disk, mounted at `/opt/gcc`; `/etc/profile` adds `/opt/gcc/bin`. `tests/gcc/list.sh` is the compile-and-run list for the host and Burrow; `make gcc-census` (39 calls, all served; `TestCensusGcc`). A first boot compiled C and C++ on Burrow and found BUG-0068.
Surprise:  The ports' GCC 11 cannot build GCC 14's libstdc++, so the cross compiler is built twice in effect; libtool dropped `-static` even inside `CC`, and `as`/`ld` came out dynamic until `-all-static` after `make configure-host`; `/mnt/c` is case-insensitive and lost `xt_MARK.h` beside `xt_mark.h`. The toolchain itself asked for no new system call.
Learned:   Check what a build made (every ELF static), not only that it finished.
Next:      S02: `make gcc-smoke`: the list on Burrow compared with the host's, musl's loader on the root for the dynamic case.
Links:     BUG-0068, PIT-116..120, WAVE-30-gcc.md

## 2026-11-22 — BUG-0068: a missing loader is ENOENT
Did:       W30-S01's first compile on Burrow linked a dynamic hello on an ext2 root with no `/lib/ld-musl-x86_64.so.1`; execve said ENOEXEC and busybox ash ran the ELF as a script. `loadInterp` now gives the open's errno (ENOENT); `TestBug0068MissingInterpreterIsENOENT`.
Surprise:  GCC 14, g++ and the static libstdc++ worked on Burrow at the first try; the only failure was this errno.
Learned:   An errno is behaviour: a shell decides what to do with a file by it.
Next:      W30-S01: the toolchain's census and its disk; S02 puts musl's loader on the root.
Links:     BUG-0068, BUG-0042

## 2026-11-22 — W29 done: Python (M29)

**Did:** the wave in six slices. CPython 3.14 built static for musl on its own disk, with a census of its system calls taken on the host (S01); scripts, the census and the basic REPL on Burrow, which found `FIONBIO`, a real `utimensat`, shared futexes keyed by frame and BUG-0039 (S02); CPython's own regression tests on Burrow compared case by case with the host's, which found most of the wave's bugs (BUG-0040 to BUG-0052) and many calls (S03); OpenSSL behind `ssl` and `hashlib`, servers and clients over TCP, TLS and Unix sockets, netlink route dumps (S04); 3.14's full REPL on the console and in st, `multiprocessing` with every start method, a venv with pip on ext2 and the ext2 block cache (BUG-0065) (S05); the M29 run, `make python-bench`, ARCHITECTURE.md §7.14 (S06). At the wave's exit `make python-tests` (44 files, 55 min under KVM): 7,465 cases on Burrow, 6,264 passing on both, the 21 that differ all named in `skips.txt`. `make test` green on four CPUs and on one.

**Surprise:** almost nothing in CPython needed Burrow: the work was all in the kernel, and the regression tests, not the census, found it: the census lists the calls a program makes, the tests show what it expects of them (writers sharing a file's contents, record locks, `getdents64` positions, signals in `sigtimedwait`). And the bench found that a disk on IDE slows a pool of workers on four CPUs that never touch it (BUG-0066).

**Learned:** compare against the same build on the host, case by case, and name every difference: a test list that "mostly passes" hides the kernel's bugs among the program's own.

**Next:** W30, GCC (E27); first an image with every port on one USB stick for real PCs.

## 2026-11-22 — W29-S06 M29

**Did:** `make python-demo-smoke` (`tests/smoke/python-demo.sh`, `tests/py/demo.py`, `tests/smoke/pydemo-host.py`): burrow logs in on go-unix.img, uses the REPL, pip-installs the host's wheel into a venv in the home, fetches over HTTPS, runs a pool on every CPU and serves a report the host checks; `/etc/profile` reads `python.env` and finds `python3`; `make run-unix` attaches the Python disk and a new root is 256 MiB; `make python-bench` with budgets per accelerator (under KVM the loop 1.07x the host's time, json 1.5x, re 1.3x, the pool 3.4-3.9x faster on four CPUs; start-up 0.7 s against 0.08, PIT-112); ARCHITECTURE.md §7.14, PORTING.md's and WORKBENCH.md's Python sections, RISKS.md R-10.

**Surprise:** the demo passed on its first boot; the bench did not: with the Python disks on IDE start-up took twice as long and the pool's speed-up on four CPUs was 2 instead of 3, though the pool reads nothing from the disk (BUG-0066's new evidence). On virtio-blk both match the host's shape.

**Next:** see the wave entry above.

## 2026-11-21 — BUG-0067: the shootdown tests place their writer

**Did:** `thread_create_on` makes a kernel thread pinned to one CPU before it can run; `smp_shootdown_protect` and `smp_shootdown_unmap` run their writer on CPU 1. ktest `bug0067_pinned_thread_stays`. The smp suite passed 10 of 10 under KVM.

**Surprise:** the failure was the test's own check that the writer was on another CPU, once in W29-S05's 4-CPU suite: nothing ever pinned it, and since BUG-0059 a new thread may start on main's CPU within a tick.

**Learned:** a ktest about several CPUs states where each thread runs.

**Next:** W29-S06.

**Links:** BUG-0067, BUG-0059.

## 2026-11-21 — W29-S05 The REPL, processes and packages

**Did:** 3.14's own REPL on the screen console and in st, with `linux`, `xterm-256color` and `st-256color` terminfo entries on the PYDATA disk and the console's insert, delete and erase character; its history on an ext2 home. `tests/py/proc_check.py`: pools with fork, forkserver and spawn on every CPU, a lock, shared memory and a queue, `concurrent.futures`, `register_at_fork`. A venv with pip on the ext2 home, and pip installing a wheel the host makes from its `http.server` (`tests/smoke/mkwheel.py`) in `python-net-smoke`. `ensurepip` and `venv` stay out of the library's zip. BUG-0065: `block.Cache` under every ext2 mount.

**Surprise:** the REPL and multiprocessing worked on their first boot; the kernel needed nothing for them. Packaging was where the work was: from a zip, ensurepip handed pip its wheel under a temporary name pip cannot parse, and venv wrote no `activate`; venv cannot work on FAT at all (it links `lib64` even with `--copies`, which Linux's vfat refuses too). Then pip unpacking itself on ext2 took ten minutes for 5 s of processor time: ext2 read its metadata from the disk for every operation (BUG-0065), and an IDE command costs about 3.5 ms under KVM whatever the transfer (BUG-0066, open; WRITE MULTIPLE changed nothing and was not kept).

**Learned:** count a file system's disk commands per operation on the host (a counting disk in a Go test) before guessing at the device; and compare against another device (virtio-blk: 7 times faster) before tuning one driver.

**Next:** W29-S06 (M29).

**Links:** BUG-0065, BUG-0066.

## 2026-11-21 — BUG-0064: a ticket lock

**Did:** `nucleus/spinlock.h` is a ticket lock: CPUs get a lock in the order they asked for it. ktest `bug0064_spinlock_in_order` in the smp suite (CPU 0 holds the lock while CPUs 1, 2 and 3 queue one after another; they must get it 1, 2, 3). `bug0059_woken_never_starve` waits for its wakers to finish before it joins them. `make ACCEL=kvm test` passes on 4 CPUs and on 1.

**Surprise:** only the 1-CPU run of the suite found it, through the ktest sched image, which always boots on 4 CPUs: under KVM it timed out about half the time, under TCG never. BUG-0059's scheduler holds `g_sched_lock` longer (it scans every thread slot), and with 300 threads spinning on `thread_yield` the exchange lock went to whichever CPU won the race, so CPU 0, which wakes the sleepers, could lose it for seconds. The same hunt found a use-after-free in BUG-0059's own test.

**Learned:** a lock that is correct can still be unfair, and only real parallel CPUs show it: TCG runs its CPUs in turns. When a change makes a lock's holds longer, look at who waits for it.

**Next:** W29-S05.

**Links:** BUG-0064, BUG-0059.

## 2026-11-21 — W29-S04 Networking from Python: sockets, servers and TLS

**Did:** OpenSSL 3.5.9 static in `python3` (`ssl`, `_hashlib`, roots in `/opt/python/ssl/cert.pem`); the census's TLS run (`census.py tls`); `make python-net-smoke`: urllib over HTTP and HTTPS, both refusals, asyncio echo servers with 64 clients over TCP and a Unix socket, names, and the host fetching from `http.server` in Burrow through hostfwd. In the kernel, the 41 cases S03 left for this slice: IPv6 hop limit and traffic class as control messages, `TCP_QUICKACK`, and `AF_NETLINK` route dumps with the interface ioctls, so `if_nameindex` works. `python-tests` now differs from the host in 21 cases, all named.

**Surprise:** the smoke passed on its first boot: gVisor's stack already kept the hop limit and traffic class, and only the system calls between it and the program were missing. And musl asks for an interface's index with an ioctl on an AF_UNIX socket, not on the netlink socket it lists them with.

**Learned:** a netlink dump must be ready when `send` returns: musl reads it with `MSG_DONTWAIT` at once and gives up on `EAGAIN`.

**Next:** W29-S05.

## 2026-11-21 — BUG-0059: a woken thread runs at the next tick

**Did:** the scheduler's choice moved to `nucleus/sched_pick.c`: a virtual run time per thread (the least runs; a wake-up is placed at most 5 ms behind the others), woken kernel threads first at the next tick for one slice, and a thread waiting 30 ms goes first. ktests `bug0059_wake_runs_at_next_tick` and `bug0059_woken_never_starve`.

**Surprise:** how far round robin let a wake-up slip: with two more busy threads than CPUs, a 1 ms sleep woke 29 ms late on one CPU and 49 ms late on four; now about a tick. And that `test_epoll`, which found it, still fails on one CPU with each of three versions: BUG-0062, open, with `python-smoke` at `-j1` and the two skips back. The new order also showed a race in `user/threads` (BUG-0063), and one boot each of a 100 ms sleep at 110.9 ms and `gc_stress` at 135 MiB on one CPU, neither seen again in reruns.

**Learned:** woken-first alone starved a busy thread beside two that woke each other, which the second ktest showed; and making user threads woken gave the busiest the most priority, since every system call wakes them. Prove a fix with a test of its own cause, not of the symptom it was found by.

**Next:** W29-S04.

## 2026-11-20 — Run targets on 8 CPUs and 8 GiB

**Did:** `RUN_SMP ?= 8` and `RUN_MEM ?= 8G` for the interactive run targets (`run`, `run-go`, `run-dev`, `run-unix`, `run-desktop`, `run-usb`, ...), room for the GCC and GTK ports to come; the smokes and benches keep `SMP` and `GO_MEM`/`MEM`, so their budgets still compare.

**Surprise:** the first 8 GiB boot that ran a program out of memory panicked the nucleus: the 32 MiB kept for the kernels since W14 was too little for the Go kernel's bookkeeping of 2 M pages (BUG-0061; the reserve is now a sixteenth of RAM).

**Learned:** under KVM, 6 GiB touched, an out-of-memory kill and 6 GiB again take about two minutes on 8 CPUs.

**Next:** BUG-0059's scheduler fix, then W29-S04.

## 2026-11-19 — W29-S03 CPython's own tests on Burrow

**Did:** `make python-host-tests` and `make python-tests`: 44 of CPython's test files on the host and on Burrow, compared case by case through their JUnit XML; every case that passes on the host passes on Burrow or is named in `tests/py/skips.txt` with its reason. Thirteen bugs (BUG-0040 to BUG-0052) and a dozen missing calls (timerfd, named pipes, record locks, priorities, thread names, CPU clocks, sendfile) found and fixed, each with a test; a quick part of the list joins `python-smoke`.

**Surprise:** the deepest bugs came from load, not from any one test: six workers under `-j0` ran the nucleus out of threads and address spaces (BUG-0050), then the Go kernel out of reservations it never joined (BUG-0052), and a thread waiting for one child could swallow the wake-up meant for a brother waiting for another (BUG-0051). Each test passed alone.

**Learned:** compare against the same build on the host, never against expectations: 29 cases fail on the host too, and a list of what may differ, each line with a reason, stays honest because the compare says when a line is no longer needed.

**KVM:** the whole suite then ran under KVM, `make ACCEL=kvm test` passing on four CPUs and on one (72 and 74 min) and `python-tests` in 56 min on four CPUs; its parallelism found BUG-0060 (a nucleus panic, fixed) and BUG-0059 (a woken thread's wait for a CPU, open, mitigated by `python-smoke` at `-j1`).

**Next:** S04, networking from Python: OpenSSL for `ssl`, `urllib` over HTTPS, `http.server` and asyncio servers.

## 2026-11-19 — KVM: ACCEL=kvm for every boot

**Did:** `ACCEL ?= tcg` in the Makefile, exported with `QEMU_CPU` (`host` under KVM) to `smoke.sh`, `poweroff.py` and `run_all.sh`; the loader reads a sector per `rep insw`. `make ACCEL=kvm test` runs the whole suite under KVM; TCG stays the reference, as CI has no KVM.

**Surprise:** under nested KVM (WSL inside Hyper-V) every port access is a round trip through two hypervisors, so the loader's `inw` per word took minutes to read the kernel, and the serial line became slow enough that kprintf's guard, bounded in spins, gave up inside a line (BUG-0053). KVM's 8259 also raises the spurious IRQ 7 that a ktest assumed never comes (BUG-0054). And the first full run found real corruption: a `REP INSW` into a Go buffer whose page was not mapped yet lost words under KVM, so Doom read a broken WAD (BUG-0055); TCG restarts such an instruction cleanly. Then `CLOCK_MONOTONIC` went back a few nanoseconds between threads, since a plain `RDTSC` may run before the loads ahead of it (BUG-0056); TCG never reorders. A tick-counting ktest also met a paused virtual CPU (BUG-0057). frames.c's double-free bitmap covers all of RAM, in pages taken from RAM at boot (`pmm_find_space`), instead of a fixed 4 GiB array.

**Learned:** the nucleus boots to the console in a few seconds under KVM; `cpubench` runs at the host's speed (191 ms against TCG's 503 ms on four CPUs).

**Next:** W29-S03's suites under KVM.

## 2026-11-19 — W29-S02 Python on Burrow: scripts and the basic REPL

**Did:** `make python-smoke`: python3 on go-busybox.img runs a one-liner, the census, a failing script, `json.tool` and the basic REPL. Nine gaps found by booting and closed, each with a test: `FIONBIO` and friends on every file, a real `utimensat` (memfs, ext2 and FAT keep times now), `link` inside `/dev/shm`, `SO_DOMAIN`/`SO_PROTOCOL` on Unix sockets, futexes on shared pages keyed by frame, BUG-0039 (a mapping holds its shared object), `/etc/group` in the initrd, `lib-dynload` kept, the census's shell configurable. The library is a zip now.

**Surprise:** the host census passed every area, and the first boot passed six. The calls were all served; their meanings were not: an ioctl Burrow answered for terminals only, a `utimensat` that said yes and did nothing, futexes that never left their address space. A census counts names, a boot tests behaviour.

**Learned:** with `faulthandler` armed per area a hang is a stack trace, not a timeout; the dump says which syscall, Python says why it was made.

**Next:** S03, CPython's own regression tests on Burrow against the same build on the host.

## 2026-11-19 — W29-S01 CPython built static for musl, and its census

**Did:** `scripts/python.sh` (`make python`): CPython 3.14.10, SQLite 3.54.1 and zlib pinned in `~/.cache/burrow-python`, a build Python for the host, then CPython for musl with every module built into one static `python3` (`MODULE_BUILDTYPE=static`, `user/python/config.site`), the library compiled to `.pyc` on the PYDATA disk at `/opt/python`. `tests/py/census.py` exercises thirteen areas of the standard library; under strace on the host it found six calls Burrow did not serve: `clock_nanosleep`, `rt_sigpending`, `rt_sigtimedwait`, `pidfd_open`, `flock` and `listxattr`, each now served with a Go test (`sigwait.go`, `pidfd.go`, `flock.go`, `clock.go`).

**Surprise:** the cross build worked the first time: 94 modules built in, nothing failing to import; what needed thought was the census itself. `strace -f` follows `subprocess`'s `/bin/sh` into the host's glibc, which brought `rseq` and `fadvise64` along; `census-own.py` drops a process from its `execve` of another program on.

**Learned:** `rt_sigtimedwait` waits for signals the thread blocks, so the usual wake-up (the first thread that does not block the signal) never finds it; a per-thread wait set in `send` is the whole fix.

**Next:** S02, the first boot: `python3 -c`, the census on Burrow, the basic REPL, and start-up from FAT measured.

## 2026-11-18 — W28 done: more of a real PC (M28)

**Did:** the wave in five slices. The 82574L (e1000e) in the e1000 driver, every card the lowest free `ethN`, `nic-smoke` and q35's own card in `q35-smoke` (S01); USB hubs over `usb.HubHost`, with route strings, transaction translators and hot-plug, `usb-smoke-hub` (S02); Intel HD Audio as a second `sound.Output`, `hda-smoke` (S03); `\_S5` from SSDTs and every AML integer encoding, the FADT's reset register with three fallbacks, `reboot(2)` and busybox's halt applets, `reboot-smoke` (S04); the M28 run on `q35` with every device, `checkhw.py`, `net-bench` on the e1000e (4.9 MB/s and 29.8 connections a second, beside the e1000's 5 and 30.4), ARCHITECTURE.md §7.13 (S05). `make test` green on four CPUs and on one.

**Surprise:** the host tests passed first time for every driver and every boot still found something: QEMU's HD Audio decodes registers by exact address and width, runs its command ring only while a flag is cleared, and learns which stream stopped from the value that clears RUN; OVMF cannot boot a stick behind a hub by `bootindex`; `smoke.sh`'s `-no-reboot` hid every restart. None was in a specification; all were one boot away.

**Learned:** a wave without a real machine's report can still be honest about what it proves: each driver says what it found (the codec and its path, the reset register or its absence, the hub's ports), so the first report will say which guess was wrong.

**Next:** a real PC's report (R-06); else the later list: gcc, Python, GTK.

## 2026-11-18 — W28-S05 M28

**Did:** `make q35-full-smoke` (the stick behind a hub, NVMe, the e1000e by DHCP, HD Audio recording Doom, a restart and a power-off in one run) with `smoke.sh`'s `BOOT_IF=usbhub` and `tests/smoke/checkhw.py`; the new smokes in `make test`; `net-bench` on the e1000e; ARCHITECTURE.md §7.13, REAL_HARDWARE.md, RISKS.md R-06.

**Surprise:** with `bootindex` on a stick behind a hub OVMF kept nothing but its shell: QEMU names the device by a path through `hub@1` that OVMF cannot match. Without it, OVMF's own entry for the removable disk boots the stick. And W27's `usb-desktop-smoke` failed once on four CPUs: st's XIO error, printed after X went, landed between the console's prompt and the typed `poweroff` (BUG-0038); the session now waits for its clients first.

**Next:** see the wave entry above.

## 2026-11-18 — W28-S04 ACPI power-off and reset

**Did:** `\_S5` from the SSDTs and in every AML integer encoding, the FADT's reset register, and a restart that tries the register, 0xCF9, the 8042 and a triple fault, each said on the screen first (`nu_reset`). `reboot(2)`, busybox's `reboot`/`poweroff`/`halt` (by signal to PID 1, which the kernel answers), `sync`, the console's `reboot [way]`. `make reboot-smoke`: six boots of one disk in one run on `pc`, and `q35` through its reset register.

**Surprise:** QEMU's `pc` FADT names no reset register while `q35`'s does (0xCF9, value 0x0F), so the two machines prove different ways; naming the way on the console let one run prove all four. And `smoke.sh` had always passed `-no-reboot`, so the first restart looked like QEMU quitting: `ALLOW_REBOOT=1` for this smoke alone, since everywhere else a reset is a crash.

**Next:** S05, M28.

## 2026-11-18 — W28-S03 Intel HD Audio

**Did:** `drivers/hda`: the controller reset and the CORB/RIRB command rings, the codec's widget graph walked from an output pin to a DAC, the path turned on, and a 32-page BDL ring as `sound.Output` behind `/dev/dsp`. `make hda-smoke`: the tone on `pc` and `q35`, and Doom's sounds, recorded and measured.

**Surprise:** three of QEMU's habits, each found by a boot after the host tests passed. Its controller answers the register at the address whatever the width (a 32-bit read meant for STATESTS returned WAKEEN, so no codec "answered"). It runs the CORB only while RIRBSTS's response flag is cleared after each response. And it tells the codecs which stream stopped from the value that clears RUN: writing 0 told stream 0, the codec's stream 1 went on "running", and after a rate change reopened its voice the next start was ignored; the second tone was silent. QEMU also keeps LPIB across a stream reset and clears it when RUN is set, so positions are counted from just after the start.

**Learned:** a fake built from the specification passes what the specification says; the boot finds what the device actually does. Each of the three is now in the fake (`keepLPIB`, the stops' stream numbers).

**Next:** S04, ACPI power-off and reset.

## 2026-11-18 — W28-S02 USB hubs

**Did:** the hub class driver in `kernel/usb` (descriptor, port power and reset, hot-plug through the status-change endpoint) over `usb.HubHost`, which xHCI's `Device` implements: route strings, transaction translators, the hub's own slot fields, Disable Slot on a detach. Root ports and hub ports share `enumerate` and `usb.Connect`. `usb-smoke-hub`: two tiers of QEMU hubs with the keyboard, the mouse and a stick, the stick pulled and another plugged in.

**Surprise:** the second plug failed first for a reason that was QEMU's, not the hub's: a `-drive` is deleted with the device it belongs to, so `device_add` had no drive to name; a second drive declared at start fixed the test. And QEMU's hub is a full-speed hub, so the transaction translator, the part most likely to be wrong on a real high-speed hub, is proved only by host tests (PIT-107).

**Next:** S03, Intel HD Audio.

## 2026-11-18 — W28-S01 The e1000e

**Did:** `drivers/e1000` drives the Intel 82574L (QEMU's `e1000e`, q35's own card) beside the 82540EM: a model table with the EEPROM register's layout and MSI; every card found registers as the lowest free `ethN` (`netdev.RegisterNext`, virtionet too). `make nic-smoke` (net-smoke and net-serve on the e1000e with DHCP) and a second `q35-smoke` boot on q35's own card.

**Surprise:** how little differs: the 82574L took the 82540EM's legacy descriptors, rings and causes unchanged, and only the EEPROM read register moved its bits (address at 2, done at 1). With the old layout the driver would have waited out the EEPROM's timeout and still found the address in RAL0, so the difference only shows on a card whose firmware leaves RAL0 empty.

**Next:** S02, USB hubs.

## 2026-11-14 — W27 done: a real PC's devices (M27)

**Did:** the wave in six slices. The ISA lines through the I/O APIC by the MADT's overrides, MSI and MSI-X for PCI devices, virtio on MSI-X, `irqs`, `q35-smoke` (S01); AHCI and NVMe disks, partitions on every disk, the boot disk on any interface, `storage-smoke` (S02); xHCI and a USB stack with HID boot keyboards and mice on the PS/2 path, `usb-smoke` with an X session (S03); USB mass storage, a stick pulled while mounted (S04); the M27 stick booting on `q35` from USB alone with the desktop, the hardware report, the initrd-only stick, REAL_HARDWARE.md (S05); `disk-bench` on four interfaces, ARCHITECTURE.md §7.12, ADR-0014, R-06 (S06). `make test` green on four CPUs and on one.

**Surprise:** how much QEMU's devices forgave and how little the kernel above them cared: once the I/O APIC kept edges, every driver got its interrupts by message without a change to ADR-0005's model, the xHCI driver enumerated QEMU's keyboard and mouse on its first boot, and the X session ran over USB with x11-smoke's own keys. The wave's failures were in tests: a ktest that assumed its thread stayed on one CPU, a port picker that could pick one port twice (BUG-0037), a hang guard too short for USB storage on one CPU, and a marker that named four CPUs.

**Learned:** a contract that already exists is the cheapest driver: the USB keyboard speaks scancode set 1 and the console, evdev and the hang dump never knew. And a report beats a log for someone else's machine: the first one named a card Burrow does not drive (q35's e1000e) before anyone asked.

**Next:** a real PC's report, then W28 for what it needs.

## 2026-11-14 — W27-S06 M27

**Did:** the new smokes in `make test` on both CPU counts, `disk-bench` on IDE, virtio, AHCI and NVMe, ARCHITECTURE.md §7.12, ADR-0014, RISKS.md R-06 re-scored, this wave's entry.

**Surprise:** NVMe is the fastest disk on QEMU (162 MiB/s read against virtio's 124): its queue takes several commands at once.

**Next:** see the wave entry above.

## 2026-11-14 — W27-S05 One stick, on q35 and on a real PC

**Did:** the M27 stick boots on `q35` with OVMF from usb-storage alone, with no PS/2 and no other disk, and the desktop runs from its partitions as burrow (`make usb-desktop-smoke`). A hardware report (firmware, CPUs, interrupts, every PCI function and its driver or none, USB, disks, mounts) goes to `/var/log/hw.txt`, the console's `hw` and, with kargs `hwreport`, the screen. `make usb-initrd` writes a stick that needs no disk driver: busybox and Doom in the initrd. REAL_HARDWARE.md rewritten for W27.

**Surprise:** the boot partition of `mkfat`'s default size (34 MiB) cannot hold Doom's WAD, and `mkfat` panics with "image full" rather than saying so; `uefi_image` takes a size now. The report found its first "no driver" at once: `q35`'s own network card is an e1000e (8086:10d3), which Burrow does not drive. And writing REAL_HARDWARE.md showed that an MBR's EFI system partition would have been mounted: it is skipped like GPT's now.

**Next:** S06, M27.

## 2026-11-14 — W27-S04 USB storage

**Did:** mass storage over `kernel/usb` (the bulk-only transport carrying SCSI) as `ub*` disks, with stall and reset recovery, host-tested against a fake stick; `DISK_IF=usb` for the smokes; `usb-smoke-storage` runs disk-smoke and dev-smoke's edit, compile and reboot on usb-storage, and pulls a mounted stick out.

**Surprise:** none in the transport. A pulled stick makes no transfer event at all on QEMU, so its next read fails only when the bulk transfer's 10 s timeout runs out; acting on the port's status change would fail it at once, if a real machine shows the wait matters. And on one CPU disk-smoke over USB took 65 s, past its 60 s hang guard (AHCI took 53 s): permtest's ext2 commits are many small writes, each a command, data and status transfer; the guard is 120 s now.

**Next:** S05, one stick on `q35` and on a real PC.

## 2026-11-14 — W27-S03 xHCI and USB keyboards and mice

**Did:** `drivers/xhci` and `kernel/usb`: the controller brought up and its root-hub ports enumerated, control, interrupt and bulk transfers, HID boot keyboards and mice bound to the PS/2 path (scancode set 1 into the console and `/dev/input/event0`, moves into `Env.Mouse`). `make usb-smoke` types a console and sh session, drives mousetest and paint, and runs x11-smoke's whole X session on `q35` with no PS/2 controller.

**Surprise:** none in the controller: the first boot enumerated both devices and passed. QEMU's MSI-X can deliver a message for events an earlier interrupt already took, which `driver.Lines` reported as an interrupt nobody claimed; on a message-signalled vector the handler now always claims it. QEMU puts its USB 2 devices on ports 5 and up (the USB 3 ports come first) and reports them high speed.

**Next:** S04, USB storage.

## 2026-11-14 — W27-S02 AHCI and NVMe

**Did:** `drivers/ahci` and `drivers/nvme` register `sd*` and `nvme*n1` disks, host-tested against fake controllers with `blocktest`; `kernel/block/part` reads GPT, a whole-disk file system or an MBR on every disk, and the kernel finds its boot disk and mounts every volume by label whatever the interface. `make storage-smoke` runs disk-smoke and dev-smoke with the data disks on AHCI, then NVMe; `disk-bench` times all four interfaces; on `q35` the boot disk is now the AHCI one.

**Surprise:** OVMF leaves the AHCI ports it booted from running, with its own command lists: a port has to be stopped (ST, then FRE, waiting for CR and FR) before its lists are moved. The NVMe fake first served doorbells while the driver held its lock, and the race detector caught the completion's phase bit read as a plain load: it is one atomic 32-bit load now, in the driver and the fake. Also BUG-0037: `virtio-net-smoke` once failed because `net-serve.sh` had picked one host port for both forwards; the two ports are now taken together. On `q35` the AHCI controller takes the first MSI line, so virtio-blk's moved to 17 (`boot_to_q35.txt`).

**Next:** S03, xHCI with USB keyboards and mice.

## 2026-11-13 — W27-S01 The I/O APIC and MSI

**Did:** the ISA lines through the I/O APIC, routed by the MADT's overrides (`nucleus/irqroute.c`, pure and host-tested; `ioapic.c`), the 8259 kept with kargs `irq=pic`; MSI lines from the nucleus (`nu_irq_alloc_msi`, `nu_irq_route`); PCI capabilities, MSI and MSI-X in `kernel/drivers/pci`, and `pci.Setup` choosing MSI-X, MSI or INTx for a driver; virtio on MSI-X. The console's `irqs`; `make q35-smoke` boots `q35` under OVMF; the irq ktests run on `q35` and once more with the 8259.

**Surprise:** an I/O APIC throws away an edge that arrives on a masked pin; the 8259 kept it. The nucleus's rule since W7, "masked from the interrupt until the driver acks", would have lost keystrokes. Only level lines wait masked now (PIT-102). Also, the first full `make test` failed the irq suite once on four CPUs: `kt_irq_msi_self` compared the message's APIC with the test thread's own CPU, but the thread can move between CPUs, and every line goes to CPU 0. The check now names CPU 0.

**Next:** S02, AHCI and NVMe, and partition tables on every disk.

## 2026-11-13 — BUG-0036 Writing where the firmware ran

**Did:** found why the nucleus maps the Go kernel 1.1 s slower after OVMF: TSC stamps around each step put it all in zeroing new frames, a second zeroing was fast, and the slow frames were the ones OVMF's memory map called Boot Services Code. QEMU's TCG keeps such pages write-protected until every translation on them is gone, so each store pays. Closed with no change to Burrow; the docs that said "not found" say why.

**Surprise:** my own note in the bug had ruled this out for the wrong reason: 2 GiB moves the frames, but OVMF moves with them.

**Next:** W27.

## 2026-11-13 — W26 done: booting from UEFI (M26)

**Did:** the wave in six slices. A UEFI application of our own, linked as a static PIE and turned into a PE32+ by `mkimage`, on a GPT disk with an EFI system partition (S01); the memory map, the RSDP and the payloads with their CRCs from the firmware, `boot_info` v4 (S02); the BIOS loader's back half shared as `loader/handoff.c`, the boot services left, the nucleus started on four CPUs (S03); the screen from GOP, with the loader's and the nucleus's lines drawn on it (S04); every demo on OVMF, `UEFI=1` for the run targets, a USB-stick image whose partitions the kernel mounts, REAL_HARDWARE.md (S05); `make boot-bench`, ARCHITECTURE.md §7.11, ADR-0013, BOOT_PROTOCOL.md §8 (S06). `make test` green on four CPUs and on one.

**Surprise:** how little the nucleus cared: OVMF's machine needed no change to its start-up, and Doom, the network and X ran under OVMF with the BIOS smokes' own keys. The work was in the loader, the image and the tools. And the UEFI boot is twice as fast on QEMU, because the firmware reads the disk faster than our own PIO loop.

**Learned:** ADR-0002's bet paid: with one `boot_info` as the only contract, a second front half was a loader's worth of work, not a kernel's. A bench that splits a boot into parts finds what a total hides (BUG-0036, 1.1 s that should not be there).

**Next:** W27, a real PC's devices.

## 2026-11-13 — W26-S06 M26

**Did:** `make boot-bench`: `tests/smoke/bootbench.py` boots go.img (SeaBIOS) and go-uefi.img (OVMF) with the serial line on a pipe and stamps each line; `boot-budgets.py` checks the medians of three boots each: 15.4 s and 7.3 s from the first line to `BURROW:GO:OK` (budgets 20 and 10). ARCHITECTURE.md §7.11 with a sequence diagram, ADR-0013, BOOT_PROTOCOL.md §8 (the GPT disk, the UEFI loader's steps and markers, its panics), MEMORY_MAP.md's UEFI table, R-06 re-scored to 6, the wave closed. BUG-0035 (x11-smoke's markers raced) fixed in its own commit.

**Surprise:** the BIOS path spends 14.6 of its 15.4 s in the loader reading 25 MB by PIO; and after OVMF, mapping the Go kernel takes 1.1 s where SeaBIOS's boot takes 0.19 (BUG-0036, open: not the CPUs, not the memory size, not the screen).

**Next:** see the wave entry above.

## 2026-11-13 — W26-S05 Everything on UEFI, and a USB stick

**Did:** UEFI twins of the busybox, Doom, dev and unix images from the same payload lists, and `UEFI=1` on every run target; `mkimage -gpt -part` puts data volumes beside the EFI system partition and `make uefi-usb` writes `build/burrow-usb.img` (the boot partition, the root, NETDATA, X11DATA), which the kernel mounts from its own partitions by label (`bootparts.go`); `uefi-smoke` runs Doom, the network and the desktop as burrow from the stick alone under OVMF; REAL_HARDWARE.md says how to write the stick and what a real PC still lacks.

**Surprise:** nothing past the boot disk cared about the firmware: Doom, the network and X ran under OVMF on the first boot with the BIOS smokes' own keys and markers.

**Learned:** a partition is only a disk if it can be written like one: `Partition.Device` had to become a `block.Writer` on a writable disk for the root on the stick to mount read-write. The boot disk's partitions mount before the other disks, so a second disk with the same label is the one refused (PIT-81).

**Next:** S06 (M26): the boot time on both firmwares, ARCHITECTURE.md §7.11, ADR-0013.

## 2026-11-13 — W26-S04 The screen from GOP

**Did:** the UEFI loader sets the video payload's mode through GOP and hands its framebuffer to the nucleus and the Go kernel (`fb_source` GOP); the loader and the nucleus draw their lines on it in the Go console's font until the Go kernel starts, and again on a panic; `kernel/block/gpt` names the GPT boot disk's boot partition without mounting it; `go-uefi.img` boots under OVMF to the console, its screen is checked, and `poweroff` turns QEMU off through ACPI with no debug-exit device.

**Surprise:** everything past the loader already worked: the Go display took a GOP framebuffer as it takes VBE's, and the console, the keyboard and the ACPI power-off needed nothing for OVMF.

**Learned:** a smoke marker matches one per line; two fragments of one line fail as "out of order". OVMF's default GOP mode is 1280x800, not the 1024x768 the images ask for, so the video payload matters on UEFI too.

**Next:** S05: Doom, the desktop and the network on UEFI, and a USB stick image.

## 2026-11-12 — W26-S03 Leave the firmware, start the nucleus

**Did:** the BIOS loader's back half became `loader/handoff.c`, which both loaders call; the UEFI loader loads the nucleus, builds its page tables from one block of the firmware's pages, writes boot_info v4, leaves the boot services and jumps. The nucleus takes the RSDP from `boot_info`. `make uefi-smoke` reaches `BURROW:NUCLEUS:OK` (also with 2 GiB, the loader above 1 GiB), and `make uefi-ktest` runs `mm`, `sched`, `smp` and `irq` under OVMF on one CPU and four.

**Surprise:** nothing in the nucleus had to change for OVMF beyond the RSDP: it already set every piece of CPU and interrupt state it relies on, so four CPUs came up on the first boot.

**Learned:** OVMF loads the application near the top of low RAM, so above 1 GiB as soon as the guest has 2 GiB; the identity map has to follow the loader, not the other way round.

**Next:** S04: the screen from GOP.

## 2026-11-12 — W26-S02 The machine from the firmware

**Did:** the UEFI loader claims the nucleus's fixed pages, turns the firmware's memory map into E820 records at 0x2000 (`loader/efi/efimap.c`, pure, host-tested), finds the RSDP in the configuration table and reads the manifest and every payload from the boot partition with their CRCs (`firmware.c`, `files.c`). `boot_info` v4 carries `rsdp_addr`; REG-0010 (a payload changed in the partition) and REG-0011 (a page the firmware owns) boot OVMF in `make regress`.

**Surprise:** OVMF leaves every low page the nucleus wants free, so nothing had to move; the test of a taken page had to borrow the loader's own image. And S01's Makefile edit, written through a heredoc, had lost its line continuations without anything failing.

**Learned:** a regression case can change a file inside a FAT partition in place with mtools at `@@1M`, no loop devices or root.

**Next:** S03: leave the boot services and start the nucleus through the BIOS loader's back half.

## 2026-11-12 — W26-S01 A UEFI application

**Did:** `loader/efi/` (`efi.h` with the system table, boot services and protocols the loader will use, offsets checked; `main.c`'s `efi_main` says hello on COM1 and the firmware's console), linked as a static PIE and turned into a PE32+ by `mkimage -efi-app`; `mkimage -esp-dir` and `-gpt` with `kernel/cmd/mkfat` make `build/uefi.img`, a GPT disk with a `BURROWBOOT` EFI system partition; `smoke.sh` boots OVMF; `make uefi-smoke` and `make uefi-interop` (sfdisk, fsck.fat, mtools, objdump) in `make test`.

**Surprise:** `ld -m i386pep` happily links ELF objects into a PE and writes no base relocations, so the image runs only at the address it was linked for; and ld calls a PIE linked above address 0 `ET_EXEC`. Also: `sfdisk` reads a disk whose primary GPT header is corrupt without failing, from the backup.

**Learned:** a PE32+ is small enough to write by hand from an ELF's segments and its `R_X86_64_RELATIVE` list, and doing so leaves one tool that knows every byte of the image, as mkimage already did for the BIOS disk. OVMF boots it first time from QEMU's IDE disk.

**Next:** S02: the memory map, the ACPI tables and the payloads from the firmware.

## 2026-11-12 — W25 done: cheaper round trips (M25)

**Did:** the wave in six slices. The round trip measured step by step: `user/lat.c` on Burrow and Linux, TSC stamps along a request behind `/dev/lattrace` (S01); a vDSO for the clocks (S02); the Go kernel given the vDSO too, calls that cannot block answered on the dispatcher, an answer sent with the next wait (S03); `poll`'s wait without `reflect.Select`, and BUG-0033 explained as a test error, closed with a lint that found six more weak waits (S04); burrow running the desktop on the ext2 root (S05); budgets from the measurements, ARCHITECTURE.md §7.10 and ADR-0012 (S06). `make unix-desktop-smoke` and `make keys-lint` are in `make test`, green on four CPUs and on one.

**Surprise:** where the time went. The handler was nothing; the Go kernel's own clock reads (five traps per user call) and the hand-off between goroutines were nearly everything. And the one "kernel bug" the wave set out to fix was a test that read its own echo.

**Learned:** measure each step before changing one: two of the plan's changes (a goroutine per thread, answering writes on the dispatcher) were measured, would not have helped or made things worse, and were not kept. The milestone was half reached: `getpid` halved and clocks free, but the blocking paths, which ssh lives on, are where they were (R-09).

**Next:** UEFI and GOP towards real hardware, or a dispatcher that hands off its P while it waits (R-09).

## 2026-11-12 — W25-S06 M25

**Did:** the benches on one day: getpid 74-94 us, clock 0.10-0.14, the ping-pongs as at S01, `scp` 1.15/1.22 MB/s, NetSurf 2.82 s, `net-bench`, `smp-bench`, `doom-bench` (113.7-121.5 fps) and `syslat` within theirs. Budgets tightened (getpid 130, clock 1, socketpair 800; `scp` 1.0 MB/s, login 2.5 s; first page 4.5 s). ARCHITECTURE.md §7.10, ADR-0012, RISKS R-09 re-scored, the wave closed.

**Surprise:** getpid read 74-94 us on this day where S03 and S04 saw 48-54; the steps show all three parts slower in proportion, so it is the host, not a change, and the budget keeps room for it.

**Next:** see the wave entry above.

## 2026-11-12 — W25-S05 The desktop as a user

**Did:** the ext2 root gets a set-user-id root copy of TinyX's server (`scripts/mkroot.py --xserver`, `/usr/bin/Xfbdev`, 4755) that `startx` prefers, and `/etc/profile` gives login shells the X and net disks' environment files. burrow logs in, starts dropbear through `su`, runs `startx` with st, NetSurf and dwm; `make unix-desktop-smoke` (in `make test`) has the host check over ssh that the three are burrow's and the server root's, then end the session.

**Surprise:** nothing in the kernel had to change: set-id `execve`, the device modes and `/tmp`'s sticky socket directory were enough. The first run's only failure was the test's own parser (busybox `ps` here prints `VSZ STAT`, not `TIME`).

**Next:** W25-S06: M25.

## 2026-11-11 — W25-S04 Wake-ups

**Did:** BUG-0033 explained and closed: not the kernel. The keys file waited for `demo: up` after typing `echo demo: up''`, and the echo matched whenever the console's wrap kept the marker whole, so the screen was dumped before NetSurf started. `tests/smoke/keyslint.py` now refuses such a wait (in `sendkeys.py` and `make keys-lint`) and found six weak waits in existing smokes, now fixed. The wake-up path measured: the nucleus hands over promptly; Go's hand-off is the cost. `poll`, `select` and `epoll` wait with a plain `select` for a few files (`waitAny`). `scp` 1.25 MB/s, NetSurf's first page 2.71 s.

**Surprise:** how convincing the false bug was: deterministic three times out of three, sensitive to one variable on the command line, with a dump that seemed to show NetSurf gone. Two dumps in one run, during and after the sleep, ended it. And answering pipe writes on the dispatcher made the writer faster and the ping-pong slower: the reader it woke waited on the dispatcher's parked P.

**Next:** W25-S05: the desktop as a user.

## 2026-11-11 — W25-S03 The dispatcher's path

**Did:** getpid from 103 to 52 us. The trace learned to count the Go kernel's own calls, which showed five clock traps per user call: the Go kernel now has the vDSO too. Calls that never block are answered on the dispatcher, with no goroutine (the Go side 64 to 23 us), and their answers go with the next wait in one nucleus call (`nu_syscall_reply_wait`), which also lets the woken thread run at once (19.6 to 8.1 us).

**Surprise:** the clock traps were real (5.1 per request) but cheap; the hand-off from one goroutine to another was the cost. So the plan's goroutine per thread was not built: it would keep the hand-off. The blocking calls' time is the wait and the wake-up, S04's subject.

**Next:** W25-S04: wake-ups.

## 2026-11-11 — W25-S02 A vDSO

**Did:** a vDSO, as Linux has: the nucleus keeps a data page with the clock (`include/burrow/vdso.h`, `nucleus/vdso.c`) and carries a 2.9 KB shared object (`user/vdso`), and every process gets both above its stack with `AT_SYSINFO_EHDR`. musl's and Go's clock reads now stay in the program: 85 ns on Burrow against 110-164 us, and `gohello` passes through it. `user/vdsotest` passes on the host's Linux and on Burrow (`make ports-smoke`).

**Surprise:** the two paths did not read the same monotonic clock: the system call counted from when `kernel/proc` started, the nucleus from its own `time_init`. Now both are the nucleus's. And the image needed no loader at all: one segment from offset 0, RIP-relative data one page below, no relocations, which the Makefile now checks.

**Next:** W25-S03: the dispatcher's path, where two thirds of a round trip go.

## 2026-11-11 — W25-S01 Measure the round trip

**Did:** `user/lat.c` times getpid, a clock read and pipe, futex, socketpair and loopback TCP ping-pongs, on the host's Linux (`make lat-linux`) and on Burrow (`make lat-bench`, budgets in `tests/smoke/lat-budgets.py`). The nucleus stamps a traced request at five points with the TSC (`nucleus/lattrace.c`, `nu_lattrace`), and `/dev/lattrace` shows the steps. The baseline: getpid 103 us on a quiet boot, of which 68-70 is Go's (taking the request to answering it), 14.5 the gate to Go, 16-17 the wake back; a clock read is a whole round trip; ping-pongs 350-600 us; loopback TCP 2 ms.

**Surprise:** BUG-0034: the trace read back zeros one boot in three. A Go stack array handed to a nucleus call could be moved by a growing stack before the nucleus wrote it, because the pointer passed through `raw` as an integer; `//go:uintptrescapes` on `raw` keeps such buffers on the heap. It was latent in every buffer-filling nucleus call since W9. And TCG's numbers vary by half from boot to boot, so the budgets leave room.

**Next:** W25-S02: a vDSO, so a clock read is no round trip at all.

## 2026-11-11 — W24 done: ssh, TLS and a browser (M24)

**Did:** the wave in six slices. TLS for C programs: mbedTLS, curl and a CA bundle on a disk of their own, busybox `wget` over HTTPS (S01); dropbear, the host logging in by password and key (S02); interactive sessions, `scp` and `dbclient` (S03); NetSurf on X, built in one spike (S04) and browsed with the tablet, the keyboard and TLS (S05); the demo, budgets and guides (S06). `make tls-smoke`, `ssh-smoke` and `browser-smoke` are in `make test`, green on four CPUs and on one.

**Surprise:** the kernel needed little, and all of it was found before a boot or on the first: two calls for dropbear, owned terminals, `mkdir`'s order of checks, faster write-back of big files, and three bugs in one idea, the directory that only mounts make (BUG-0030 walking it, BUG-0032 reading its link; BUG-0031 nearby). The ports' own builds took more time than the kernel did.

**Learned:** take the census first and the ports come up quickly; drive the real clients (the host's OpenSSH, its Python servers) and the tests mean what users do. The milestone's numbers ask the next question: `scp` at 1 MB/s where TCP does 5.5, because a blocking call costs too much (R-09).

**Next:** the cost of a wake-up in the dispatcher (R-09), BUG-0033, or UEFI and GOP towards real hardware.

## 2026-11-11 — W24-S06 M24

**Did:** `make run-unix` attaches the net and X disks and forwards host port 2222 to Burrow's ssh; `desktop-smoke`'s first boot starts dropbear before `startx`, and the host logs in while the desktop runs and sees Xfbdev and dwm in `ps`. Budgets: `ssh-bench` (login 1.2 s against 3; `scp` 1.0 and 1.1 MB/s against 0.8), `browser-bench` (first page 3.5 s against 6); `syslat` within its limit, `doom-bench` 104.4 fps. The guides: ARCHITECTURE.md §7.9, NETWORKING.md, UNIX.md, DESKTOP.md, PORTING.md. `tls-smoke`, `ssh-smoke`, `browser-smoke` and `desktop-smoke` green with `SMP=1`.

**Surprise:** `scp`'s speed is not the cipher (both stream alike, Burrow hashes 14 MB/s) nor dropbear's window; the plan's 1 MB/s budget sat on the measurement, so the budget went to 0.8 and the reason to RISKS. Trying the demo by hand found BUG-0032 (NetSurf found no resources under `/opt` on an ext2 root: `realpath` read `/opt`'s link) and BUG-0033 (still open: NetSurf as a console background job draws nothing while the shell sleeps). And TinyX will not start for a user unless it is set-user-id root, which a FAT disk cannot say: the desktop on go-unix.img runs as root.

**Next:** the wave summary above.

## 2026-11-10 — W24-S05 Browsing: clicks, keys and TLS

**Did:** `browser-smoke` browses: the tablet clicks the test page's link, URLs are typed into NetSurf's address bar, PageDown scrolls a long page to its end, Burrow's busybox `httpd` serves a page over loopback, an `https://` page loads with the test CA, and a certificate for another name gets NetSurf's Privacy error page. Each step waits for a pixel of the page it expects.

**Surprise:** nothing in the kernel; one thing in libnsfb: its X surface maps both Control keys to nothing, so the first typed URL arrived as `second.html\xFFuhttp://...` and the server log showed it. End and Backspaces clear the bar instead, and `sendkeys.py`'s `key` takes a count.

**Next:** W24-S06: M24, the demo in one boot, budgets and the guides.

## 2026-11-10 — W24-S04 NetSurf: the spike and a first page

**Did:** NetSurf 3.11's framebuffer front end on libnsfb's X surface, static for musl, with its own libraries from the netsurf-all bundle, xcb-util and libpng, over W16's X libraries and S01's curl and mbedTLS (`make browser`). The census on the host's Xvfb: 35 calls, all served. On Burrow, `make browser-smoke`: Xfbdev, then NetSurf on a test page from the host, drawn in 0.8 s with its styled box and its PNG, pixels checked.

**Surprise:** the spike had a fallback and did not need it: one session, and the kernel needed nothing. The work was all in the build: the buildsystem ignores `CPPFLAGS`, the host tools want the build machine's libpng, `LIBICONV_PLUG=NO` means GNU libiconv, a static link lost libXau, and a resource path without `${NETSURFRES}` gave a page with no stylesheets that never finished loading, which looked like a fetch bug until the log said `UnacceptableType`.

**Next:** W24-S05: clicks, keys and TLS in the browser.

## 2026-11-10 — W24-S03 Interactive sessions, scp and dbclient

**Did:** the host's `ssh -tt` on a pseudo-terminal the test owns: two shells at once, each with its own pty and session; `stty size` follows a resize and a `WINCH` trap fires; `^C` stops a foreground `sleep` with 130; `exit 7` comes back to the host. `scp` of 1 MiB both ways, checked by sha256. On the console root logs in to burrow with `dbclient` over loopback, with a key from `dropbearkey -y`, and copies a file with Burrow's own `scp`. `make ssh-bench`: about 1.7 s a login, 0.9 MB/s `scp`.

**Surprise:** three gaps, each a session's first step. A pty's slave had no owner, so dropbear's `chown` of it to the user ended the session; it now has one, as devpts gives it. An `scp` to ext2 wrote the whole file back for each KiB, O(n^2) on the disk; big files now go back by doublings and at close. And BUG-0031: `mkdir("/")` was `EACCES`, not `EEXIST`, so `mkdir -p` of any absolute path failed, even for root. My own test was wrong once too: a `WINCH` trap in the interactive shell never fires while `sleep` holds the foreground, on Linux as here.

**Next:** W24-S04: the NetSurf spike and a first page.

## 2026-11-10 — W24-S02 dropbear: the host logs in

**Did:** dropbear, its client, key maker and `scp` on the NETDATA disk; host keys made at first connection into `/etc/dropbear` on the ext2 root. A census of a session on the host, counting only dropbear's own processes; it found `set_robust_list` (musl's fork) and `execveat` (dropbear re-runs itself per connection), both now served with tests. `make ssh-smoke`: the host's OpenSSH logs in by password and by key, and a wrong password is refused. BUG-0030 on the way: nothing under a mount below a directory the ext2 root lacks could be reached.

**Surprise:** BUG-0030 had been there since W16: every data disk sits under `/opt`, and the initrd happens to have `/opt`, so only an ext2 root (W19) could show it, and nothing had run a disk's program there before. And getting a census on WSL took three tries: dropbear checks the modes of every directory up to `/`, `/mnt/c` shows every file as everyone's, and WSL's kernel hangs up a non-root dropbear's pty.

**Next:** W24-S03: interactive sessions, `scp` and `dbclient`.

## 2026-11-10 — W24-S01 TLS for C programs

**Did:** mbedTLS, curl over it, and a CA bundle, pinned and built static for musl (`scripts/net-ports.sh`) onto a new data disk at `/opt/net`; busybox's `wget` with its own TLS. A census of both on the host, and `make tls-smoke`: both fetch from the host's TLS server, curl checks the test CA and refuses a wrong name and an unknown CA.

**Surprise:** that nothing in the kernel had to change: the census's 37 calls were all served already. busybox's wget runs its TLS in a forked child over a socketpair, which W14's sockets handled unasked. And a `[ -n "$gone" ] && echo` line ended a `set -e` script silently when nothing had gone.

**Next:** W24-S02: dropbear, the host logs in.

## 2026-11-10 — W23 done: /proc and virtio devices (M23)

**Did:** the wave in seven slices. `/proc` over the process table, with links that read as the caller's (S01); CPU time counted by the nucleus at switches, ticks and ring crossings, `top` and `time` (S02); descriptors, `maps`, mounts, `ttyname`, `df` (S03); virtio-blk, several requests in flight, and a fake device for drivers' tests (S04); virtio-net and a DHCP client (S05); named datagram sockets, SysV semaphores and busybox's syslog (S06); and the milestone, with the run targets on virtio by default (S07). `make proc-smoke` and `make virtio-smoke` pass on four CPUs and on one.

**Surprise:** how much the tools leaned on details: `ps`'s header compiled only with an option, `ttyname` stat-checking its answer, `df` finding mounts by `st_dev`, an unnamed datagram sender's address of length 0. Each was cheap once a check on the host's Linux showed it. And BUG-0029: a state guessed from a timer raced the machine's load.

**Learned:** a pure core with a narrow interface keeps paying: procfs over `Source`, the drivers over the virtio transport and its fake device, DHCP over a `Link`. virtio-net came up on its first boot because the host tests had already found what there was to find.

**Next:** UEFI and GOP, towards real hardware.

## 2026-11-10 — W23-S07 M23

**Did:** the run targets boot virtio disks and virtio-net by default (`RUN_DISK_IF`, `NIC`), the smokes keep IDE and the e1000, and `virtio-smoke` covers both buses. `desktop-smoke` passed once on virtio disks and gained `top` in an st (`desktop: top lists Xfbdev dwm`). `smp-bench` 3.8x and 3.9x, `doom-bench` 111.8 fps. ARCHITECTURE.md §7.8, PORTING.md's /proc section.

**Surprise:** that the X desktop needed nothing for its disks to move: mounting by label made the bus invisible.

**Next:** the wave summary above.

## 2026-11-06 — W23-S06 Named datagram sockets and syslog

**Did:** named datagram Unix sockets: an unconnected datagram socket has a mailbox that any socket sends to by name, `connect` sets a default peer, `recvfrom` names the sender; socket nodes in `/dev`. SysV semaphores with `SEM_UNDO`. busybox `syslogd`, `logger` and `logread`: logger's line in syslogd's file and in its circular buffer. E14.F08, open since W14-S07, closed.

**Surprise:** that busybox's syslog needed so little beyond the socket: one more SysV object, and `/dev` taking a socket node. And Linux gives an unnamed datagram sender an address length of 0, not the 2 bytes of a bare family; socknames' check said so on the host before Burrow's did.

**Next:** W23-S07: M23.

## 2026-11-06 — W23-S05 virtio-net and DHCP

**Did:** `drivers/virtionet`, the virtio network card as `eth0` (receive buffers offered again, transmit slots freed on the interrupt, a zeroed header, no offloads), tested on S04's fake device. A DHCP client in `kernel/netstack`: messages built and parsed, the first exchange as raw broadcast frames before the stack exists, renewal over the stack's UDP; `eth0 dhcp` in net.conf or `net=dhcp` in the kargs. `NIC=virtio` for the run targets; `virtio-smoke` runs both network smokes on virtio-net with a lease; `make net-bench` on both cards.

**Surprise:** how little the stack had to know: the lease is taken on raw frames, the same way the boot's ARP check already spoke to the card before gVisor existed, and only then does the stack start with the leased address. virtio-net worked on its first boot; the host tests on the fake device had already found what there was to find.

**Bug:** BUG-0029: the full suite caught proctest's own stat saying `S`: S01 counted 10 ms in any system call as sleeping, and on a loaded machine the reader's own `openat` took that long. Only calls that wait count now.

**Next:** W23-S06: named datagram sockets and syslog.

## 2026-11-06 — W23-S04 virtio-blk

**Did:** `drivers/virtioblk`: virtio block devices as `block.Writer`s named `vda`.., requests as descriptor chains from slots with their own DMA pages, several in flight; the PCI side shared with virtioinput (`drivers/virtiopci`), chained descriptors in `kernel/virtio`, a fake device for tests (`virtio/virtiotest`). `DISK_IF=virtio` for the run targets; `make virtio-smoke` reruns the disk, dev and Unix smokes on virtio disks; `make disk-bench`.

**Surprise:** the size of the difference: 64 MiB written at 1.1 MiB/s through ATA's PIO and at 101.6 MiB/s through virtio-blk, read at 6.4 and 107. And the fake device needed the same discipline as a real one: two kicks served by two goroutines at once raced on the used index and lost a completion, which is what a single device engine never does.

**Next:** W23-S05: virtio-net and DHCP.

## 2026-11-06 — W23-S03 Descriptors, links and mounts

**Did:** procfs `fd/`, `fdinfo/`, `exe`, `cwd`, `root`, `maps`, `mounts` (and `/proc/mounts` as Linux links it), readable only by the process's user or root; opening `fd/N` reopens a path or shares a pipe's description. musl's `ttyname` works: the console's stdio is named `/dev/tty1` and `/dev/pts/N` can be stat'ed. `statfs` reports sizes from the file systems (`fsattr.Space`), and `stat` gives every mount its own `st_dev`. busybox `mount`, `df`, `fuser`, `lsof`; Go's `os.Executable`; each st on the desktop says which terminal it is.

**Surprise:** `df /tmp` printed the root file system: busybox finds a path's mount by `st_dev`, and every file had device 0. And `ttyname` is a check, not a lookup: musl stats the link's target and compares it with `fstat` of the descriptor, so the console's descriptions needed a name that `stat` agrees with, and the pseudo-terminals a `stat` at all.

**Next:** W23-S04: virtio-blk.

## 2026-11-06 — W23-S02 CPU time and top

**Did:** the nucleus counts every thread's user and kernel time and every CPU's user, kernel and idle time (`nucleus/cputime.c`), charged at switches, ticks and ring crossings; `nu_thread_times` and `nu_cpu_times`; `kt_cputime`. The Go kernel keeps the time of threads that end, fixes a process's at exit and gives it to the parent that reaps it: `times`, `getrusage`, `wait4`'s and `waitid`'s rusage, `/proc/stat`, the times in every `stat`, `task/<tid>/`. busybox `top` and `time`; `proc-smoke` watches a spinning program's `utime` grow.

**Surprise:** no sequence count was needed. Only the CPU running a thread ever writes its counters, and a reader never adds the stint in progress, so every counter only grows and a 64-bit load is enough. And busybox's `top` shows a program spinning on one of four CPUs at 26 %: it divides by all the CPUs' time, so the smoke reads `utime` from `/proc/<pid>/stat` instead of matching a percentage.

**Next:** W23-S03: descriptors, links and mounts.

## 2026-11-06 — W23-S01 /proc: the file system and the process table

**Did:** `kernel/procfs`, an `io/fs.FS` over a `Source` that `proc.System` implements, mounted at `/proc`: each pid's `stat`, `statm`, `status`, `cmdline`, `environ` and `comm`; `self`; `uptime`, `loadavg`, `meminfo`, `cpuinfo` (CPUID decoded in Go), `version`, `filesystems`, `sys/kernel`. The VFS walks as a caller now (`ResolveAs`, `ReadLinkAs`), which is what makes `self` the asker's. `execve` keeps argv and the environment, a sampler keeps the load averages, `sysinfo` reports them. busybox's `ps`, `free`, `uptime`, `pidof`, `pgrep`, `pkill`; `user/proctest` agrees with the host's Linux; `make proc-smoke`.

**Surprise:** busybox's `ps` printed no header; it is only compiled in with one of `ps`'s options (`FEATURE_PS_WIDE`). And a thread reading its own `stat` is inside a system call, so "not in a syscall" would have called it sleeping; Linux says running, so a call has to hold a thread 10 ms before it counts as waiting. WSL's kernel reports 0 resident pages for a tiny static program (RSS is counted in batches), so proctest only checks resident <= size.

**Next:** W23-S02: CPU time and top.

## 2026-11-06 — W22 done: sound and an absolute pointer (M22)

**Did:** the wave in six slices. Shared interrupt lines in Go (S01); an AC'97 driver and OSS's `/dev/dsp` (S02); Doom's sound effects, and BUG-0028 on the way (S03); a virtio 1.0 transport and the tablet's driver (S04); the tablet as `/dev/input/event2` and as moves in `/dev/input/mice`, followed by paint, X and Qt, with absolute steps in the harness (S05); and the desktop smoke with both, a click by position moving dwm's focus and Doom heard from dmenu (S06). `make sound-smoke`, `make tablet-smoke` and `desktop-smoke` pass on four CPUs and on one.

**Surprise:** how much of the wave was the test harness hearing and pointing: a WAV checker that tells sounds apart by pitch, QMP beside the monitor, and resynchronising a relative stream by overshooting edges. And BUG-0028, a crash in `posix_spawn` that only the first program to call `system()` could find.

**Learned:** QEMU's pc machine shares lines as soon as there are a few PCI devices; doing sharing in Go first made the AC'97 and the tablet uneventful. An absolute pointer is easy for programs that read it, and only the relative stream needs care.

**Next:** UEFI and GOP, towards real hardware; virtio-blk and virtio-net could reuse the transport.

## 2026-11-06 — W22-S06 M22

**Did:** `desktop-smoke`'s first boot with the tablet and a recording AC'97: the pointer put on the first terminal and clicked gives it dwm's focus back from the second, and Doom's menu sounds from dmenu are in the WAV (5 found). The M22 docs: ARCHITECTURE.md §7.7, DESKTOP.md and PORTING.md sections on sound and the pointer. Budgets: `doom-bench` with sound 121.5 fps (budget 20), `mem-smoke`'s `syslat` within its budget in `make test`; sound, tablet and desktop smokes green with `SMP=1` too.

**Surprise:** dwm puts a new window in the master area, so the second terminal is on the left and the first on the right; the first try clicked the window that already had the focus. And busybox's `tty` cannot name a pseudo-terminal on Burrow (there is no `/proc/self/fd`), so the shells tell themselves apart by a variable.

**Next:** the wave summary above.

## 2026-11-06 — W22-S05 An absolute pointer everywhere

**Did:** `/dev/input/event2`, the tablet as Linux evdev (`EV_ABS`, `EVIOCGABS`); `/dev/input/mice` gets its packets as moves scaled to the screen; paint reads the tablet directly, X follows through mice with `xaccel` turning acceleration off, Qt's evdev handler gets `event2` with `abs`. The harness puts the pointer on exact pixels through QMP (`screen`, `abs`), and `make tablet-smoke` checks all three: paint's stroke pixels, xhello's click at exactly (400,200), qtdemo's button and menu. PIT-32, PIT-73 and PIT-75 closed: `run-desktop` and `run-qt` need no grab.

**Surprise:** how little resynchronising a relative stream takes. TinyX eats its first packets while it works out the mouse's protocol, so its pointer and the kernel's idea of it part at once; overshooting by a screen whenever the tablet reaches an edge lets both clamp to the same place, and from there every move is exact. Qt scales by max minus min, one less than the range, so it lands up to a pixel left of everyone else.

**Next:** W22-S06: M22.

## 2026-11-05 — W22-S04 virtio and the tablet

**Did:** a virtio 1.0 PCI transport in `kernel/virtio` (capabilities, the status handshake, feature negotiation, split virtqueues, notification, the ISR), tested against a device played in Go; `drivers/virtioinput` drives QEMU's virtio tablet on the shared line 11: `QEMU Virtio Tablet, abs x 0-32767 y 0-32767, irq 11`, and a click arrives as EV_KEY BTN_LEFT. `make tablet-smoke`; `TABLET ?= 1` gives the run targets the tablet.

**Surprise:** two small ones. QEMU counts the name's NUL in its size, so the name came out with a trailing NUL; and QEMU hands the pointer's buttons to the tablet as soon as its driver is ready, so the tablet cannot join every smoke boot until S05 moves the keys files' mouse steps to absolute ones.

**Next:** W22-S05: an absolute pointer everywhere.

## 2026-11-05 — W22-S03 Doom makes noise

**Did:** a sound module for doomgeneric (eight channels of Doom's effects mixed in a thread into `/dev/dsp`, about 0.1 s ahead of the ear); `doom-smoke` records it and hears eight separate sounds, the pistol among them; the timedemo still runs at 127.8 fps. Fixed BUG-0028 on the way.

**Surprise:** BUG-0028. The first Doom with sound died in musl's `posix_spawn`: a build slip made Doom call `I_Error`, whose error box runs `system()`, and nothing on Burrow had ever called `system()`. Two holes were behind it: the fork shape of `clone` ignored the new stack musl's vfork-style spawn passes, and Burrow's `sh` had no `-c`.

**Next:** W22-S04: virtio and the tablet.

## 2026-11-05 — W22-S02 AC'97 and /dev/dsp

**Did:** an AC'97 driver (codec set-up, a 32-buffer ring of DMA pages, interrupts on a shared line) and `/dev/dsp` with OSS's playback interface over it; `user/tone` plays two tones that QEMU records to a WAV file and `checkwav.py` measures: 440 Hz for 1.0 s, 880 Hz for 0.5 s. Burrow makes sound.

**Surprise:** the card came up on IRQ 11 beside the e1000, as the plan feared, and S01 made that a non-event. The one wrong guess was in the test: the two tones followed each other with no silence, so the checker had to tell them apart by pitch.

**Next:** W22-S03: Doom makes noise.

## 2026-11-05 — W22-S01 Shared interrupt lines

**Did:** `driver.Lines`: one goroutine per interrupt line calls every driver registered on it, each checks its own device and says whether the interrupt was its own; unclaimed interrupts are counted and logged once. The e1000 moved onto it; the boot log lists the lines (`irq 11: e1000`).

**Surprise:** none in the code; the reason for the slice was the nucleus's one-waiter rule (`irq_wait` answers EBUSY to a second thread), which would have made the second PCI device on QEMU's line 11 fail to start. Fixing it in Go kept the nucleus unchanged.

**Next:** W22-S02: AC'97 and `/dev/dsp`.

## 2026-11-05 — W21 done: a firmware framebuffer (M21)

**Did:** the wave in five slices. stage2 sets a VBE mode from a `video` payload, padded scanline and all (S01); the mode goes up in boot_info, checked by the nucleus (S02); the Go kernel draws on it in any pixel layout, DISPI only as the fallback (S03); the framebuffer is write-combining in the kernel and in programs (S04); and `make fb-smoke` runs the console, fbtest, paint, Doom and X at 1280x1024 with a 5248-byte pitch (S05).

**Surprise:** two old bugs surfaced on the way, neither in the framebuffer's code: BUG-0023, the rare hang open since W19 (two kills of one thread, found by W20's hang dump once four CPUs made it common), and a framebuffer mapped with two memory types since W11. The odd geometry itself found nothing: the habit of stepping by `line_length` from W8 (PIT-27) had held everywhere.

**Learned:** QEMU's tidy defaults hide whole classes of mistakes (a tight pitch, XRGB pixels, ignored memory types); asking it for the untidy case on purpose, and testing the layouts it never offers on the host, is how the emulator keeps standing in for real hardware.

**Next:** the rest of E18 (sound, an absolute pointer), or UEFI and GOP for real machines; PIT-59 remains open.

## 2026-11-05 — W21-S05 A hostile geometry, M21

**Did:** `make fb-smoke`: two images at 1280x1024 with a padded 5248-byte pitch run the console, fbtest's bars, a paint stroke, Doom's title, and Xfbdev with xhello, checked by 35 pixels at the right and bottom edges. Docs on drawing by `line_length` in ARCHITECTURE.md, DESKTOP.md and PORTING.md.

**Surprise:** nothing needed fixing. Every program that draws on the framebuffer already took its size from fbdev and stepped by the pitch.

**Next:** the wave summary above.

## 2026-11-05 — W21-S04 A write-combining framebuffer

**Did:** the PAT's entry 1 is write-combining on every CPU; `nu_mmio_map` maps a framebuffer WC and refuses to map a page with a second cache type; a program's mmap of `/dev/fb0` is WC too, through mprotect and fork. `make fb-bench` prints fill and scroll times as a baseline.

**Surprise:** the bigger half was a bug nobody had seen: since W11 the kernel mapped the framebuffer uncached while every program that mmapped `/dev/fb0` got it write-back, one physical page under two memory types. QEMU cannot show the difference, and real hardware would have. The cache type now travels with the page in Go (`ProtWC`), so fork and mprotect cannot lose it.

**Next:** W21-S05: a hostile geometry, fb-smoke, M21.

## 2026-11-05 — W21-S03 The Go kernel draws on the firmware's mode

**Did:** gfx draws on bytes with a pixel format (XRGB8888 stays the fast path; BGR, RGB565 and 24 bpp work on the host); the display driver takes the firmware's mode from boot_info on any adapter and keeps DISPI as the fallback; /dev/fb0 reports the real depth and colour fields. Every smoke passes at 1024x768 from VBE, and booted at 1280x1024 with a 5248-byte pitch the console and fbtest are straight.

**Surprise:** how little was left to fix on Burrow itself: the console grid, fbtest, paint and Doom already stepped by the pitch, a habit from PIT-27 in W8. The work was in gfx's assumption of four-byte XRGB pixels, which only host tests can exercise because QEMU never offers anything else.

Also: BUG-0023, open since W19, reproduced in this slice's four-CPU `make test`, and the hang dump from W20-S01 showed it at once: `exit` stuck in a nucleus kill of a thread that a late request had already killed and reaped. Two owners of one cleanup; one of them now only waits.

**Next:** W21-S04: a write-combining framebuffer.

## 2026-11-05 — W21-S02 The framebuffer in boot_info

**Did:** stage2 records the VBE mode it set in boot_info (base, size, pitch, depth, and the colour fields in the reserved space); the version numbers moved to 2 and 3, so a mixed image stops at the loader; the nucleus checks the descriptor with a pure, host-tested module (`fbdesc.c`) and prints it, or clears it so Go never trusts a bad one; `kernel/bootinfo` parses it. REG-0009: a missing mode boots on the DISPI fallback.

**Surprise:** the framebuffer fields were already in boot_info from W2, zero and waiting, so the contract only had to grow into its reserved space. The cost was elsewhere: the `boot_info v2 ok` markers carried the version in their text, so the bump is also a marker change, done deliberately and noted in BOOT_PROTOCOL.md.

Also: mem-smoke timed out at 300 s twice, not hung but slow (memtest 81-84 s on four CPUs, 56 on one); its hang guard is 480 s now, and the four-CPU fault path's cost is noted in the wave file.

**Next:** W21-S03: gfx and fbdev believe the descriptor.

## 2026-11-05 — W21-S01 A VBE mode set in stage2

**Did:** a `video` payload (`mkimage -video WxHxB[,pitch]`) that stage2 reads as its last real-mode step to find and set a linear VBE mode through the BIOS, with a padded scanline through 4F06 when asked; its messages go to COM1 only. The Go images ask for 1024x768x32; `make vbe-smoke` boots an odd 1280x1024 mode with a 5248-byte pitch and a mode that does not exist.

**Surprise:** that it all worked on the first boot, and that SeaBIOS's vgabios honours 4F06, which is the only way to get a padded pitch out of QEMU. It also rounds: 1700 bytes came back as 1696, so reading back the card's answer was not optional.

**Next:** W21-S02: the mode in boot_info.

## 2026-11-05 — W20 done: many CPUs, hardened (M20)

**Did:** the wave in eight slices. A hang watchdog and a stress test first (S01, which found BUG-0026), then the CPU's own protections while there was still one CPU: SMEP, SMAP and NX everywhere (S02), XSAVE and AVX (S03), ACPI tables and a real poweroff (S04). Then the other CPUs: started through a trampoline with per-CPU state behind GS (S05), scheduling from one run queue (S06), TLB shootdown and user threads anywhere (S07), and the Go kernel with a P per CPU (S08). Four CPUs run a CPU-bound program 3.8 times faster than one, and `make test` is green with four and with one.

**Surprise:** how much of the work was the one-CPU assumptions nobody had written down: `swapgs` that the plan said we did not need, a kernel stack another CPU still cached, a page fault that only one CPU could make safe (BUG-0027), and an idle CPU that slept too deeply for a request that crosses CPUs. Each was invisible until a second CPU existed, and each failed loudly once it did.

**Learned:** write the test that a second CPU would break before giving it the chance, and keep one-CPU runs in the suite: they are what tells a race from a regression.

**Next:** W21, a firmware framebuffer (WAVE-21-framebuffer.md); BUG-0023 and PIT-59 remain open.

## 2026-11-05 — W20-S08 Go on every CPU, M20

**Did:** `sched_getaffinity` reports every CPU online, so the Go kernel runs with four Ps and user programs see four (`nproc`, `sysconf`, a Go program's GOMAXPROCS); a `parallel` selftest proves four goroutines run at once; every boot runs on four CPUs with multi-threaded TCG (`SMP ?= 4`, `SMP=1` for one); `make smp-bench`.

**Surprise:** the first boot with four Ps crashed in the Go runtime's allocator: two CPUs faulting on one demand-zero page, the second called a bad pointer (BUG-0027), and the same race was waiting in user processes. Then mem-smoke timed out: not a hang, but a page fault two and a half times slower, because a request and its answer each woke a halted CPU by IPI. Polling 200 us before halting brought it back near one CPU's speed.

**Next:** W21, a firmware framebuffer.

## 2026-11-05 — W20-S07 TLB shootdown, and user threads everywhere

**Did:** every page-table change to a present entry is flushed on every CPU that may cache it before the call returns (`tlb.c`: each CPU publishes its CR3; an IPI to the others on that root, or to all for the upper half; spinlock loops answer shootdowns so nobody deadlocks with interrupts off); freed frames wait in a batch for one shootdown. Then Go's threads and user threads run on any CPU, kernel stacks are freed at join again, and a kill or interrupt reaches a thread computing on another CPU with an IPI. `SMP=4 make go-smoke ports-smoke` pass.

**Surprise:** with the remote flush switched off, the first thing to break wasn't the new shootdown test but the futex ping-pong just before it: a joined thread's kernel stack, unmapped and reused, still cached on the CPU that ran it. Skipping the flush for the test page alone makes `smp_shootdown_protect` fail where it should.

**Next:** W20-S08: Go on N CPUs (`sched_getaffinity`, GOMAXPROCS), budgets, every smoke on four CPUs, M20.

## 2026-11-05 — W20-S06 Scheduling on every CPU

**Did:** one run queue for every CPU: the scheduler's lock is held across the context switch and dropped by the thread switched to; an idle thread and a 1 kHz timer on every CPU; wake IPIs to idle CPUs; spinlocks for the frame allocator, page tables and kprintf. Kernel threads run anywhere; the Go kernel and user threads stay on CPU 0 until S07 brings TLB shootdown. New ktests ping-pong futexes across four CPUs and move threads between them; `make ktest` runs every suite on one CPU and on four; REG-0008 breaks the trampoline.

**Surprise:** a `hlt` written over the trampoline did not stop the AP: QEMU resumes a halted CPU at the second STARTUP IPI, and it walked on into the rest of the real code. `jmp $` does stop it. And a kernel stack can't simply be unmapped at join any more: a CPU that ran the thread may still cache the translation, so a stack is freed only when the joining CPU is the only one that touched it.

**Next:** W20-S07: TLB shootdown, then user threads on every CPU.

## 2026-11-05 — W20-S05 Application processors

**Did:** per-CPU state behind GS, with `swapgs` on every ring-3 entry and exit and two SYSCALL entries that the scheduler switches between; a GDT, TSS and stacks for each CPU; a trampoline that takes an AP from real mode straight to long mode; INIT-SIPI-SIPI; APs that idle and run a function from their mailbox. Four CPUs come up on QEMU, and a ktest has all of them add to one spinlocked counter.

**Surprise:** the wave plan said `swapgs` was not needed. It is: a ring-3 `mov gs, ax` sets GS's base, and the next entry would have read the per-CPU data through it. SYSCALL leaves no free register to decide whether to swap, so there are now two entries (ADR-0011), and a ktest reloads GS in ring 3.

**Next:** W20-S06: scheduling on every CPU (PIT-60's list first).

## 2026-11-05 — W20-S04 ACPI

**Did:** a host-tested ACPI reader (RSDP, RSDT/XSDT, MADT, FADT, `\_S5` from the DSDT), the CPU list at boot, and a real power-off: `poweroff` with no test device now turns QEMU off through ACPI S5.

**Surprise:** QEMU's `\_S5` package sits within twelve bytes of the end of my test table, and my scan stopped twelve bytes early; the unit test caught it before any machine did.

**Next:** W20-S05: the application processors.

## 2026-11-05 — W20-S03 XSAVE and AVX

**Did:** XSAVE in place of FXSAVE when the CPU has it, with AVX's state kept per thread, and a CPU that offers AVX: QEMU's Broadwell model.

**Surprise:** `qemu64` with `+xsave` hangs QEMU's TCG on the very instruction that enables XSAVE, with no fault to see; the monitor's `info registers` and `addr2line` found it in a minute. Named CPU models work. And the plan's XSAVEOPT would have been a quiet bug: it may skip the legacy registers that Go reads back for signal frames.

**Next:** W20-S04: ACPI, the machine's tables and a real poweroff.

## 2026-11-05 — W20-S02 SMEP, SMAP and NX

**Did:** SMEP and SMAP on (CPUID, CR4), a CPU that has them in every QEMU run, ktests that prove a ring-0 read or run of a user page faults, and an NX audit.

**Surprise:** that it was this quiet: with SMAP on, the full `make test` passed at once. W9's choice to reach user memory only through the physmap, never through the user's addresses, meant there was nothing to bracket with `stac`.

**Next:** W20-S03: XSAVE, then a CPU with AVX.

## 2026-11-05 — W20-S01 A hang watchdog

**Did:** a dump of every process, thread and kernel goroutine, on Alt+SysRq, which the smoke harness now presses whenever a boot hangs; `waitstress`, children ending in six ways while their parent waits, in `make test`. BUG-0023 did not show in 17 boots; the first dump found a leak instead (BUG-0026): handlers of threads that ended while blocked never returned.

**Surprise:** the tool paid for itself before it was finished: the first dump came from a run that had only run out of time, and showed thirty goroutines that had no business existing. And QEMU's `sysrq` key is PrintScreen; only Alt+SysRq gives the scancode the console expects.

**Next:** W20-S02: SMEP, SMAP and NX everywhere.

## 2026-11-04 — W19 done: a multi-user Unix (M19)

**Did:** the wave in six slices. ext2 read (S01) and written (S02), checked by e2fsprogs at every step; users and groups with Linux's rules (S03); owners and permissions (S04); one path walker with symbolic and hard links (S05); busybox's login tools, an ext2 root disk and the demo (S06). Burrow boots to `login:`, keeps people out of each other's files, and remembers it across reboots.

**Surprise:** how often the host's Linux corrected my tests rather than my kernel: four times across credtest, permtest and linktest. Writing the test program first and running it on Linux was the best habit of the wave. The bugs it did find in the kernel (BUG-0024, BUG-0025) were both old shortcuts that nobody had read until owners existed.

**Learned:** an independent checker beats a second implementation; and a feature that adds a field to everything (an owner) makes every old place that invented that field a bug.

**Next:** E12 (hardening, SMP), or the rest of E18 (sound, an absolute pointer); BUG-0023 and PIT-59 remain open.

## 2026-11-04 — W19-S06 Logging in, an ext2 root, M19

**Did:** busybox's login tools, the root disk (`scripts/mkroot.py`: mke2fs, then debugfs for owners and modes), `login` at boot, the kernel mounting a `BURROWROOT` disk at `/`, and `make unix-smoke`: burrow logs in and is refused `/etc/passwd`, `su` to root adds alice, and alice logs in after a reboot.

**Surprise:** the demo worked nearly at once, and the one real bug it found was a lie: an open file's `fstat` making up mode 0644, which turned `/etc/shadow` world-readable after `passwd` (BUG-0025). busybox's `allnoconfig` leaves its uid ranges at 0, which gave alice uid 1.

**Next:** W19's end; then E12.

## 2026-11-04 — W19-S05 Symbolic and hard links

**Did:** one path walker for the whole VFS, links in memfs, ext2 and tarfs, and the link calls. Every path a program gives is now walked a component at a time, so `..` after a link means what it means on Linux and search permission is checked where a link leads, not only where the text says.

**Surprise:** how little broke. The full `make test` before anything else found one thing: two "directories" that never existed (`/dev/shm`, `/dev/pts`), which the text cleaning had never asked about. And linktest's first run on the host failed for my own reason: a relative test directory makes an "absolute" link relative.

**Learned:** a walker that hands back a link-free path lets every other call stay as it was; the change is one place wide.

**Next:** W19-S06: busybox's login tools, an ext2 root disk, and the M19 demo.

## 2026-11-04 — W19-S04 Owners and permissions

**Did:** owners on every file system that can keep one (ext2, memfs, the initrd's tar headers), `chmod` and `chown` with Linux's rules, and the permission checks on every path call, `open`, `execve` and `access`. `permtest` passes as root on Linux, then on Burrow on memfs and on ext2; credtest's set-id case runs on Burrow now that chown works.

**Surprise:** Linux reads one class of bits, not the best of three: a user whose real group owns a file gets the group's bits even when "others" may read. My test assumed otherwise and Linux corrected it. Running permtest on ext2 as well as memfs found the one check I had left out: `stat` needs search permission too.

**Learned:** the same test on two file systems is two tests: the second one found what the first could not.

**Next:** W19-S05, symbolic and hard links, and one path walker in place of the text cleaning.

## 2026-11-04 — W19-S03 Users and groups

**Did:** credentials per process with Linux's rules for the sixteen id calls, set-id `execve` with `AT_SECURE`, `kill`'s permission check, and socket peers that carry real ids instead of root's. `credtest` passes as root on Linux and on Burrow.

**Surprise:** both failures on Linux were the test's: a user may `setresgid` to any id it already holds, and WSL's `/tmp` is `nosuid`, so a set-uid copy there silently runs as its caller. Testing the test on Linux first is what found them. And the plan was wrong twice where Linux is clear: peer credentials are the effective ids, and `kill` looks at the target's real and saved uid.

**Next:** W19-S04: owners on new files, `chmod` and `chown` that change something, and permission checks.

## 2026-11-04 — W19-S02 Writing ext2

**Did:** the writer: allocation from the bitmaps, whole-file data in runs of blocks with indirect blocks in front, directory entries into gaps or new blocks, rename by Linux's rules, a commit after every operation. Seeded random sequences on ext2 and memfs agree, and `e2fsck -fn` accepts every image; the workbench smoke runs again on an ext2 home and `e2fsck` finds it clean.

**Surprise:** that it agreed with memfs and e2fsck on the first run, so I broke it on purpose (group descriptors not written) to see the test bite: `e2fsck` caught it at the first seed. The only failure was the test's own volume running out of inodes.

**Learned:** a checker that someone else wrote is worth more than any number of my own tests: the reader of S01 and the writer here never got to agree on a mistake.

**Next:** W19-S03, users and groups: credentials on processes and the `set*id` calls.

## 2026-11-04 — W19-S01 Reading ext2

**Did:** `kernel/fs/ext2`, a read-only ext2 reader in six small files, tested only on volumes e2fsprogs made: 1 and 4 KiB blocks, revision 0, holes up to the triple indirect block, hard links, fast and slow symbolic links, an htree directory, owners set by `debugfs`. `vfs.Attr` carries owners, links and inode numbers through `FileInfo.Sys()`, and `stat` reports them. The kernel tells ext2 from FAT by the superblock's magic; disk-smoke reads an ext2 volume on hdc. ADR-0010 records why ext2.

**Surprise:** how much of the format a reader can ignore: an htree index is invisible to a linear reader by design, and revision 0 differs only in the inode size and the directory entries' name length. Also that `mke2fs -r 0` is gone in e2fsprogs 1.47, and that `mke2fs` keeps only its last `-E`.

**Next:** W19-S02, writing ext2, checked by `e2fsck` after random sequences of operations.

## 2026-11-04 — W18 done: foundations for bigger programs (M18)

**Did:** the wave in six slices. Copy-on-write fork, all in Go (S01); lazy `execve`, tuned by measurement to fault around program images only (S02); shared objects behind `MAP_SHARED`, `/dev/shm` and `memfd_create`, with `pread64`/`pwrite64` at last (S03); SysV shared memory, which switched on TinyX's MIT-SHM, and Doom in X at three quarters of its fbdev rate (S04); dynamic linking through musl's loader (S05); batched fork and `make mem-bench` (S06). Fork of a 64 MiB process: 324 ms at the start of the wave, 48 ms at the end.

**Surprise:** the kernel needed less than the plan feared and the measurements more. Dynamic linking and MIT-SHM each took a page of kernel code because earlier waves had built the rest; the time went into finding where the milliseconds were, and twice the obvious culprit (fault reads, nucleus calls) was not it.

**Learned:** time the thing from inside before optimising it; a single benchmark run is an anecdote.

**Next:** E12 (hardening), or the rest of E18 (ext2, shared Qt and X libraries, sound); see BACKLOG.md.

## 2026-11-04 — W18-S06 Budgets and the memory guide

**Did:** two batched nucleus calls for fork and the Go side measured and tightened: a 64 MiB fork from 86 to 48 ms. `make mem-bench`, the memory table in MEMORY_MAP.md, dynamic linking in PORTING.md. S04's question about st settled: S02 was as slow, its earlier figure a lucky run.

**Surprise:** net-smoke failed one run in six with a TLS dial timeout. A pcap of a failing run showed the handshake done on the wire and 30 s of silence, so the packets were fine and the wake-up was lost: a blocked `epoll_wait` never watched sockets added after it began, the shape of every Go dial (BUG-0022).

## 2026-11-04 — W18-S05 Dynamic linking

**Did:** `PT_INTERP` in `execve`: the program and musl's loader are mapped, the loader starts with `AT_BASE`, and the rest is user space. `/lib` on the initrd holds the loader and two test libraries; `dynhello` calls a linked library and a `dlopen`ed plug-in, on Linux and on Burrow.

**Surprise:** it worked on Burrow at the first boot. Everything musl's loader asks of a kernel (file mappings at fixed addresses, `mprotect`, reading files) was already there from W12 and W14; the kernel's own share of dynamic linking is a page of code.

**Next:** W18-S06, budgets, the memory guide, M18.

## 2026-11-04 — W18-S04 SysV shared memory and MIT-SHM

**Did:** `shmget`, `shmat`, `shmdt` and `shmctl` over S03's shared objects, attachments kept in each process's memory so fork and exit need no extra code; Doom's X backend draws through MIT-SHM. Doom in X: 37 fps before, 95 now, three quarters of the fbdev rate.

**Surprise:** TinyX had MIT-SHM all along; W16's docs said it was not built, but it was only failing for want of `shmat`. The last few frames a second came from letting Doom render into the shared segment instead of copying a frame into it.

**Next:** W18-S05, dynamic linking.

## 2026-11-04 — W18-S03 Shared memory

**Did:** shared objects that own frames, behind `MAP_SHARED|MAP_ANONYMOUS`, `memfd_create` and POSIX `shm_open` under `/dev/shm`; `pread64` and `pwrite64`. `shmtest` passes all 15 checks on Linux and on Burrow.

**Surprise:** the only failures were two calls nobody had needed in eighteen waves: `pread64` and `pwrite64`. Copy-on-write from S01 made the design simple: a shared page is just one that is never cow.

**Next:** W18-S04, SysV shared memory and MIT-SHM.

## 2026-11-04 — W18-S02 Lazy execve

**Did:** `execve` maps a program's file instead of reading it whole: whole pages fill at first touch (64 KiB at a time), edge pages and the bss are mapped at once. Qt's first frame dropped from 1.8 to about 1.4 s; the X server starts faster; st is unchanged.

**Surprise:** the obvious version made st a quarter slower, and the obvious fix (read more per fault) made it slower still. Bisecting by measurement found two separate costs: faults are expensive here (each is a dispatcher round trip), so a lazy bss is a loss; and fault-around for every file mapping punished fontconfig, which touches a little of many fonts. Fault-around now applies to program images only.

**Learned:** Linux's defaults assume cheap faults; measure each one on Burrow before copying it.

**Next:** W18-S03, shared memory.

## 2026-11-04 — W18-S01 Copy-on-write fork

**Did:** the W18 plan, then copy-on-write fork, all in Go: frames counted per family, pages shared read-only after fork, copied at the first write by the program or the kernel. Fork of a 64 MiB process: 324 ms before, 86 ms now; a waiting child no longer costs 58 MB.

**Surprise:** the unit tests passed and the first boot died: the dispatcher had never sent a fault on a present page to Go, because until now such a fault was always a real one. The fake nucleus exercised `FaultIn` directly and could not notice.

**Learned:** test new fault handling through the dispatcher, with the error code the hardware gives.

**Next:** W18-S02, lazy `execve`.

## 2026-11-04 — W17 done: on the network (M17)

**Did:** the wave in six slices. A Go driver for the e1000 with rings in nucleus frames (S01); gVisor's TCP/IP stack vendored into the kernel, with loopback, `/etc/net.conf` and a `net` command (S02, ADR-0009); `AF_INET` and `AF_INET6` sockets as files over its endpoints, checked by `nettest` on Linux and on Burrow (S03); names, raw ICMP for `ping`, busybox's network applets and `make net-smoke` (S04); servers inside Burrow reached through forwarded ports, busybox `httpd` and Go's `net/http` (S05); `gofetch` over TLS, `make run-net`, `make net-bench` and the guide (S06). The M17 demo: `wget` from the host, `gofetch https://example.com/` with its certificate checked, `httpd` inside Burrow serving the host.

**Surprise:** how little of it was kernel work once the stack was in: S04's raw sockets and a host name were the only kernel changes after S03, and S05 needed none. Taking a stack (ADR-0009) rather than writing one left the time for the tests, which found most of the problems in themselves: log levels, job numbers, a test server that serialised its TLS handshakes.

**Learned:** a module's `go` line is a runtime setting too (twice in this wave: the kernel and the Go user programs).

**Next:** E18 (copy-on-write fork, shared memory, dynamic linking) or E12 (hardening); see BACKLOG.md.

## 2026-11-04 — W17-S06 gofetch, run-net and the networking guide

**Did:** `gofetch` (Go's `net/http` and `crypto/tls`, Mozilla's roots built in), TLS in `make net-smoke` against a throwaway certificate on the host, `make run-net`, `make net-bench` with budgets, and `docs/06-guides/NETWORKING.md`. From Burrow, `nslookup example.com` and `gofetch https://example.com/` work.

**Surprise:** one hang in the first TLS run, never repeated; the cause was likely the Python test server, which did every handshake in its accept loop, and it no longer does.

## 2026-11-04 — W17-S05 Servers inside Burrow

**Did:** servers inside Burrow reached from the host through QEMU's forwarded ports: busybox `httpd` serving `/home` for 50 connections, restarted on the same port at once, and a new Go program, `goserve`, serving it with `net/http`; the host checks every byte (`tests/smoke/fetch.py`, in `make net-smoke`).

**Surprise:** not one kernel change; the sockets of S03 were enough for a forking C server and Go's epoll-driven one. All three failures on the way were in the test: httpd's log level, a fetcher that waited to see the server down when the restart was too quick to notice, and ash's job numbers.

**Next:** W17-S06, `make run-net`, `gofetch` over TLS, `make net-bench` and the networking guide.

## 2026-11-04 — W17-S04 Names and the outside

**Did:** the name files on the initrd, a settable host name, raw ICMP sockets, busybox with its network applets, and `make net-smoke`: busybox's `wget` fetches files by name and by address from a Python server on the host (the 1 MiB one checked with `md5sum -c`), and `ping` reaches the gateway.

**Surprise:** busybox's ping asks for a raw socket, not the datagram ping socket planned for it; gVisor had raw endpoints ready, so it cost a branch. The only failure on the way was busybox's own: `md5sum -c` is a separate option.

**Next:** W17-S05, servers inside Burrow: busybox `httpd`, `hostfwd`, and a Go `net/http` server.

## 2026-11-04 — W17-S03 Sockets for user programs

**Did:** `AF_INET` and `AF_INET6` sockets for user programs: TCP and UDP over gVisor's endpoints, as files that poll, block and get interrupted like every other, with Linux's error numbers and the common options. `nettest` passes its 19 checks on Linux and on Burrow.

**Surprise:** how little glue it took: the Unix socket calls needed one branch each, and nettest passed on Burrow at its first boot. The one failing host test was the test's own mistake (`accept4`'s flags are the new socket's, not the listener's). Loopback runs at 35 MB/s, a sixtieth of the host's.

**Next:** W17-S04, names and the outside: `/etc/resolv.conf`, busybox `wget` and `ping`, and `make net-smoke`.

## 2026-11-04 — W17-S02 TCP/IP in the kernel

**Did:** gVisor's TCP/IP stack, pinned and vendored (ADR-0009), in `kernel/netstack`: loopback and eth0 from `/etc/net.conf`, routes, ping, and a `net` console command. The gateway answers ping at boot; host tests run TCP between two stacks on a fake cable. Also BUG-0021, a boot selftest threshold that failed one run in many.

**Surprise:** the stack was the easy part: gVisor's channel and ethernet endpoints made the bridge to the card two short pumps, and its tests passed at the first run. The catch was in `go.mod`: requiring gVisor raised the module's Go version, and with it the runtime's GODEBUG defaults; the first boot showed a `prctl` the shim had never seen.

**Learned:** a module's `go` line is also a runtime setting; pin the GODEBUG defaults when only the language version has to move.

**Next:** W17-S03, sockets for user programs.

Links: ADR-0009, BUG-0021

## 2026-11-04 — W17-S01 An e1000 driver

**Did:** a Go driver for the Intel 82540EM: reset, the MAC from the EEPROM, receive and transmit rings in nucleus frames, interrupts as wake-ups; a `netdev` registry where it appears as `eth0`; and an ARP check at boot that gets an answer from QEMU's gateway (`make go-smoke`). Host tests run the driver against a fake card that really walks the rings.

**Surprise:** nothing on the nucleus side: frames with physical addresses and any ISA interrupt line were already there from W7 and W9. And every QEMU boot has had an e1000 all along; the PCI scan has listed it since W8.

**Next:** W17-S02, gVisor's TCP/IP stack in the kernel.

## 2026-11-04 — W16 done: an X11 desktop (M16)

**Did:** the wave in six slices. The X stack built static for musl and tried on the host's Xvfb first, with a census of its calls (S01); TinyX's `Xfbdev` on Burrow serving a first client, which needed interval timers, the console keymap and a mouse that answers exactly like mousedev (S02, BUG-0018); st on pseudo-terminals, new kernel work with a controlling terminal per process (S03, BUG-0019, BUG-0020); dwm and dmenu, which needed `#!` scripts in `execve` and Xlib's locale data (S04); Doom in a window with our own backend, and `make x11-bench` (S05); `startx`, `make run-desktop`, `make desktop-smoke` and the guide (S06). The M16 demo is `make desktop-smoke`: `startx`, two terminals, `vi` in one, Doom from dmenu, quit, the console back, and a second boot finds the home disk as it was.

**Surprise:** again how little the big programs asked of the kernel; the pseudo-terminal pair was the only large piece. Most of the time went into what sits between a program and a test: windows that map seconds after the keys meant for them, an X error from a window that closed while being looked at, a census run that waited all night for keys that came too early.

**Learned:** wait for the thing, not for a time, and give every wait a limit.

**Next:** W17, networking (e1000, gVisor's `tcpip`, `AF_INET` sockets); its download needs a go-ahead first.

## 2026-11-04 — W16-S06 startx and the desktop guide

**Did:** `startx` (a busybox script on the X disk), a default session and `workbench/.xinitrc`, `make run-desktop`, `make desktop-smoke` in `make test` (two boots: the desktop session, then the home disk checked), `DESKTOP.md`, and PORTING.md's X11 section.

**Surprise:** the whole session passed on its first run; the only change it needed elsewhere was `xfocus` waiting for the server, so the waiters can start before it.

**Next:** W17.

## 2026-11-04 — W16-S05 Doom in a window, and the desktop timed

**Did:** Doom runs in a dwm window, started from dmenu, with our own Xlib backend (no XKB) built from the same engine as the fbdev Doom; `make x11-smoke` plays the title into E1M1 and quits. `make x11-bench` times the desktop in one boot: the server's first frame 0.8 s, st 1.85 s, Doom 40 fps in X against 125 on fbdev, all inside the new budgets.

**Surprise:** the host census hung all night: dmenu's keys followed a one-second sleep, and with S04's locale data dmenu starts slower under strace, so the keys came before its keyboard grab and it waited forever. On Burrow the same kind of race bit `xfocus`, killed by a `BadWindow` when a dmenu closed while it looked. Nothing in the kernel needed changing for Doom in X.

**Learned:** a test step that can wait for input needs a time limit, and waiting for a window beats a sleep. A frame-rate budget is better as a share of a reference measured in the same boot than as an absolute number.

**Next:** W16-S06, `startx`, `make run-desktop` and the desktop guide.

## 2026-11-03 — W16-S04 dwm and dmenu

**Did:** dwm manages the desktop on Burrow: two st terminals tiled, focus moved with the keyboard, tags switched, dmenu starting `xhello`, Alt+Shift+q to quit, all in `make x11-smoke` with the bar and the layout checked on screen. The kernel learned `#!` scripts in `execve`; data disks may now set `PATH`; the X disk carries Xlib's locale database.

**Surprise:** nothing in dwm itself needed Burrow's help; the gaps were around it. dmenu dies without an input method, and Xlib has none without its locale files, the same cause as S03's missing st title. And dmenu_run is a shell script, which Burrow's `execve` had never been asked to run.

**Next:** W16-S05, Doom in a window.

## 2026-11-03 — W16-S03 st on a pseudo-terminal

**Did:** pseudo-terminals: a pair in `kernel/tty` over the existing line discipline, `/dev/ptmx` and `/dev/pts/N`, a controlling terminal per process, `SIGWINCH` on a new size. `ptytest` passes on Linux and on Burrow; st runs busybox `sh` under Xfbdev, a line typed through X runs in it, and its screen is checked.

**Surprise:** BUG-0019, an ioctl bug as old as W10: musl hands the request over as a sign-extended `int`, so every `_IOR` request missed its case; evdev had been rescued by a mask. And the test harness again: keys typed before st's window exists go to the root window and vanish, and st's title is never set without Xlib's locale data, so the new `xfocus` finds st by its class. The full suite added BUG-0020: a key release X never read reached the console's shell after the session; Linux drops a terminal's input when the keyboard mode changes, and now Burrow does too.

**Next:** W16-S04, dwm and dmenu.

Links: BUG-0019, BUG-0020

## 2026-11-03 — W16-S02 Xfbdev on Burrow

**Did:** TinyX's `Xfbdev` runs on Burrow from the X disk at `/opt/x11` and serves `xhello`: a window with rectangles, the core font and Xft text, a mouse click and a key, then the console comes back when the server is killed (`make x11-smoke`, now in `make test`). New in the kernel: interval timers and `SIGALRM`, `KDGKBENT` with a US keymap, `statfs`/`fstatfs`, `fadvise64`, `mremap`, and `link` answering `-EPERM`.

**Surprise:** the server itself asked for little; the trouble was all in the edges. The core font `fixed` could not open because the aliases named fonts our build never made, and the mouse showed BUG-0018: W14's `/dev/input/mice` answered PS/2 commands in a way no test that writes everything at once could catch, so TinyX's handshake first stalled and then lost packet alignment. Reading TinyX's `mouse.c` beside Linux's `mousedev.c` found both halves.

**Next:** W16-S03, st on a pseudo-terminal.

Links: BUG-0018

## 2026-11-03 — W16-S01 the X stack on Linux first

**Did:** `make x11` fetches 26 pinned sources and builds the X libraries (Xlib, xcb, Xft, fontconfig, FreeType, libXfont 1), the core fonts, TinyX's `Xfbdev`, dwm, st and dmenu, all static for musl: 17 MB for the whole desktop, against 82 MB for five Qt programs. On the host, against Xvfb and driven by xdotool, a new `xhello` draws with the core font and Xft and takes a key, st runs busybox `sh`, dmenu returns a chosen line, and dwm manages a window and quits. The census has 48 calls; Burrow lacks three (`fadvise64`, `fstatfs`, `mremap`), named for S02.

**Surprise:** that 18 autotools cross builds went through at the first attempt, given `PKG_CONFIG_LIBDIR`; TinyX needed only the xtrans m4 path and one header patch (`XTest.h` left the protocol headers years ago). The test harness taught two small things: `xdotool windowactivate` needs a window manager, and st's exit status when its shell ends is a race inside st, so the test checks what st did instead.

**Next:** W16-S02, `Xfbdev` on Burrow.

## 2026-11-03 — W15 done: Qt on the framebuffer (M15)

**Did:** the wave in six slices. Qt 6.12 built static for musl, with a census of its system calls on Linux (S01); QtCore on Burrow from a FAT disk at `/opt/qt`, which needed `waitid` and `FIONREAD` on pipes (S02, BUG-0016); Qt painting on `/dev/fb0` through linuxfb (S03) and Qt widgets driven by the keyboard and mouse through evdev (S04), both with no kernel change; budgets for start-up, repaint, memory and idling, which found disk reads five times too slow everywhere (S05, BUG-0017); and `qtpad`, an editor for `/home`, with the ATA driver's second channel so the home and Qt disks can be attached together (S06). The M15 demo is in `make qt-smoke`: qtpad adds a line to `/home/hello.c`, saves, quits, `tcc` builds the file, and a second boot finds the line.

**Surprise:** how much of it was already there. Qt asked for 37 distinct system calls and Burrow had 36; the pixels and the input needed no kernel change at all, because W11's fbdev and W14's evdev, mouse and terminal modes speak Linux closely enough. The work went into the test harness (NUL bytes in logs, QEMU's small mouse queue, widget coordinates) and into a disk path that had been slow since W8 without anyone timing it.

**Next:** E16 (an X server, dwm, GTK) or E12 (hardening); see BACKLOG.md.

## 2026-11-03 — W15-S06 qtpad and make run-qt

**Did:** the ATA driver's secondary channel (`hdc`, `hdd`) and mounting every data disk by its label; `qtpad`, a Qt editor (line numbers, C and Lua colouring, save through `QSaveFile`, find, save as); `make run-qt`; and `qtpad-smoke` in `make qt-smoke`: edit `/home/hello.c`, save, quit, build with `tcc`, reboot, still there, `fsck.fat` clean.

**Surprise:** writing the secondary channel's probe showed that its port wrapper had hidden S05's `rep insw` all along; with it the first Qt frame came in 1.8 s instead of 2.8 s, and BUG-0017's entry now says so. Five static Qt programs are 82 MB, which filled the 64 MiB Qt disk.

**Next:** see the wave entry above.

## 2026-11-03 — W15-S05 Qt fast enough

**Did:** `qtbench`, started through a small `stopwatch` that marks the `execve`, measures the time to the first full-screen frame, a full-screen repaint, the memory used and how often an idle Qt wakes; `make qt-bench` checks them against budgets. The first numbers were fine except one: 11.6 s to the first frame, almost all of it before `main`.

**Surprise:** BUG-0017, and where it was not. Reading the 15 MB program took 10.5 s; string port I/O (`rep insw` for a whole sector) changed nothing at all, and reading runs of FAT clusters at once saved only 0.4 s. The cost was per request: READ SECTORS gives one sector per data request and QEMU fetches each one separately. With READ MULTIPLE (16 sectors per request) the first frame arrives in 2.8 s, and every disk read in Burrow is about five times faster. Repaints take 11 ms, the program 6.5 MiB, and an idle Qt program never wakes.

**Next:** W15-S06, `qtpad` and `make run-qt`.

## 2026-11-03 — W15-S04 keyboard and mouse into Qt widgets

**Did:** `qtdemo`, a Qt widgets window (a menu bar, a line edit, an Add button, a list), driven by the PS/2 keyboard and mouse through Qt's own evdev handlers and Qt's drawn cursor. The smoke test types into the line edit, clicks Add, presses Enter for a second line, opens and closes the File menu, and quits with Ctrl+Q; serial markers and screen checks prove each step.

**Surprise:** the kernel needed nothing; the test needed three things. QEMU's PS/2 queue holds only a few packets, and motion that does not fit is kept until the next input event and merged into it, so a big move towards the corner swallowed the move back out (`sendkeys.py` now splits moves). Qt's central widget starts below the menu bar, so fixed widget positions are not screen positions (`qtdemo` prints where its widgets are). And a clicked button takes the keyboard focus, so the next typing went into the button.

**Next:** W15-S05, measuring and fixing Qt's speed on Burrow.

## 2026-11-03 — W15-S03 Qt draws on /dev/fb0

**Did:** `qtwindow` on Burrow through Qt's linuxfb platform: it opens `/dev/fb0`, reads the mode, maps it, paints three rectangles and a line of DejaVu Sans from FreeType, and the console returns when it quits, and when it aborts with the screen taken. `qt.screen` checks 14 pixels, one inside a glyph.

**Surprise:** that Burrow needed nothing: W11's fbdev and W14's terminal modes were enough, and the pixels matched the host's offscreen PNG exactly. The only failure was the harness's: linuxfb writes its console escape sequences with a trailing NUL byte, `grep` then called the serial log a binary file, and every marker went "missing". `smoke.sh` now reads logs with `grep -a`.

**Next:** W15-S04, keyboard and mouse into widgets.

## 2026-11-03 — W15-S02 QtCore on Burrow

**Did:** a Qt data disk: `build/qt-root` as FAT32 with label `QTDATA`, which the kernel mounts at `/opt/qt`, adding its `qt.env` to every program's environment. `qthello`, a 7.6 MB static-PIE Qt program, runs from that FAT mount: signals across a `QThread`, timers on the event loop (eventfd and ppoll), `QFile`, `QDir`, `QRandomGenerator`, the RTC's date, and a `QProcess` that forks and execs `/bin/echo` and reads its output. `make qt-smoke` checks it and joins `make test` (it skips without `make qt`). Burrow gained `waitid`, which QProcess reaps with.

**Surprise:** BUG-0016. Every check passed on the first boot except QProcess, which got "h" from a child that wrote a whole line: Qt sizes its pipe reads with `ioctl(FIONREAD)`, Burrow's pipes answered `ENOTTY`, and Qt then reads one byte. Nothing was logged, because `ioctl` is implemented; the census counts system calls, and an ioctl request is invisible to it.

**Next:** W15-S03, `qtwindow` on `/dev/fb0` through linuxfb.

## 2026-11-03 — W15-S01 Qt on Linux first

**Did:** `scripts/qt.sh` (`make qt`) fetches qtbase 6.12.0, its security diff and the DejaVu fonts (all sha256-pinned), builds Qt for the host (the tools a cross build runs) and then statically for Burrow with the musl toolchain the ports already use: Widgets, linuxfb and evdev, with FreeType, HarfBuzz, PCRE2 and libpng bundled and fontconfig, udev, libinput, D-Bus, OpenGL and ICU switched off. `user/qt` has `qthello` (QtCore: moc, a queued signal across a `QThread`, timers, `QFile`) and `qtwindow` (a `QRasterWindow` with rectangles and DejaVu text), both static-PIE; both run on Linux, `qtwindow` through the offscreen platform into a PNG. The census, like W6's for Go, ran both under strace.

**Surprise:** how little Qt asks for: 33 distinct system calls, and every one already had a handler, mostly thanks to W14 (`eventfd2`, `ppoll`, `getrandom`, `readlink`). The census cannot see one call: musl reads `clock_gettime` through the vDSO, which Burrow lacks, so it is listed by hand. Building our programs needed Qt's own `qt.toolchain.cmake`: with ours, `find_package` looked only inside the musl sysroot.

**Next:** W15-S02, `qthello` on Burrow from a FAT data disk at `/opt/qt`.

## 2026-11-03 — W14 done: desktop groundwork (M14)

**Did:** the wave in eight slices: 512 MiB images and physmap above 4 GiB with an out-of-memory kill (S01, with BUG-0014: every system call took 2 ms); a PS/2 mouse as `/dev/input/event1` and `/dev/input/mice` (S02); `select`, `getrandom` and the start-up calls (S03); a real-time clock that made every date real (S04); `mmap` of files (S05); Unix socket pairs (S06, with BUG-0015: pipes never raised `SIGPIPE`), then names, `connect`/`accept` and `SCM_RIGHTS` (S07); and the console's `KD*`/`VT_*` modes (S08). The M14 demo, `make desk-smoke`, runs the test programs and `paint`: it takes the screen with `KD_GRAPHICS` and `K_OFF`, gets its colours from a forked palette process over `/tmp/paint.sock`, paints a stroke the smoke test drags with the mouse, and gives the screen back; a second `paint` crashes with the screen taken and the kernel gives it back by itself. Four test programs (`startup`, `socktest`, `socknames`, and `mmaptest` in part) run on the host's Linux before Burrow, so their checks are Linux's answers, not mine.

**Surprise:** in S08, nothing: `desk-smoke` passed on its first run, pixels included. Across the wave the surprises were the two bugs and how often matching Linux exactly meant an answer I would not have guessed (`EOPNOTSUPP` for `socketpair(AF_INET)`, `SOCK_RAW` as `SOCK_DGRAM`, `EACCES` before `ECONNREFUSED`). Left for later: named datagram sockets (E14.F08), an absolute pointer so QEMU needs no grab, and a garbage collector for descriptors sent around in circles (Linux has one; Burrow accepts the leak).

**Next:** W15, Qt on `/dev/fb0` (`docs/04-plan/waves/WAVE-15-qt.md`); it needs downloads (qtbase, DejaVu fonts) and `ninja-build` on the host.

## 2026-11-03 — W14-S08 graphics programs take the screen

**Did:** `kernel/vt` (the keyboard, display and VT modes, each undone when its process exits), the `KD*`/`VT_*` ioctls on the terminal and `/dev/tty0`/`tty1`, scancodes routed by the keyboard mode, `KD_GRAPHICS` standing the console aside like `/dev/fb0`, and the colour-map and blank ioctls on `/dev/fb0`. `paint` and `make desk-smoke` are the wave's demo.

**Surprise:** none; the one change of plan was making `paint`'s colours really arrive over a Unix socket, as the roadmap promised, rather than from a table.

**Next:** W15.

## 2026-11-03 — W14-S07 named sockets and descriptor passing

**Did:** `socket`, `bind`, `listen`, `connect`, `accept`/`accept4`, `getsockname`, `getpeername` for Unix stream and seqpacket sockets, over path names (a socket node in `/tmp`, through a new `vfs.MakeSocket`) and abstract names (a table in the kernel), with autobind, `SO_PEERCRED`, `SO_PASSCRED` and `SO_ACCEPTCONN`. `sendmsg` and `recvmsg` carry `SCM_RIGHTS` (new descriptors for the same open files, `MSG_CTRUNC` when the buffer is short) and `SCM_CREDENTIALS`. `socknames` runs a forked client and server over both kinds of name and passes a pipe end; its 23 checks pass on the host's Linux and on Burrow.

**Surprise:** on the first Burrow boot only `credentials` failed: a plain `write` on a socket queued its bytes with sender pid 0, because the file layer's `WriteCancel` does not know who is writing. `Thread.write` now hands sockets the caller's pid. On Linux the same program first failed `path-file`: connecting to `/etc/hostname` as a normal user is `EACCES` (Linux checks write permission before the socket type), so the check uses a file of its own. Named datagram sockets were left out (`-EOPNOTSUPP`, backlog E14.F08).

**Next:** W14-S08, graphics programs take the screen (`KD*`/`VT_*`).

## 2026-11-03 — W14-S06 Unix socket pairs

**Did:** `socketpair(AF_UNIX)` for stream, datagram and seqpacket sockets, with `send`/`recv`, `sendmsg`/`recvmsg`, `shutdown`, the `MSG_` flags, `SO_TYPE`/`SO_ERROR`/the buffer sizes, `FIONREAD` and `S_IFSOCK`. Each end is a `Canceller` and a `Poller`, the same shape as a pipe end, so read/write, non-blocking mode, `EINTR`, poll, select and epoll worked without a line changed in them. `socktest` makes 29 checks; `make ports-smoke` runs it on the host's Linux and then on Burrow, and it passed on Burrow's first boot.

**Surprise:** pipes had never raised `SIGPIPE` (BUG-0015): a writer with no reader got `EPIPE` and carried on. `Thread.write` now sends the signal, for pipes and sockets alike. Copying Linux exactly also meant two answers I would not have guessed: `socketpair(AF_INET)` is `EOPNOTSUPP`, and `AF_UNIX` quietly turns `SOCK_RAW` into `SOCK_DGRAM`.

**Next:** W14-S07, socket names, `listen`/`accept`/`connect`, and `SCM_RIGHTS`.

## 2026-11-03 — W14-S05 mmap of files

**Did:** `mmap` maps regular files privately: an area remembers its file and the offset at its start, and a page fills from the file when it is first touched (a fault, or the kernel copying in or out), with zeros past the end of the file. Splits from `munmap`, `mprotect` and `MAP_FIXED` keep the offsets right; `MADV_DONTNEED` lets the file show through again; fork copies the pages like any private memory. Read-only `MAP_SHARED` is the same thing; writable `MAP_SHARED` is `-ENODEV`, since nothing writes pages back. `mmaptest` maps a file from each file system (memfs, tarfs, FAT) and passed on the first boot.

**Surprise:** none worth a BUG. The one design question, how a mapping keeps its file after `close`, had a short answer: no Burrow file system's `Close` does anything, so the area just keeps the `io.ReaderAt`. That is written down in `area.go` for the day one does.

**Next:** W14-S06, Unix sockets with `socketpair`.

## 2026-11-03 — W14-S04 a real-time clock

**Did:** `drivers/rtc` reads the CMOS clock at boot and hands it to the nucleus (`nu_set_realtime`), which from then on answers the realtime clocks with wall time. Putting the clock in the nucleus rather than in Go's `proc` made the Go runtime's own `time.Now` real too, so memfs, `/tmp` and FAT got real dates without a line changed in them. User programs gained `clock_getres`, `gettimeofday`, `time`, `FUTEX_CLOCK_REALTIME` deadlines, and an `-EPERM` for anyone setting the clock. The busybox and dev smoke tests boot with a fixed RTC (2030-01-02 03:04:05), so `date`, `ls -l` and the FAT dates the host reads with `mdir` can all be checked.

**Surprise:** busybox's `ls -l` printed no date column at all: `FEATURE_LS_TIMESTAMPS` was off in `user/busybox.config`. Two markers on one output line cannot both match, since `smoke.sh` moves on a line after each match; the date check is one marker.

**Next:** W14-S05, `mmap` of files.

## 2026-11-03 — W14-S03 select and the small start-up calls

**Did:** `select` and `pselect6` over the same wait loop as `poll`; `getrandom`, `/dev/random` and `/dev/urandom` from a new `kernel/random` (ChaCha8, seeded at boot from RDRAND, or from the TSC when the CPU has none: not for cryptography); `statx`; `readlink`/`readlinkat` (nothing is a link); `sysinfo` with real RAM figures from a new nucleus call, `nu_mem_info`; `umask`; `getrusage`; `sched_getparam`, `sched_getscheduler`, `sched_setaffinity`; `membarrier`'s query. `user/startup` checks all of them, and `make ports-smoke` runs it on the host's Linux before it boots Burrow, so a check that only Burrow passes cannot get in.

**Surprise:** `pipe2` had honoured `O_NONBLOCK` since W11, though POSIX_COVERAGE.md still said it did not. musl's `sched_getscheduler` and `sched_getparam` return `ENOSYS` without making a system call, so `startup` makes them with `syscall()`. Neither was a bug worth a number.

**Next:** W14-S04, a real-time clock.

## 2026-11-03 — W14-S02 a PS/2 mouse

**Did:** the 8042's second port: the mouse comes up with the IntelliMouse handshake (a wheel, 4-byte packets) on IRQ 12, and its packets become `/dev/input/event1` (Linux input events) and `/dev/input/mice` (mousedev's PS/2 stream). Both event devices answer `EVIOCGBIT`, so a program can tell the keyboard from the mouse the way Qt and X servers do. `mousetest` draws a cursor that follows QEMU's `mouse_move`, and the devices smoke test finds it on screen at the right spot.

**Surprise:** none worth a BUG: every piece worked on its first QEMU boot, after the host tests (a fake IntelliMouse on the fake 8042) had caught the sign conventions. PS/2 y grows upward, Linux's `REL_Y` grows downward, and the wheel byte is negative for up: three places for a sign to go wrong, each pinned by a test.

**Next:** W14-S03, `select` and the small calls start-up code makes.

## 2026-11-03 — W14-S01 more memory, and BUG-0014

**Did:** Go images boot with 512 MiB (`GO_MEM`); `make mem-smoke` touches 1.5 GiB on a 2 GiB guest. The physmap no longer maps the PCI hole as RAM on guests over 3 GiB, and a process that runs out of memory is killed (`SIGKILL`, logged) instead of panicking the nucleus, which now keeps 32 MiB for the kernel.

**Surprise:** the first `memtest` needed 8 s for 16 MiB. Not memory at all: every system call took 2 ms (BUG-0014). The dispatcher blocks in the nucleus holding Go's only P, so each handler waited for sysmon, which sleeps in 1 ms ticks. One `runtime.Gosched()` made calls 24 times faster (84 us). It had been there since W9; Doom made too few calls to notice.

**Learned:** with GOMAXPROCS 1, every blocking syscall is a scheduling decision. A latency test (`syslat`) belongs next to the throughput ones.

**Next:** W14-S02, the PS/2 mouse.

## 2026-11-03 — Waves 14 and 15 planned: desktop groundwork, then Qt

**Did:** looked at what TinyX `Xfbdev`, dwm, GTK and Qt need from the kernel, and planned [W14](../04-plan/waves/WAVE-14-desktop-groundwork.md) and [W15](../04-plan/waves/WAVE-15-qt.md).

**Found:**
- Missing for any of them: Unix sockets (none exist), a mouse (the PS/2 driver drops its bytes), `select`, `mmap` of files, more than 128 MiB, `/dev/urandom` and `getrandom`, a wall clock, `pipe2` with `O_NONBLOCK`, and the `KD*`/`VT_*` calls graphics programs make to take the screen. That is W14.
- Qt does not need X: its `linuxfb` platform draws on `/dev/fb0` and reads evdev itself, so a static qtbase is the shortest way to real widgets. That is W15.
- TinyX (tinycorelinux's kdrive fork; 1.2.0 is its last release with working input) has no XKB and no XInput, which is fine for dwm and st but not for GTK3, whose X backend requires XInput 2. GTK needs the kdrive `Xfbdev` of the 1.20 server branch (removed upstream after it), about 15 libraries, and realistically dynamic linking and copy-on-write fork. Those are E16 in the backlog.

**Next:** W14-S01, more memory.

---

## 2026-11-03 — Wave 13 complete: a workbench (M13)

**Did:** W13-S01..S06. Burrow is a small development machine: `make run-dev` boots busybox, `vi`, kilo, Lua and TinyCC with a home disk that survives a power-off.

```text
burrow> run /bin/busybox sh
# cd /home
# kilo hello.c          (syntax colours on the screen console; Ctrl-S: 469 bytes written on disk)
# tcc -static -o hello hello.c; ./hello 10
fib(10) = 55, computed on Burrow
# exit
burrow> poweroff
   ... boot again on the same disk ...
# cat notes.txt; ./hello 12
saved on the first boot
fib(12) = 144, computed on Burrow
```

- **Editors:** busybox `vi` (a config change and `ftruncate`), and kilo (antirez, BSD-2-Clause) after the TTY learned `VMIN`/`VTIME`.
- **The screen console became a terminal:** a cell grid and a VT100/ANSI subset (`gfx/vt.go`: positioning, erase, insert/delete line, scrolling regions, colours, reverse, the alternate screen, an underline cursor).
- **Writing goes to the disk:** `block.Writer` with ATA `WRITE SECTORS` and `FLUSH CACHE`; writable FAT32 (`fs/fat/write.go`, `dirwrite.go`, `rename.go`) with data-then-entry-then-FAT ordering; rename, fsync and the metadata calls; a FAT volume labelled `BURROWHOME` mounts at `/home`.

**Numbers:** `fsck.fat` accepts what the kernel writes, on Linux-made (4 KiB clusters) and Burrow-made (512 B) images; the two-boot workbench test passes with `fsck.fat` after it; the disk-write boot is checked byte for byte on the host.

**Surprises:**
- Doom's smoke test had raced Doom's screen melt since W11; the two "unexplained" failures then were this. `waitpixel` waits for a screen condition instead of a time (BUG-0013).
- kilo tells a lone Esc from an arrow key with `VMIN=0 VTIME=1`: a read that times out. A terminal that ignores `VTIME` makes Esc wait for the next key.
- vi exits without a newline, so its last status line and the next prompt share a serial line; smoke markers are per line.
- Twice I committed in parallel with the checks and the checks failed (an unrelated Doom race, then my own interop step that could not rerun). Committing only after the suite reports is the rule again.

**Learned:** The pieces for "a computer you can work on" were mostly there; what was missing were contracts at the edges: a terminal that is a terminal (escape codes, `VMIN`/`VTIME`), and a disk that takes writes in an order a crash cannot hurt.

**Next:** BACKLOG E12 (SMP, NX everywhere, UEFI, virtio, networking, real hardware); smaller: `make run-dev` with more than one home, copy-on-write fork, a page cache.

**Links:** BUG-0013, WORKBENCH.md, PORTING.md

## 2026-11-03 — Wave 12 complete: ports (M12)

**Did:** W12-S04..S07 on top of S01-S03's threads, epoll and Go. Downloaded, pinned and built by `make ports`, run in `make ports-dl-smoke`:

```text
burrow> run /bin/lua
Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio
> print(_VERSION .. ' says ' .. 6*7)
Lua 5.4 says 42
burrow> run /bin/cxxtest
cxxtest: exception caught: "thrown 5 frames down", 0 objects left
cxxtest: 4 std::threads summed 1..4000: 8002000
cxxtest: ok
burrow> sh
$ echo 'int main(void) { puts("typed, compiled and run on Burrow"); return 7; }' >> /tmp/t.c
$ tcc -static -o /tmp/t /tmp/t.c; /tmp/t
typed, compiled and run on Burrow
$ echo status $?
status 7
```

Lua 5.4.9, C++ through musl.cc's GCC 11 toolchain (static libstdc++), and TinyCC with a musl sysroot in `/usr` needed **no kernel change at all**: every call they make was already there. `docs/06-guides/PORTING.md` is the recipe and the record of what each port needed.

**Surprises:**
- TinyCC 0.9.27's output crashed on Burrow at a garbage address. The same binary crashed at the same address on Linux: the 2017 release mislinks objects from a 2021 GCC (`R_X86_64_PLT32` calls). Running the binary on Linux first took one command and settled whose bug it was. A development snapshot of TinyCC works.
- `tcc -run` cannot work in a static `tcc` (on Linux either): the program's copy of libc is never initialised.
- Our own shell expands `$?` when it reads a line, so `prog; echo $?` shows the status from before the line. The test asks on the next line; the shell keeps its simplicity.

**Learned:** By the last wave, porting was building, not kernel work: four ports in a row needed nothing new. The Linux ABI decision (ADR-0006) and "implement the contract" paid for everything after W10.

**Next:** all twelve waves are done. What is left is BACKLOG E12 (hardening: SMP, SMEP/SMAP/NX, UEFI, virtio, networking, real hardware), plus debts noted along the way: copy-on-write fork and a page cache for writable files.

**Links:** ADR-0006, PORTING.md

## 2026-11-03 — W12-S01..S03: threads, epoll, a Go user program

**Did:** processes have threads, and a stock Go program runs as a Burrow user process:

```text
burrow> run /bin/threads
threads: counter 80000 (want 80000)
threads: consumer summed 1275 (want 1275)
threads: SIGUSR1 handled by worker 7 (want 7)
threads: ok
burrow> run /bin/gohello
gohello: go1.27.3 on linux/amd64, pid 10
gohello: 8 goroutines squared 1..100: 338350 (want 338350)
gohello: 50 goroutines counted 50000 (want 50000)
gohello: timers: slept and ticked for 76ms
gohello: GC: 9 cycles, 25 MiB allocated in all
gohello: ok
```

All policy, no nucleus change: the nucleus already ran many ring-3 threads per address space. `kernel/proc` gained a `Thread` (TID, signal mask and pending set, EINTR channel, TLS, sigaltstack, `clear_child_tid`), thread-shaped `clone`, `exit` vs `exit_group`, futexes as goroutines on channels, per-thread and process-directed signals with `SA_ONSTACK`, `epoll` and `eventfd` over the `Poller` interface from W10, `mprotect`, `madvise`, rlimits, and demand-zero `mmap`/`brk`.

**Surprises:**
- The Go runtime's first act failed: "failed to reserve page summary memory". It reserves hundreds of MiB it never touches, and Burrow backed every mmapped page at once. The fix is the user-space twin of BUG-0012: areas filled on first touch, through the resumable faults W10 built for copy-on-write.
- musl's `pthread_create` maps a thread stack `PROT_NONE` and opens it with `mprotect`, which did not exist.
- Making every handler take a thread would have touched 70 functions. A second table for the 25 calls that need the caller kept the change honest and small.
- A thread's request queued just before `exit_group` showed up as "request from unknown thread". Dropping it is right; logging an error was not.

**Learned:** The Go runtime is the best conformance test Burrow has: one program exercises threads, futexes, tgkill, alternate signal stacks, epoll, eventfd and lazy memory, and it fails loudly and precisely when any of them is wrong.

**Next:** W12-S04..S07: Lua, C++ with exceptions and `std::thread`, TinyCC on Burrow (each needs a download), and the porting guide.

**Links:** BUG-0009, BUG-0012, ADR-0006

## 2026-11-03 — Wave 11 complete: DOOM (M11)

**Did:** W11-S01..S06. An unmodified static musl build of doomgeneric runs on Burrow and plays Freedoom: Phase 1:

```text
burrow> run /bin/doom -iwad /mnt/freedoom1.wad
 adding /mnt/freedoom1.wad
                           Freedoom: Phase 1
R_Init: Init DOOM refresh daemon - .......................................
I_InitGraphics: framebuffer: x_res: 640, y_res: 400, x_virtual: 640, y_virtual: 400, bpp: 32
I_InitGraphics: Auto-scaling factor: 2
(title screen, New Game, E1M1, Quit Game)
burrow> run /bin/doom -iwad /mnt/freedoom1.wad -timedemo demo1
timed 7117 gametics in 2484 realtics (100.279793 fps)
```

Devices (Go policy, nothing new in the nucleus): `/dev/fb0` (`kernel/fbdev`: the fbdev ioctls, `mmap(MAP_SHARED)` of the framebuffer, the console stepping aside while it is open) and `/dev/input/event0` (`kernel/evdev`: PS/2 scancodes as Linux input events, a queue per open, the keyboard grabbed while open). In `kernel/proc`: `Ioctler`, `Mappable` and `Poller` looked up on a file's device, device pages that are never freed and are shared by fork, real `O_NONBLOCK`, and `readv`. Doom: `make doom` fetches doomgeneric (pinned commit) and Freedoom 0.13.0 (sha256 from its signed checksum file), builds the engine with our backend (`user/doom/doomgeneric_burrow.c`, Linux interfaces only) and puts the 28.8 MB WAD on a FAT32 disk.

**Numbers:** 100-104 fps in `timedemo demo1` under QEMU TCG (Doom's game runs at 35 tics/s), with every frame copied by the backend and every syscall going through the Go dispatcher; RISKS R-07 retired. The Go kernel needed one new syscall for Doom (`readv`).

**Surprises:**
- Doom ran on its second boot. The first failed at `W_Init` because musl's `fread` uses `readv`; nothing else was missing, because W9-W10 had already implemented the Linux behaviour programs rely on.
- `/mnt` is a Windows-backed checkout in WSL: copying `/usr/include/linux` fails on headers whose names differ only in case (`xt_CONNMARK.h`, `xt_connmark.h`). `build/uapi` links to the directories instead.
- The console showed "killed by signal 127" for Doom's `exit(255)`: a status above 128 is ambiguous, so `run` asks the process how it ended.
- `open` stats the path first, which opens and closes the device once: the console repainted itself in the middle of Doom's start-up until taking the screen also cleared it.

**Learned:** Copying Linux's device interfaces paid for itself. The backend written against Linux headers as a planning snippet ran with no code changes; the work was in making each device behave the way the headers promise, and testing that on the host.

**Next:** W12, ports: Lua, C++, a Go user program.

**Links:** ADR-0006, BUG-0004, PIT-27, R-07

## 2026-11-03 — W10-S08 busybox

**Did:** `make busybox` fetches busybox 1.36.1 (the newest release busybox.net marks stable) once, checks the pinned sha256 and builds a 320 KiB static musl binary from `user/busybox.config`: ash with line editing and job control, about 60 applets, run without links in `/bin` (`FEATURE_SH_STANDALONE`, exec path `/bin/busybox`). `make busybox-smoke` boots `go-busybox.img` and types a session: `$((6*7))`, `ls / | wc -l`, `seq 5 | sort -r | head -n 2`, `cd /etc && pwd && cat motd | grep -c .`, a `for` loop, `^C` on a foreground `sleep` (status 130), `exit`. It skips when no busybox build is present, so `make test` and CI work without the download.

**Surprise:** it nearly worked first time. The first boot logged two unknown calls: `prctl` (the name) and `poll`, which ash's line editor calls before every key. Our console forwards keys only while a program reads, so a program that polls the terminal has to count as a reader too, or it would wait forever. Writing the `poll` test also showed that we restarted every EINTR under `SA_RESTART`; Linux never restarts `poll`, `pause`, `nanosleep` or `rt_sigsuspend`.

**Learned:** A smoke wait that matches the echo of the command line is no wait at all: print something the typed text does not contain (`echo slee''ping`).

**Links:** E09.F05

## 2026-11-03 — Wave 10 complete: a Unix (M10)

**Did:** W10-S01..S07. The console starts a shell, and the shell behaves like a Unix shell:

```text
burrow> sh
$ ls / | wc -l
5
$ echo hi > /tmp/x; cat /tmp/x
hi
$ cd /etc; pwd; ls
/etc
hostname
motd
$ spin
spin: spinning until ^C
^C
$ echo $?
130
$ exit
burrow> ps
  PID  PPID  PGID STATE    COMMAND
    1     0     1 kernel   init
```

Nucleus (mechanism): user syscalls save a whole `trap_frame` and return with IRETQ. Go reads and writes a stopped thread's registers (`nu_uthread_regs`, sanitized), starts a thread from a register image (fork), moves a thread to a new address space (execve), and stops a busy thread at its next return to ring 3 (`nu_uthread_interrupt`). Answered faults and interrupt stops resume the thread. Go (policy): a process tree with zombies, `wait4` and init at PID 1; descriptors (dup, pipes, cloexec, fcntl), a cwd and the `*at` calls, writable `/tmp`; signals (handlers, masks, Linux `rt_sigframe`, `SA_RESTART`, `EINTR`, `SIGCHLD`, faults as signals); `kernel/tty` (canonical and raw modes, termios, `^C`/`^\` to the foreground group, setpgid/setsid). Userland: `user/sh.c` (pipelines, redirects, `;`, `$?`, cd/pwd/exit, one process group per job) and `ls cat echo wc kill sleep spin`.

**Numbers:** 66 Linux calls in `POSIX_COVERAGE.md`, 45 of them new; 11 ring-3 ktests (4 new); go-smoke types the whole session above in about 18 s and passed 6/6 repeats (the `user` ktests 8/8); `kernel/proc` and `kernel/tty` pass under `-race -count=3`.

**Surprises:**
- Keeping registers in the nucleus was the right line: fork, execve and signal delivery are each a read-modify-write of one 672-byte image, and the nucleus only checks what Go writes (user RIP/RSP, RFLAGS bits, MXCSR).
- A stale reply was the hardest bug: an interrupt stop's answer must not become RAX, or a thread stopped mid-loop resumes with a syscall result in a register it was using. Only a syscall's answer sets RAX now.
- `kill(-1)` meant "the group of pid 1" to our first code and "every process" to POSIX; `KillGroup` made the group case explicit.
- The console is a Go program, not a process, so it cannot just `tcsetpgrp`. It gives the terminal's foreground group to the shell, forwards signal keys at once and other keys only while a reader waits, and puts leftovers back (`Console.Unread`).
- Keys-file waits that searched the whole log matched an earlier `spin: spinning`; each wait now starts after the previous match.

**Learned:** A request queue plus "give Go the registers" is enough mechanism for all of Unix process semantics; nothing in W10 needed the nucleus to know what a process, file or signal is. Write the fake nucleus with the same resume rules as the real one, or the host tests pass on semantics the kernel does not have.

**Next:** W10-S08 busybox (needs a go-ahead to download its source), then W11: `/dev/fb0` mmap, raw keyboard, Doom.

**Links:** ADR-0004, ADR-0006, PIT-24, BUG-0012

## 2026-11-02 — Wave 9 complete: the first process (M9)

**Did:** W9-S01..S06 and BUG-0012. Static Linux programs run in ring 3 and the Go kernel serves their system calls:

```text
burrow> run /bin/hello
hello from ring 3
burrow> run /bin/crash
about to dereference NULL
[proc] WARN: pid 2 (crash) killed: page fault at 0x0 (rip 0x401018)
run: /bin/crash: killed (status 139)
burrow> run /bin/musl-hello one two
hello from musl in ring 3 (pid 4, 3 args: /bin/musl-hello one two)
malloc works
hostname from the initrd: burrow
```

Nucleus (mechanism): user address spaces (`uspace.c`, a PML4 per process sharing the kernel half), ring-3 threads and a request queue (`uthread.c`), the gate's user path (CR3 classification, kernel stack, SYSRETQ, PIT-24 as a fault), ring-3 exceptions as fault requests, kill that also stops a thread preempted in ring 3. Go (policy): `kernel/proc` with page-level memory over frames it owns, `debug/elf` loading, the Linux entry stack, a dispatcher that handles each request in its own goroutine, 25 Linux syscalls (`POSIX_COVERAGE.md`), faults mapped to the status a shell would show.

**Numbers:** 7 ring-3 ktests on hand-assembled machine code; the `proc` package tested against a fake nucleus under the race detector; GC stress footprint now tracks the runtime's own numbers (47-64 MiB "from the OS") instead of all of RAM.

**Surprises:**
- ADR-0004's caller test (return RIP in Go text) is not sound once processes have their own page tables: a process could map code there. CR3 is: Go never runs on a process's CR3.
- The IRETQ fallback for a non-canonical return RIP (PIT-24) faults in ring 0 just like SYSRET would; turning it into a fault request before returning is simpler and safe.
- BUG-0012 had nothing to do with processes: since W6 the Go kernel's memory was backed eagerly and `MADV_DONTNEED` never freed a frame. Go maps sparse read-write metadata and counts on Linux's demand paging; the GC stress used all 123 MiB while Go counted 47. A software PTE bit for "zero-fill on demand" fixed both, and the same marker serves lazy commit and discard.
- musl-hello needed nothing new: every call it made was already in the table.

**Learned:** Mechanism in C, policy in Go held up: the nucleus never learned what a file or a process is, and every Go piece runs on the host against a fake. And when the kernel hosts a runtime, implement the platform's *contracts* (demand paging, zero-fill), not just its calls.

**Next:** W10: fork (copy-on-write), execve, wait4, pipes and dup, signals with the TTY (`^C`), busybox `sh`.

**Links:** ADR-0004 (amended), ADR-0006, PIT-05, PIT-24, BUG-0012

## 2026-11-02 — Wave 8 complete: files and pixels (M8)

**Did:** W8-S01..S07. The Go kernel has a file tree and a screen:

```text
[initrd] INFO: tarfs: 2 files, 2 directories, 223 bytes
[ata] INFO: hda: "QEMU HARDDISK", 8192 sectors (4096 KiB)
[bga] INFO: 1024x768x32 linear framebuffer at 0xfd000000 (pitch 4096)
[block] INFO: hda sector 1: boot manifest "BRWMNFST" found
[fat] INFO: hdb: FAT32 volume "BURROWDATA" mounted at /mnt
burrow> cat /etc/motd
   Welcome to Burrow.
```

Nucleus: `nu_bootinfo` and a new `nu_mmio_map` (ABI 0x1005). Go: `bootinfo` parses the module table; the VFS is a mount table over `io/fs` with `/` = tarfs over the initrd (zero copy), `/tmp` = memfs, `/dev` = devfs, `/mnt` = FAT32 on the second IDE disk. The block layer has one conformance test that the RAM disk and the Go ATA driver both pass; the ATA driver reads the same manifest sector the loader read. `bga` sets 1024x768x32 and maps BAR0; `gfx` draws a gradient, a hand-drawn 5x8 font and a scrolling text console that mirrors the serial console. `make go-smoke` now also checks pixels of QEMU `screendump`s.

**Numbers:** every file system (memfs, tarfs, the VFS with nested and shadowing mounts, FAT32 with long Unicode names) passes `testing/fstest.TestFS`; FAT32 images are 34 MiB (one 512-byte sector per cluster needs 65525 clusters); the screen check is 8 pixels.

**Surprises:**
- Building the VFS on `io/fs` paid off at once: `fstest.TestFS` found nothing to fix, because it tests what we would have forgotten (ReadDir in every chunk size, Stat names of mount roots).
- `/dev/console` first printed only on serial: it was bound to the serial writer before the screen existed. One console output that the screen joins later fixed it.
- `bga` starts before `pci` (name order), so PCI enumeration is a cached `pci.Scan` that any driver may call first.
- Make cannot depend on a file whose name has a space; heredocs in this environment halve backslashes (three times this wave: always write such files with the editor).
- A Python bytecode cache slipped into a commit when `ppm2png.py` imported `checkscreen`: `__pycache__/` is ignored now.

**Learned:** Standard interfaces are test suites for free (`io/fs` + `fstest`, `io.ReaderAt`). And a screenshot is a fine assertion: pick pixels whose colour the layout guarantees.

**Next:** W9: the first process: address spaces, a user ELF loader, ring 3, the syscall ring, and `/bin/hello` from the initrd.

**Links:** PIT-27, ADR-0005; NUCLEUS_ABI 0x1002, 0x1005

## 2026-11-02 — Wave 7 complete: Go drives hardware (M7)

**Did:** W7-S01..S07. Interrupts reach Go as thread wake-ups (ADR-0005), and the first drivers are plain Go:

```text
[go-selftest] irq ok (10 pit one-shots on line 0 in 96.3ms, 48 sleeps elsewhere meanwhile)
[pci] INFO: 00:01.1 8086:7010 ide controller (class 01.01.80, irq 0)
[ps2] INFO: keyboard ready on irq 1 (scancode set 1 via translation)
[driver] INFO: started: [pci ps2 serial]
burrow> echo hello from the keyboard
hello from the keyboard
```

Nucleus: `irq.c` (8259 in virtual-wire mode, one waiter per line, pending flag, spurious IRQ 7/15) behind `nu_irq_wait`/`nu_irq_ack`, with ktests driven by PIT channel 0 one-shots. Go: `amd64.IRQ` + `driver.Serve`, a driver registry (`init()` registration, name order), PCI enumeration, the 8042 + a set 1 decoder, COM1 receive interrupts, and a console line editor with `help echo lspci uptime mem poweroff`. `make go-smoke` now *types*: QEMU's monitor `sendkey` feeds the PS/2 keyboard, including a backspace. `hostsim` runs the same drivers and console on a fake 8042, 16550 and IRQ lines under `go test -race`. The panic path: a `kargs` boot module becomes argv, REG-0006 checks a Go panic prints every goroutine and fails the run, REG-0007 checks that a nil write in Go is reported as such with the `go tool addr2line` command (PIT-07).

**Numbers:** first IRQ wake-up 10.96 ms for a 10 ms one-shot (the extra ~1 ms is the idle thread waiting for the next tick); 10 one-shots in 96 ms with another goroutine still running; PCI scan of 8192 slots unnoticeable in boot time; 3 goroutines at the console (main, keyboard, serial).

**Surprises:**
- The Go IRQ path worked the first time because `syscall.Syscall` already does the right thing: the runtime treats a thread parked in `nu_irq_wait` like one in `read(2)` and moves its P elsewhere.
- The 8259 latches edges while a line is masked, so the first wait after boot returns at once for the BIOS's 18.2 Hz PIT ticks. Tests either drain it (C) or tolerate one short round (Go).
- QEMU cannot create a Unix socket on WSL's `/mnt/c` (DrvFs): the smoke monitor socket lives in `/tmp`.
- `go vet` rejects a `ReadByte() (byte, bool)` method: names like `ReadByte` promise the `io.ByteReader` signature.
- hostsim's first piped demo interleaved serial and keyboard bytes: two input devices typing at once really do interleave; the simulator now waits for each line's prompt.

**Learned:** Keep the ISR boring (mask, EOI, wake) and the driver ordinary Go: every test above except the QEMU ones runs on the host, and the QEMU ones only confirm the wiring.

**Next:** W8: initrd + VFS, devfs, the BGA framebuffer (a PCI BAR from `pci.Devices()`), and the ATA driver in Go.

**Links:** ADR-0005, PIT-07, PIT-28, PIT-29, BUG-0010, REG-0006, REG-0007

## 2026-11-02 — Wave 6 complete: Go says hello from ring 0 (M6)

**Did:** W6-S01..S12. The stock Go 1.27.3 runtime, built as an ordinary static `GOOS=linux` binary with no changes to the toolchain or the runtime, now runs in ring 0 on the C nucleus:

```text
[kernel] INFO: hello from Go (Burrow kernel)
BURROW:GO:OK goroutine says 42
[go-selftest] sleep ok (10 x 100ms, longest 102.63ms)
[go-selftest] goroutine_ping_pong ok (100000 round trips in 444ms)
[go-selftest] gc_stress ok (1280 MiB allocated, 68 GC cycles, peak heap 55 MiB)
BURROW:GO:SELFTEST:OK
```

The path, one slice at a time: a census on the host (23 syscalls in 1.27, `eventfd2` and `prlimit64` new since 1.22); the kernel ELF as a boot module; a SYSCALL gate that classifies ring-0 callers by RIP and returns with IRETQ; a table-driven shim with "log once" for unknown numbers; `execve`-style start-up (segments, 1 MiB stack, argc/argv/envp/auxv, a trap frame entered with IRETQ); then one boot per missing syscall: `arch_prctl` -> `mmap` -> `clone` -> `futex` -> hello. `eventfd2` + `epoll` made timers work, and the self-tests check the language runtime, goroutines, locks and the GC under 10x the machine's RAM. `make census` catches a Go upgrade that needs a new syscall before it reaches the nucleus.

**Numbers:** 30 syscalls in the shim plus 2 nucleus-private calls; Go kernel 1.5 MiB; `make go-smoke` about 7 s; go.img boot to `BURROW:GO:OK` in about 2 s, most of it reading the ELF over ATA PIO.

**Surprises:**
- Each step was visible: the runtime prints its own stack traces through `write(2)` from the moment `write` works, so every missing piece named itself (`fatal error: runtime: cannot allocate memory` at `mallocinit`, `failed to create new OS thread (errno=38)` at `newm`).
- Go 1.27 places its heap at a random hint (`0x19f9...`), not `0xc000000000`: honouring free hints was enough.
- BUG-0009: Go 1.27 does not clear scavenged spans because Linux's `MADV_DONTNEED` zero-fills. A "harmless" no-op `madvise` turned into a 1-in-8 heap corruption that only the GC stress could show. Finding it took a frame-allocator bitmap (to rule out physical aliasing), memory peeks in the trap report (to see the stale bytes), and reading `mheap.go`.
- After `select {}` with nothing else alive, the runtime correctly reported "all goroutines are asleep - deadlock!" and called `exit_group`: the kernel now idles in `time.Sleep`.

**Learned:** Implement the contract, not the name: `madvise`, `MAP_FIXED` (zeroes) and futex timeouts of 0 ("do not wait") all have semantics that a runtime builds on. Reading the consumer's source is part of implementing a syscall.

**Next:** W7: Go drivers on the nucleus: `nu_irq_wait/ack`, PS/2 keyboard, a console, and a page-fault report the Go side can understand (PIT-07). Consider a lazy-commit #PF handler so the scavenger can really return memory.

**Links:** BUG-0008, BUG-0009, ADR-0003, ADR-0004, PIT-01, PIT-02, PIT-04, PIT-05, PIT-06, PIT-09

## 2026-11-02 — Wave 5 complete: nucleus core (M5)

**Did:** W5-S01..S12. `common/` for code shared by loader and nucleus. Own GDT/TSS (selectors ordered for SYSRET, three IST stacks); IDT with 256 generated stubs, a trap frame that is moved from IST1 onto the current thread's kernel stack, register dumps for unhandled faults and a `.fixup` table for faults that are allowed. `ktest`: the loader passes extra payloads as boot modules, the nucleus runs the named tests, `make ktest` boots one image per suite (`trap`, `mm`, `irq`, `sched`). PMM (pure free list + E820 minus boot modules), VMM (map/unmap/protect/translate via the physmap, identity map dropped, CR0.WP on), reserve/commit regions for the Go runtime, 8259 masked and LAPIC on, TSC + LAPIC timer at 1 kHz, preemptive threads with guard-paged kernel stacks, IRQ-saving spinlocks, futexes, per-thread SSE state.

**Numbers:** 809 host checks; 26 ktests in 4 suites; 5 regression cases. 10,000 futex round trips in 16 ms (30,000 switches). TSC/LAPIC agreement: 98-100 ticks per 100 ms.

**Surprises:**
- CR0.WP was off: W4's read-only nucleus text was writable from ring 0 (BUG-0006). Only a test that actually tried the write found it.
- The plan's "IST1 for interrupts" and "switch threads from the timer" conflict: two threads would share one IST stack. Copying the frame to the thread's own kernel stack in `trap.asm` resolved it without giving up IST (Go goroutine stacks are too small to take a trap frame).
- Wake-before-switch left a running thread marked runnable (BUG-0007), found by reading, not by a test.
- Every test passed the first time it ran except where the test itself was wrong; deliberately breaking the FXSAVE path proved the SSE test can fail.

**Learned:** A `.fixup` table (fault RIP -> resume RIP) makes "this access must fault" a one-line test, and it is the same mechanism the Go kernel will need for copyin/copyout.

**Next:** W6: syscall gate, Linux shim for the Go runtime, load the Go kernel ELF and run `runtime.main` in ring 0. Read GO_RUNTIME_HOSTING.md first.

**Links:** BUG-0006, BUG-0007, PIT-05, PIT-21, PIT-22, PIT-23

## 2026-11-02 — Wave 4 complete: higher-half nucleus (M4)

**Did:** W4-S01..S09. A C nucleus ELF linked at `0xffffffff80100000` with one PT_LOAD per permission set. The loader gained pure, host-tested modules: `palloc` (bump frame allocator over E820), `image` (read a manifest entry through `block_device` + CRC), `elf_load` (validate every segment before copying any), `paging` + `vmsetup` (4-level tables: identity 1 GiB, physmap of all RAM at `0xffff800000000000` with NX, nucleus with 4 KiB W^X pages). boot_info v2 adds `physmap_base` and a module list at `0x1100`. The loader enables EFER.NXE, loads CR3 and jumps with `RDI = physmap + 0x1000`; the nucleus validates v2 through the physmap and prints `BURROW:NUCLEUS:OK`. New smoke file `boot_to_nucleus.txt` (checked with `boot_to_loader.txt` on the same boot), REG-0004 (corrupt nucleus), GitHub Actions CI running `make test` and the Mermaid check.

**Numbers:** 152 host C checks; nucleus 10 KiB on disk; page tables 8 frames for 128 MiB of RAM.

**Surprises:**
- The regression harness silently dropped a case whose mutator failed (BUG-0005). The totals looked fine.
- Two segments sharing a page would break W^X; `pt_map` refusing to overwrite turns that into a loud `already mapped` instead of a silent permission merge.
- `kprintf` has no `-` flag: `%-14s` printed literally and shifted every argument after it. Caught by reading the smoke log, not by a test.

**Learned:** Giving `paging.c` fake physical addresses in host tests (a pool at `0x40000000`) proves it never mixes a physical address with a pointer, which identity-mapped QEMU runs could never show.

**Next:** W5 nucleus: GDT/TSS/IDT first, so a fault prints a register dump instead of a silent triple fault. Then a PMM fed by the E820 map minus the boot modules.

**Links:** BUG-0005, PIT-20, PIT-21

## 2026-11-02 — Waves 0-3 complete: boot to C loader (M0-M3)

**Did:** Built the repo skeleton, contracts (`boot_info.h`, `manifest.h`, `boot_abi.inc`), `mkimage` with Go tests, stage1, stage2 (A20, E820, manifest, chunked load, CPUID, boot_info, protected mode, CRC verify, identity paging, long mode), and the C loader (kprintf on `char_sink`, serial, memory map, manifest validation, self-CRC, ATA PIO cross-check). Harness: 39 host C checks under ASan/UBSan, Go tests, ordered-marker smoke test with debug-exit, regression suite of mutated images.

**Numbers:** stage1 282/446 bytes, stage2 1502/16384, loader 6024 bytes. Full `make test` under 5 seconds.

**Surprises:**
- First QEMU boot of the full chain passed on the first try, because each contract had been written down before the code.
- The regression suite found a *design* flaw (BUG-0003): a corrupted loader cannot be trusted to check itself. Fixed by verifying in stage2 before executing ("verify before you execute").
- Failure paths that just `hlt` made regression tests wait for a 20 s timeout. Adding debug-exit to every failure path took the suite from 40 s to 0.5 s.

**Learned:** Testing negative paths (broken images) is as valuable as the happy path; it tested our *error handling*, which nothing else exercises.

**Next:** W4 higher-half hand-off. Read MEMORY_MAP §2 first.

## 2026-11-02 — Research and design (pre-W0)

**Did:** Surveyed Biscuit, eggos, gopher-os, TamaGo, the GOOS=none proposal, TinyGo, gVisor, doomgeneric ([RESEARCH.md](../01-research/RESEARCH.md)). Chose: asm → C loader → resident C nucleus → stock Go kernel on a Linux-syscall shim (ADR-0001, ADR-0003).

**Experiment:** Ran a syscall census of a Go 1.22 program (22 distinct syscalls). Discovered the runtime reserves >1 GiB of `PROT_NONE` address space at start-up, passes TLS via `CLONE_SETTLS`, and checks fds 0-2 with `fcntl`. Linking at `-T 0x7e0000000000` works. All three went straight into the design (PIT-05, GO_RUNTIME_HOSTING §4).

**Surprise:** Compile-checking the Doom backend snippet found that `<linux/input.h>` and `doomkeys.h` both define `KEY_ENTER` (BUG-0004).

**Next:** W0.
