# W52 Alpine's packages in a container  (M52)  — status: in progress

Goal: Alpine's programs run on Burrow without a port each. `burrow-apk` makes a container from a pinned Alpine 3.25 image, as distrobox does on Linux: the user's home, the X socket, shared memory and `/dev/dsp` are shared into it, and the user inside is the user outside. `apk add` installs a program into it, and it runs beside Burrow's own: a terminal program in st, GTK and Qt windows in dwm, sound from the speakers. Firefox ESR is tried this way, and what works and what does not is written down.

Why now (the user, 2026-12-18): E53 was chosen over Rust (E42) and the other short groups after W51. Alpine builds for musl, as Burrow's ports are, and W41 already runs Alpine containers under real podman. With the X socket and sound shared in, thousands of packages come within reach. The work is the kernel's gaps that each program's census finds, a runtime that can make the user namespace distrobox asks for, and a test route that never reaches the internet. About 7 slices.

Where we start (after W51):
- **Containers (W41):** podman 6.2 rootful and rootless, Burrow's own OCI runtime `burrow-oci` (`user/go/root/burrow-oci`), the kernel's overlayfs, netavark over the kernel's nftables, pasta over `/dev/net/tun`, user namespaces made by podman itself (W41-S08). PODDATA (`make podman`, 256 MiB) mounts at `/opt/pod`. The test registry (`tests/smoke/oci-registry.py`) serves images pinned by digest in `scripts/pod-images.py`: alpine **3.22**, busybox, python and nginx.
- **What `burrow-oci` does with distrobox's flags** (read from the code, 2026-12-18): directory and file binds (`-v`) work (`spec/mounts.go`, `rootfs.go`'s `mountPoint`). A `--device` node is bind-mounted from the host's `/dev` when its type and number match (`rootfs.go`'s `makeDevice`), so `/dev/dsp` (14:3) and `/dev/mixer` work. A namespace left out of the spec is not made, so `--ipc=host`, `--pid=host` and `--network host` work. But a `user` namespace in the spec is refused ("not yet on Burrow", `spec/proc.go`): rootless podman works today only because podman makes the user namespace itself, and `--userns=keep-id` asks the runtime for a second one with its own maps.
- **X across the container's edge:** a named Unix socket is found by its node, not its path, since BUG-0155 (`kernel/proc/socknode.go`). A bind mount keeps the node, so a client whose `/tmp/.X11-unix` is bound in from the host reaches Xorg. Abstract names are one table for the whole system (PIT-162), so `@/tmp/.X11-unix/X0` reaches it too. Xorg runs with `-nolisten tcp` and no authorization (`user/x11/X`), so no cookie is needed. `DISPLAY=:0` comes from `x11.env`.
- **Shared memory:** each IPC namespace has its own SysV segments and its own `/dev/shm` (`kernel/proc/jail.go`, `sysv.go`, `shm.go`; `/dev/shm` is found by path before mounts). MIT-SHM needs Xorg and the client in one IPC namespace, so `--ipc=host`. `shmctl(IPC_STAT)` reports a segment's uid, gid, cuid and cgid as 0, and permissions are never checked (`sysv.go`). Xorg decides whether a client may attach a segment by comparing those ids with the client's (W41-S08 left SysV ids untranslated).
- **Sound:** `/dev/dsp` is an OSS subset with one opener at a time (`kernel/sound/dsp.go`). `/dev/mixer` keeps levels only. There is no ALSA (`/dev/snd`).
- **No image has X and PODDATA together.** The X smokes boot go-dev.img or go-unix.img with `x11-data.img`. `pod-demo-smoke` boots go-svc.img on a fresh 512 MiB root on virtio with PODDATA, `MEM=2G`. Only the owner's `usb-mine` stick carries both.
- **Censuses:** `tests/regression/census-*.sh` runs a program under strace on the host, and `checkCensus` (`kernel/proc/census_test.go`) fails on a call with no handler unless its line names the slice that adds it.

