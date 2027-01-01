# Handoff: picking up Burrow

This file is for anyone (a person, or a new assistant session on another machine or account) taking over work on Burrow. It says where things stand, how to set up a machine, how work is done, and what is open. It is kept current at each wave's end. `CLAUDE.md` is the shorter working reference; `docs/README.md` is the map of all the docs.

*State as of 2026-12-31: W0-W60 done, last commit W60-S10 (the M60 demo and the wave's docs).*

## 1. What Burrow is

An educational x86-64 operating system: an assembly boot sector and stage2, a C loader, a C *nucleus* (traps, memory, threads, the syscall gate), and a **stock Go binary as the kernel**. The nucleus pretends to be a small Linux so Go's runtime runs in ring 0 unmodified (ADR-0003). User programs are static or dynamic Linux programs (musl), whose syscalls the Go kernel serves. Over 60 waves it grew from "boot a sector" to a multi-user Unix with X11, GTK, Qt, networking, TLS, ssh, Python, Node, Java, .NET, Go, GCC, podman containers, jails, audit, sandboxing, emulators and UEFI boot on real PCs.

- Vision and scope: `docs/00-vision/`
- Architecture: `docs/02-architecture/ARCHITECTURE.md` (one section per wave from §7), `MEMORY_MAP.md`, `BOOT_PROTOCOL.md`, `NUCLEUS_ABI.md`, `POSIX_COVERAGE.md`
- Decisions: `docs/03-decisions/ADR-*.md`
- The plan: `docs/04-plan/ROADMAP.md` (milestones M0-M60), `BACKLOG.md` (epics E00-E71), `waves/WAVE-NN-*.md` (one file per wave, slices inside)
- Living records: `docs/living/DEVLOG.md` (newest first), `BUGS_AND_MITIGATIONS.md` (BUG-NNNN, PIT-NN), `RISKS.md`
- Guides: `docs/06-guides/` (WORKFLOW, CODING_STANDARDS, TOOLCHAIN_SETUP, PORTING, DEBUGGING, REAL_HARDWARE, and one guide per area)
- Testing: `docs/05-testing/TEST_STRATEGY.md`, `PARALLEL_SUITE.md`
- The wave-by-wave history that used to open `CLAUDE.md`: `docs/living/WAVE_HISTORY.md`

## 2. Setting up a machine

The build is Linux-only: on Windows use WSL2 (Ubuntu), never PowerShell's `make`. The reference machine has the checkout on the Windows side (`/mnt/c/...`), runs `make` from WSL, and boots QEMU under nested KVM.

1. **Base tools:** `docs/06-guides/TOOLCHAIN_SETUP.md` (gcc, nasm, qemu-system-x86, ovmf, gdb, python3, strace, git, Go 1.27.x from the official tarball, musl-tools, e2fsprogs, dosfstools, exfatprogs, ntfs-3g, mtools, openssh-client, xdotool, node for the docs check). Most port scripts also need cmake, ninja, meson, bison, flex, autoconf/automake/libtool, pkg-config, Xvfb, and rustup's stable Rust with the `x86_64-unknown-linux-musl` target (`docs/06-guides/PORTING.md`).
2. **KVM:** `/dev/kvm` readable and writable by you, then `make ACCEL=kvm ...` everywhere. `ACCEL=tcg` (the default) is the reference but slow. On a host CPU with AVX-512 set `QEMU_CPU=Broadwell-noTSX-IBRS`.
3. **First check:** `make clean test-unit smoke go-smoke` should pass in a few minutes.
4. **The ports.** Each big program is built by a pinned script into a data disk image under `build/`. Downloads are cached in `~/.cache/burrow-*` (one folder per area: ports, busybox, doom, x11, qt, net, python, gcc, node, gtk, dev, emu, java, dotnet, pod, runtimes, go...). **Copy those folders from an existing machine** rather than downloading again; they total tens of GB and some builds take an hour (LLVM, GCC, Qt, CPython's tests). A working order:
   `make busybox ports doom net-ports x11 xorg gcc python python-dyn node npm-packages gtk qt browser git nvim tmux fzf rust-tools btop strace gdb bash gnu util-linux sdl sdl-games mesa dosbox scummvm amiberry 86box rdp cups podman pod-images go-toolchain go-modules runtimes rust rust-crates javamin java jtreg maven-repo java-xawt dotnet nuget-packages man-pages`
   `make xorg` (once more: with Mesa built, the X server gets OpenGL)
   Each smoke skips cleanly (prints SKIP) when the port it needs is not built, so a partial machine still runs a useful suite.
5. **Private inputs never in git:** the owner's emulator ROMs (`USER_ROMS`, default `~/.cache/burrow-emu/roms`) and the `usb-mine` stick built from them. Without them `86box-smoke` skips.

## 3. How work is done

- **Waves and slices.** A wave (`docs/04-plan/waves/WAVE-NN-*.md`) is a theme with numbered slices `Wnn-Snn`; a slice is one commit, prefixed with its id (`W51-S05: ...`). Bug fixes are `BUG-NNNN: ...` with their regression test in the same commit. The last slice of a wave is its milestone demo (`make <area>-demo-smoke`), ARCHITECTURE's section and the docs. `docs/06-guides/WORKFLOW.md` has the step-by-step loop.
- **Test first.** Write the marker, expect line or test, see it fail, then implement. Expect files (`tests/smoke/expect/*`) are append-only; a check is never weakened to make a test pass.
- **The board.** The private GitHub project *Burrow* (https://github.com/users/decagondev/projects/19) mirrors the plan: epics, features, slices and bugs as issues, waves as milestones; statuses Todo, Blocked, In progress, In review, Done. The docs are the source of truth: `python scripts/board-sync.py --apply` creates or updates the issues after the docs change; `--start Wnn-Snn` and `--done Wnn-Snn` move a card (WORKFLOW.md, "The board").
- **Several people or machines.** Only one place commits to a given branch at a time. Claim a Todo card, branch `<issue>-<name>`, open a PR with `Closes #<issue>`, merge, `--done`. Never push without the owner's say-so.
- **Commits, PRs, issues and comments describe only the change.** No author, tool or assistant attribution lines of any kind; the owner made and owns all of it. `board-sync.py` refuses text that carries one.
- **Living docs stay current** with each slice: DEVLOG, BUGS (every surprise gets a BUG number), RISKS, the wave file's `[~]`/`[x]`, `CLAUDE.md`'s pointers, and ROADMAP/BACKLOG.

## 4. Testing

- `make ACCEL=kvm test-par` runs the whole suite as parallel jobs (each smoke on 4 CPUs and on 1) and **skips a job whose inputs are unchanged since its last pass** (`build/par/passes.json`). `FULL=1` runs everything; that is meant for each wave's end. `PAR_JOBS ?= 4`. Logs are in `build/par/<cpus>/<target>/`.
- `make test` is the serial reference (many hours). Single targets: `make ACCEL=kvm <name>-smoke`. Go: `cd kernel && go test ./<pkg>`. C: `make test-c`.
- **On a busy host, failures are usually load, not bugs.** The boot selftests want a 10 ms timer within a few ms, and typed keys can drop or arrive late; both fail when the host is short of CPU. Read the job's `make.log` first: `selftest FAILED: sleep`/`irq` lines, `echoed garbled` lines, or a boot's overall timeout with every real check passed are load. **Rerun the job alone** (`python3 tests/parallel.py --no-prereqs --cpus 4 --only <target>` with `ACCEL=kvm QEMU_CPU=host PAR_JOBS=1`). A failure that repeats alone is real.
- A hung boot leaves a `[dump]` of every process and goroutine at the end of its serial log; read that before anything else.
- Since W52 the suite runs on a dedicated test machine (an Alienware laptop with Fedora, KVM, the build in a Debian container); W52's wave-end run is in its DEVLOG entry. To set up another: a Linux machine with KVM that does nothing else, a Debian 13 container with TOOLCHAIN_SETUP.md's packages, started `--privileged --pid=host --userns=keep-id` as an ordinary user with `TERM` set (as root, bash's own tests differ) and `/tmp` bound to a real file system (overlayfs tests need one); the tree with copy-on-write off if it is on btrfs, and `build/` and `~/.cache/burrow-*` copied with their times. W60's calls also want `pulseaudio`, `pulseaudio-utils` and `python3-aiortc`, and a QEMU with `usb-redir`; without them those jobs skip. `PAR_JOBS=2` is what a laptop's cooling takes; a full run is then about 4 h 20 min. Bring commits there as a git bundle, and never change its tree while something runs.

## 5. What is open

- **Next:** W61, bare metal (E41, E72): Intel graphics and sound on real PCs, planned on 2026-12-31 (`docs/04-plan/waves/WAVE-61-bare-metal.md`, which lists what needs the owner). W60, chat and calls (E71, E58), is done: sound mixed for every program, a microphone, USB headsets and webcams, and calls from Firefox with the screen shown (`docs/04-plan/waves/WAVE-60-chat-and-calls.md`, `docs/06-guides/CALLS.md`). W59, loose ends (E70), is done: sessions and `SIGHUP`, the root's `/etc/net.conf`, and waits that run again (`docs/04-plan/waves/WAVE-59-loose-ends.md`). W58, Burrow's manual (E47), is done: `man` answers about every system call, device, setting and program (`docs/04-plan/waves/WAVE-58-manual.md`, `docs/06-guides/MANUAL.md`). A second reader has gone through every page of sections 2, 4, 5, 7 and 8 with the code beside it; that found BUG-0303 to BUG-0327, BUG-0328 and BUG-0329, all fixed but parts of the last. W57, ext3 and ext4 (E31), is done: Linux's disks read and written with their journal, and Burrow's own root on ext4, which survives a power cut (`docs/04-plan/waves/WAVE-57-ext4.md`, ADR-0021). W56, everyday pieces (E65, E61, E62, E66, E57), is done: fonts, emoji and keyboard layouts, exFAT and NTFS, WireGuard, a remote desktop into Burrow and printing (`docs/04-plan/waves/WAVE-56-everyday-pieces.md`). W55, fewer requests to the kernel (E69), is done: the nucleus answers first touches of memory and the futex calls that wait for nothing (`docs/04-plan/waves/WAVE-55-fewer-requests.md`). W54, Rust (E42), is done: rustc and cargo run on Burrow and build ripgrep byte for byte as the host does (`docs/04-plan/waves/WAVE-54-rust.md`). ripgrep's build takes 2.7 times the host's time; BUG-0276 says where the rest goes. W53, everyday programs from Alpine (E68), is done: LibreOffice, zathura, GnuPG, KeePassXC, restic, mpv, GIMP, Inkscape, Thunderbird and more run through `burrow-apk` unchanged, each tested on a real file (`docs/04-plan/waves/WAVE-53-alpine-programs.md`, `docs/06-guides/ALPINE.md`). A new wave always needs the owner's decision. The site is deployed with wrangler to the Worker `green-recipe-36c1` (burrow.vortixwave.com; PUBLISHING_THE_SITE.md). The owner wants Firefox offered through `burrow-apk` in released images.
- **A self-hosted test runner** (`BACKLOG.md` E00.F01.S04): a spare Linux laptop as a GitHub Actions runner that runs `test-par` on each slice's PR under bare-metal KVM. Ready to start; must never run fork PRs (the repo is public).
- **Open bugs:** none known that are major or security holes (BUG-0254, BUG-0255 and BUG-0272, about set-id programs and ptrace, were fixed after W53, and BUG-0273, in the scheduler, with them). Minor ones: BUG-0223, BUG-0174, BUG-0253 (Firefox's content processes get no user namespaces of their own in a container) and BUG-0248 (`strace -f` of Firefox stops with EBUSY on a thread's registers); BUG-0284 (86Box's sound breaks up now and then on one CPU); BUG-0242 (getcpu against the vDSO, once in eleven runs); BUG-0329 (small answers of sockets, some of them left); BUG-0332 (a line typed into Python in st went unanswered once).
- **Older open bugs (two cards, both minor, both possibly just a slow host):** BUG-0223 (btop's runner stalls for 30 s on one CPU beside a busy loop; seen twice under load, probably the machine being laggy) and BUG-0174 (multicast receives hang in one whole-part Java run; not understood, so the card stays open).
- **Closed without a root cause** (their cards are Done on the board; the owner decided on 2026-12-18 not to chase them):
  - BUG-0219: a panic in devfs's `Stat` on one real PC, the Athlon 200GE, seen once at idle (`BUGS_AND_MITIGATIONS.md` has the stack and the suspects: memory spoiled from outside Go's types, such as a device's DMA). It has never come back, despite heavy stress on that PC. If a devfs `Stat` panic (or a bad map key in any kernel map) shows up again, reopen it and start from that entry.
  - BUG-0214: the virtio tablet's XI2 motion carries the previous position. Clicks are right, and `rdp-smoke` mitigates it by moving the PS/2 mouse 2 pixels after the tablet's move, so it matters to nothing that runs.
- **Hand checks on real hardware** left to the owner: W42's phone tethering on the ThinkCentre E73, W49's RDP client and RemoteApp against real Windows, W56's remote desktop from Windows' own client and printing on a real printer, W57's ext4 on a PC's own Linux disk (`REAL_HARDWARE.md`, `REMOTE_DESKTOP.md`), and W60's: a real USB headset and a real webcam (`cam`, `rec`), and Slack, Teams, Meet or Zoom behind their sign-in, with a call (`CALLS.md`).
- **The docs website** (https://burrow.vortixwave.com, built by `make site`, `docs/06-guides/PUBLISHING_THE_SITE.md`) was last deployed on 2026-12-31, with W60; deploying needs the owner's approval.
- **Two branches never merged into `main`:** `claude/slide-decks-731907` (slide decks about Burrow) and `claude/charming-kare-8a2c68` (two site fixes). Ask the owner before merging or deleting either.
- **Not committed, owned by the owner:** work in progress on the docs website (`tools/site/`, `docs/gallery/`, `scripts/screens_to_gallery.py`). Leave it alone unless asked.

## 6. Things that bite

- Write files with escape sequences through an editor, not shell heredocs (backslashes get halved). On Windows, Python writes CRLF and cp1252 unless told otherwise: edit with WSL's `python3` and `newline='\n'`, and check `git diff --cached | grep -c $'\r'` is 0 before a commit.
- WSL's `/mnt/c` has no Unix sockets, so QEMU's monitor socket lives in `/tmp`.
- Don't stage `build/`, `.claude/`, `docs/research/`, `kernel/kernel`, `tests/java/JTwork/`, or anything under the owner's unfinished site work.
- A regex scanning long serial logs can backtrack for minutes (BUG-0222); prefer substring searches.