The census, done while planning (2026-12-18, Alpine 3.25.1 in the host's Docker, apk-tools 3.0.12): `apk add` into an empty root, mc and htop in a pseudo-terminal, mousepad and galculator (GTK3), qterminal and qalculate-qt (Qt 6.12), mpg123 through OSS, `aplay` through alsa-plugins' `pcm_oss`, and Firefox ESR 153.8 headless (`--screenshot`) and windowed on Xvfb. Together they make 158 distinct system calls. Burrow serves all but five:
- `fchmodat2` (452): apk-tools 3, for `AT_SYMLINK_NOFOLLOW` (musl falls back on `ENOSYS`, but a census line must name it).
- `openat2` (437) with `RESOLVE_IN_ROOT` and `RESOLVE_NO_MAGICLINKS`, and `mount_setattr` (442) with `AT_RECURSIVE` and `MOUNT_ATTR_RDONLY|NOSUID|NODEV`: both from bubblewrap. In Alpine 3.25, GTK's image loaders are glycin's, and every image a GTK program decodes (icons too) goes through a loader that glycin starts with `bwrap --unshare-all`: user, pid, network, IPC, UTS, cgroup and mount namespaces, inside the container's own.
- `readahead` (187) and `pwritev2` (328) with `RWF_NOAPPEND`: Firefox.
- No unusual ioctl was seen (`TIOCGWINSZ`, `FIONBIO`, `SIOCGIFINDEX`, the terminal's). Files read that Burrow lacks: `/proc/sys/kernel/random/boot_id` (Qt), `/proc/self/smaps_rollup`, `/sys/devices/system/cpu/cpu*/topology/core_cpus`, `/sys/devices/virtual/dmi/id/product_name` and `/proc/sys/crypto/fips_enabled` (Firefox). Each program read on when one was missing on the host's run, except `boot_id`, which Qt treats as an error.
- Sizes: the seven programs with fonts and their dependencies are about 250 packages and 860 MB installed. Firefox ESR alone is 267 MB, with 120 packages.
- Sound: `mpg123` and `ffmpeg` speak OSS themselves, SDL3 and sox speak only ALSA, PulseAudio and PipeWire, and alsa-plugins ships `pcm_oss` and `ctl_oss`. One `/etc/asound.conf` in the container (`pcm.!default { type oss device /dev/dsp }`) gives every ALSA program Burrow's sound.

Design (proposed and confirmed with the user 2026-12-18: rootless with keep-id; the host needs podman or docker only for the census and re-pinning; Firefox ESR):
- **Rootless and distrobox-like.** The user `burrow` runs `burrow-apk`, and the container's user is burrow (uid 1000) with the same home, through podman's `--userns=keep-id`. That needs `burrow-oci` to make a user namespace with the spec's maps (S03). Root's containers work the same way without keep-id.
- **One long-lived container per name.** `burrow-apk create [name]` runs the pinned image with `--userns=keep-id --ipc=host --network=<podman's default> -v /tmp/.X11-unix:/tmp/.X11-unix -v $HOME:$HOME --device /dev/dsp --device /dev/mixer -e DISPLAY -e HOME -e LANG --init`, kept alive by catatonit and entered with `podman exec`. `burrow-apk add|del|search|upgrade` runs apk as the container's root. `burrow-apk run <program> [args]` runs a program as the user. `burrow-apk export <program>` writes a launcher to `~/.local/bin` (distrobox-export), and `burrow-apk rm` removes the container and its storage. It is a busybox shell script on PODDATA (`/opt/pod/bin/burrow-apk`), with its settings in `/etc/burrow-apk.conf`: the image, and the repositories (Alpine's CDN by default, the host's mirror in the smokes).
- **Alpine 3.25, pinned.** The image is pinned by its amd64 manifest digest beside the others in `scripts/pod-images.py`. The packages come from a local mirror the tests control (`scripts/apk-mirror.py`, `make apk-mirror`, cached in `~/.cache/burrow-apk`). It holds Alpine's own signed `APKINDEX.tar.gz` for main and community, pinned by sha256, and the packages the wave's programs need: `scripts/apk-mirror.lock` lists each by name, version and sha256. apk checks Alpine's signatures as usual, so the mirror needs no key of its own. `tests/smoke/apk-mirror.py` serves the cache over HTTP or HTTPS with the test CA, as `oci-registry.py` serves the images. A stable branch drops a package's old version when it is updated, so the cache is the source of truth once filled (PIT-213), and `make apk-mirror RELOCK=1` takes the current versions in a container on the host.
- **Kernel gaps with Linux's semantics** (S02): the five calls, SysV ids, and `boot_id`, host-tested against `proctest.Fake` and checked by a C program run on the host's Linux and on Burrow, as `user/startup` is.
- **Tests:** a new image, `go-alpine.img` (go-unix.img's kernel, with `x11-data.img`, PODDATA and a fresh 3 GiB root on virtio, `MEM=4G`, `-audiodev wav` with an AC'97 card), and the host's mirror and registry started by `tests/smoke/alpine.sh`. The smokes check windows by `xfocus` and pixels, sound by `checkwav.py`, and files by e2fsck and the root copied out. Nothing reaches the internet. A real PC against Alpine's CDN is the user's to try by hand.

### [x] W52-S01 The mirror, the image and the census (E53.F02)
- **The image:** Alpine 3.25 pinned in `scripts/pod-images.py` (`alpine325`) beside 3.22, which the W41 smokes keep.
- **The mirror:** `scripts/apk-mirror.py` (`make apk-mirror`) fetches main's and community's `APKINDEX.tar.gz` for 3.25 x86_64 and checks them against their pinned sha256. It then fetches every package in `scripts/apk-mirror.lock` and checks each one's sha256, into `~/.cache/burrow-apk/v3.25/{main,community}/x86_64/`. `RELOCK=1` resolves `user/apk/packages.txt` (the wave's programs: mc, htop, mousepad, galculator, ristretto, qterminal, qalculate-qt, mpg123, sox, alsa-plugins, alsa-utils, firefox-esr, font-dejavu, dbus, xdpyinfo, ncdu) in the pinned image with the host's podman or docker (`apk fetch -R`) and rewrites the lock. `tests/smoke/apk-mirror.py` serves the cache (`GET` and `HEAD`, HTTP or HTTPS, a log of every path served).
- **The census:** `tests/regression/census-alpine.sh` (`make alpine-census`) runs the programs above under strace in the pinned image on the host, with the mirror as its only repository and no network. It writes `tests/regression/census-alpine.txt`, with the five missing calls marked `later W52-S02`, and `TestCensusAlpine` in `kernel/proc/census_test.go`. It keeps a second list of the `/proc` and `/sys` paths and ioctl requests seen (`census-alpine-files.txt`), which a call census does not count (as Qt taught in W15).
- **Proof:**
  - `make apk-mirror` from an empty cache, then again with no network (every file from the cache).
  - On the host: `apk add` of the whole list into the pinned image from the mirror only.
  - `TestCensusAlpine` passes with its `later` notes.
  - Host tests of the lock's parser and the mirror's server (a missing file is 404, a bad sha256 fails the fetch).
- **Host prerequisite:** podman or docker on the build host, for the census and `RELOCK` only (TOOLCHAIN_SETUP.md). A machine with a filled cache builds and tests without either.
- **Done 2026-12-18:** `alpine325` pinned in `scripts/pod-images.py` (Docker Hub's 3.25 amd64 manifest, built 2026-12-16). `scripts/apk-mirror.py` fetches with eight at a time and checks every file; `--relock` takes today's indexes, resolves the list in the pinned image (`apk add --simulate` into a root made with `--initdb`, the indexes as local repositories, no network) with the image's own packages, and writes `scripts/apk-mirror.lock`: 266 packages, 308 MB with both indexes. `tests/smoke/apk-mirror.py` serves the cache; `tests/smoke/test_apk_mirror.py` (10 tests, `make apk-tests`, now in `test-unit`). `make alpine-census` (`census-alpine.sh` on the host, `census-alpine-run.sh` in the container with `--network none` and the cache bound read-only as the only repository) installs the whole list with apk, then traces mc, htop and ncdu in a pseudo-terminal, mousepad, galculator, ristretto, qterminal and qalculate-qt each in `dbus-run-session` on Xvfb, xdpyinfo, mpg123, aplay, sox's play, amixer, Firefox's headless screenshot and its window: 160 calls, all served but the five named `later W52-S02` (`TestCensusAlpine`), and 78 paths and ioctls in `census-alpine-files.txt` (`tests/regression/census-files.py`), with Burrow's five missing files noted. Proof: an empty cache filled from Alpine's CDN in under five minutes (268 files), then again with `--offline` (nothing fetched) and identical to the first. Found while doing it: apk pads its counter (`( 2/38) Installing`), and the first lock missed every package numbered 1-9 of each ten; a test keeps it. `apk add --simulate` will not make a database, so the root is made first; and a census line counts what was seen in one run, so a call seen once (`gettimeofday`) stays even when the next run misses it.

### [ ] W52-S02 The kernel's gaps (E53.F02)
- **The five calls, with Linux's semantics** (`kernel/proc`):
  - `openat2` (`struct open_how`; `RESOLVE_BENEATH`, `RESOLVE_IN_ROOT`, `RESOLVE_NO_MAGICLINKS`, `RESOLVE_NO_SYMLINKS`, `RESOLVE_NO_XDEV`; `RESOLVE_CACHED` is `EAGAIN`; unknown flags and a size below 24 are `EINVAL`, a larger struct with non-zero tail is `E2BIG`). The resolution rules live in the path walk that `openat` already uses, so `..` and absolute symlinks stay inside the given directory as Linux keeps them.
  - `mount_setattr` (`MOUNT_ATTR_RDONLY`, `NOSUID`, `NODEV`, `NOEXEC`, the atime modes, propagation as W41-S04's `SetPropagation`, `AT_RECURSIVE`, `AT_EMPTY_PATH` on an `O_PATH` descriptor; `MOUNT_ATTR_IDMAP` is `EINVAL`, as ID-mapped mounts are not on Burrow).
  - `fchmodat2` (`AT_SYMLINK_NOFOLLOW`: `EOPNOTSUPP` on a symlink, as Linux; `AT_EMPTY_PATH`).
  - `pwritev2` and `preadv2` (offset -1 is the file position; `RWF_NOAPPEND`, `RWF_APPEND`, `RWF_DSYNC`, `RWF_SYNC`, `RWF_HIPRI` accepted; `RWF_NOWAIT` is `EOPNOTSUPP`, as on a file system without it).
  - `readahead` (checks the descriptor, reads nothing ahead, returns 0).
- **SysV ids:** a segment records its creator's and owner's ids and its mode. `IPC_STAT` reports them as the caller's user namespace sees them, `IPC_SET` changes them with Linux's rules, and `shmat` checks the mode against the caller as `ipcperms` does. So Xorg's MIT-SHM check gets true answers about a client in a container (PIT-214). Semaphores and message queues get the same ids, through the same code.
- **Small files:** `/proc/sys/kernel/random/boot_id` (a UUID made once per boot) and `uuid` (a new one per read). `/sys/devices/system/cpu/cpu*/topology/core_cpus` and `core_cpus_list`, from `syscpu`'s groups.
- **Nesting:** user namespaces three deep (podman's, keep-id's, bwrap's) with `uid_map` written at each level. `/proc/sys/user/max_user_namespaces` honoured per user.
- **Proof:**
  - `kernel/proc` host tests for each call and flag above, and for SysV ids across a user namespace.
  - `user/alpinegaps.c`, run on the host's Linux and on Burrow in `make ports-smoke`: `openat2`'s escapes refused, a bind made read-only by `mount_setattr`, `fchmodat2` on a symlink, `pwritev2` at -1 and with `RWF_NOAPPEND`, MIT-SHM-style `IPC_STAT` ids, `boot_id`. The same lines on both.
  - `TestCensusAlpine` with no `later` notes left. POSIX_COVERAGE.md rows for the new calls.

### [ ] W52-S03 `burrow-apk` and keep-id (E53.F01)
- **User namespaces in `burrow-oci`:** a `user` namespace in the spec, made at `create` and joined first, its `uidMappings` and `gidMappings` written by the runtime (one range for itself, ranges inside podman's namespace with `newuidmap`'s rules when they need more). Joining one by path stays refused. Refused until now in `spec/proc.go`; the spec tests change to accept it. First, `podman create --userns=keep-id` on Burrow, with the bundle's `config.json` kept, confirms what podman asks for.
- **`burrow-apk`** as the design above (`user/pod/burrow-apk`, on PODDATA, with `user/pod/burrow-apk.conf`). The container's `/etc/apk/repositories` comes from the conf. Its `/etc/asound.conf` sends ALSA to `/dev/dsp`. Its `/etc/passwd` and `/etc/group` gain the user (keep-id does this). `HOME`, `DISPLAY`, `LANG`, `TERM` and `XDG_RUNTIME_DIR` pass in. Each subcommand prints what failed in one line and exits non-zero.
- **`/dev/shm` inside:** with `--ipc=host`, the kernel's table answers for the host's IPC namespace whatever podman mounts there (PIT-218). Checked by `statfs` and by a segment made inside and seen outside.
- **Proof:** a new half of `pod-smoke` (or `make apk-smoke`, the console only) on go-svc.img with PODDATA and the host's mirror:
  - burrow runs `burrow-apk create`, `add mc htop ncdu`, then `run id` (uid=1000(burrow)) and `run htop` (its header on the console by pixel).
  - A file written by the container in the home is burrow's outside.
  - `export htop` puts a launcher in `~/.local/bin` that runs it.
  - `del ncdu`, then `rm`: storage freed (`df`).
  - The mirror's log shows each package fetched once.
  - e2fsck of the root.

### [ ] W52-S04 GTK and Qt from Alpine in dwm (E53.F02)
- **`go-alpine.img` and `tests/smoke/alpine.sh`** (`make alpine-smoke`): the image of the design, the mirror and registry on the host, burrow logged in to dwm.
- **The programs:**
  - `ristretto` shows a PNG from the home (a solid colour, checked by pixel): glycin's loader and its `bwrap --unshare-all` sandbox run inside the container.
  - `mousepad` opens a file from the home and saves it changed; the root copied out shows the change.
  - `galculator` takes `6*7` and shows 42.
  - `qterminal` runs Alpine's shell, and `cat /etc/alpine-release` shows 3.25.
  - `qalculate-qt` opens its window.
  - Each window is found by `xfocus` with its class.
- **Shared memory and D-Bus:** MIT-SHM in use from the container (`xdpyinfo -ext MIT-SHM` in the container, and Xorg's log has no `BadAccess`). Each `burrow-apk run` of a GUI program starts a session bus with `dbus-run-session` inside the container, unless one is given.
- **Proof:** `make alpine-smoke` on four CPUs and one, with pixel checks of each window and e2fsck. New kernel gaps a window finds become BUGs with a regression test each, or are named in the wave's notes.

### [ ] W52-S05 Sound from Alpine (E53.F02)
- **OSS and ALSA:** `mpg123 -o oss` plays a tone file from the home. `aplay` and sox's `play` (ALSA only, through `pcm_oss`) play others. `amixer` sets the volume through `ctl_oss` to `/dev/mixer`.
- **One opener:** `/dev/dsp` has one opener (no mixing). A second program gets `EBUSY` and says so: mpg123 prints its error, and ALSA reports `Device or resource busy`. Nothing hangs (PIT-216). This is written in the guide as a limit, not fixed here.
- **Proof:** `alpine-smoke`'s sound half, with QEMU's AC'97 into a wav file. `checkwav.py tone` for each player in turn, and the second opener's message on the console.

### [ ] W52-S06 Firefox ESR, tried and written down (E53.F03)
- **Headless first:** `burrow-apk run firefox-esr --headless --screenshot` of a page the host serves over HTTP. The PNG is copied out and its pixels checked. That proves the engine, its processes and the JIT without X.
- **Then in dwm:** a window with a test page (blocks of known colour, a script that writes the time, an HTTPS page from `tls-server.py` with the test CA installed by Firefox's `policies.json`), scrolled, a second tab, closed and opened again with its profile kept in the home.
- **The sandbox:** content processes in their own user, pid and network namespaces inside the container's, plus seccomp (W38). Each fallback tried only when needed and written down: `MOZ_DISABLE_CONTENT_SANDBOX`, `MOZ_DISABLE_RDD_SANDBOX`, `javascript.options.baselinejit` and `ion` (W^X).
- **Numbers:** start time, memory (`about:memory`'s total, and the cgroup's `memory.peak`), and a page load against NetSurf's on the same page (W24).
- **The write-up:** `docs/06-guides/ALPINE.md`'s Firefox section: what works (sites, video and sound left to E51), what does not and why, and a recommendation on the native browser (E67 WebKit, a native Firefox later) for the user to decide.
- **Proof:** `alpine-smoke`'s Firefox half (headless screenshot, the window's pixels, the HTTPS page's title through `xfocus -n`). A failing part that cannot be fixed in the slice is recorded as an expected limit, never by weakening a check.

### [ ] W52-S07 M52, Alpine's programs beside Burrow's (E53)
- **`make alpine-demo-smoke`:** a fresh root.
  - burrow logs in, `burrow-apk create`, then adds htop, ristretto, qterminal, mpg123 and firefox-esr from the host's mirror.
  - htop in st beside Burrow's own btop; ristretto and qterminal tiled in dwm; a tone from mpg123; Firefox showing the test page.
  - `burrow-apk export qterminal`, then it is started from dmenu.
  - Everything is removed again with `burrow-apk rm`, and the space comes back.
  - e2fsck.
- **Docs:** `docs/06-guides/ALPINE.md` (setting up, the subcommands, what is shared and why, the limits: one sound opener, no GPU, Alpine x86_64 only; a real PC against Alpine's CDN), ARCHITECTURE.md §7.37, CONTAINERS.md's pointer, MAKE_TARGETS.md, POSIX_COVERAGE.md, PORTING.md's census section, HANDOFF.md, the repository's working guide at its root, ROADMAP and BACKLOG, WAVE_HISTORY's sentence.

Exit: **M52 demo — Alpine's programs beside Burrow's.** On a fresh root, burrow makes an Alpine 3.25 container with `burrow-apk` and installs programs from the host's mirror. A terminal program runs in st, GTK and Qt windows run in dwm sharing the home, the X socket and shared memory, and sound plays through `/dev/dsp`. Firefox ESR shows a page, and its limits are written down. Everything is removed cleanly. The census of Alpine's programs is served with no `later` notes. The suite is green on four CPUs and on one, with a DEVLOG wave entry.

Not in this wave:
- Alpine for other architectures, and other distributions' images (Debian's and Fedora's are glibc programs, and would need their own census).
- A native apk-tools on Burrow's own root (E60), which this wave's mirror and lock could serve later.
- GPU acceleration (`/dev/dri`: E41), video in Firefox (E51), Wayland.
- PulseAudio or PipeWire, and mixing several programs' sound.
- Flatpak.
- Running Alpine's programs outside a container: their libraries would shadow Burrow's own, and `/usr` is Burrow's.
- An apk repository of Burrow's own ports (E60).

Risks and pitfalls (PIT-213..219 in BUGS_AND_MITIGATIONS.md, R-28 in RISKS.md):
- **Alpine moves on.** A stable branch keeps only the newest build of a package. A fresh machine without the cache cannot fetch a locked version that has been replaced, and a relock brings new code that can make new calls. The cache is copied between machines as the other caches are. `RELOCK=1` is followed by the census, and expect files never name a version.
- **Three user namespaces deep.** podman's, keep-id's and bwrap's (or Firefox's sandbox) meet id translation that W41 tested one or two deep. Host tests nest three, and glycin's sandbox runs on every GTK program's start.
- **MIT-SHM's permission check.** Xorg compares a segment's ids with the client's. Burrow reported zeros, so a container's client may be refused (`BadAccess`), or a toolkit may quietly fall back to sending images over the socket and be slow. S02 records true ids, and S04 checks that MIT-SHM is really in use.
- **Firefox's size.** Firefox is many processes and hundreds of MB, and the smoke's memory and the Go kernel's frames may run short (W14-S01 kills a process that runs out). S06 measures first and sets `MEM` from it.
- **Abstract sockets hide a missing bind.** A client reaches Xorg through `@/tmp/.X11-unix/X0` even if the bind is wrong (PIT-162). The smoke checks the socket path inside the container too.
