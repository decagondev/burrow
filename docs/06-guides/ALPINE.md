# Alpine's programs on Burrow

Burrow runs Alpine Linux's packages in a long-lived rootless container, as distrobox does on Linux: `burrow-apk` makes one per name from the pinned Alpine 3.25 image, with the user inside being the user outside (podman's `--userns=keep-id`), their home, the X socket, shared memory and `/dev/dsp` shared in. apk installs as the container's root; programs run as the user, on Burrow's dwm and Xorg. The wave is [WAVE-52](../04-plan/waves/WAVE-52-alpine-containers.md); containers themselves are [CONTAINERS.md](CONTAINERS.md).

This guide grows with the wave: setting up, the subcommands, what is shared and the limits come with W52-S07. This first part is Firefox (S06).

## Firefox ESR

```sh
burrow-apk create
burrow-apk add firefox-esr font-dejavu dbus
burrow-apk run firefox-esr https://example.org/    # in dwm; or: burrow-apk export firefox-esr
```

### What works

Tested by `make alpine-smoke`'s Firefox boot (`ALPINE_PARTS=firefox`, `tests/smoke/alpine-firefox-session.sh`), on four CPUs and on one:

- **Headless:** `firefox-esr --headless --screenshot` of a page served by the host draws it and runs its script; the PNG is checked pixel by pixel.
- **A window in dwm:** an HTTPS page whose certificate comes from a CA given to Firefox by `policies.json` (`Certificates.Install`), a second tab typed into the address bar, scrolled to its end with the keyboard, and Firefox closed and started again on the same profile with both tabs restored (`alpine-firefox.screen` checks each).
- **Its sandbox:** every content process runs under seccomp-bpf (`Seccomp: 2`), as W38's kernel serves it; Firefox needed none of its `MOZ_DISABLE_*` fallbacks.
- **W^X:** Burrow refuses memory that is writable and executable at once. Firefox's JIT asks for that in its content processes unless `javascript.options.content_process_write_protect_code` is on; `burrow-apk add` writes that preference into Firefox's `defaults/pref/burrow-wx.js` whenever Firefox is installed, so the JIT writes code first and makes it executable after. Nothing else needed changing, and W^X stays on.

### Numbers

On the Alienware test machine (i9-8950HK, KVM, `MEM=4G`):

| | four CPUs | one CPU |
|---|---|---|
| `burrow-apk add firefox-esr font-dejavu dbus` from the host's mirror | 38-39 s | 64 s |
| headless screenshot of the test page, start to PNG | 12 s | 36 s |
| window with the HTTPS page, from start | 10 s | 22 s |
| started again with its session restored | 8 s | 19 s |
| the container's cgroup `memory.peak`, two tabs | 0.85-0.9 GB | 0.77 GB |
| the machine's memory in use, two tabs | 1.5-1.6 GiB | 1.4 GiB |

NetSurf, Burrow's native browser (W24), draws its first page in about 2.8 s under TCG; Firefox's figures above include starting the whole browser and its dozen processes, so they are not a like-for-like page load.

### What does not, and why

- **Content processes are not in user namespaces of their own** inside the container (BUG-0253, open): they unshare their mount namespace, but Firefox did not give them the user, pid and network namespaces it uses on Linux where it can. seccomp and the container still confine them.
- **Video and sound** were not tried here; they belong with E51 (media). `/dev/dsp` has one opener at a time (S05).
- **No GPU:** Burrow has no GPU driver, so Firefox draws in software, as every X program on Burrow does.
- **`strace -f` of Firefox** stops with a kernel error (BUG-0248, open); `strace` of one process works.

### If it breaks

- pasta, rootless podman's network, logs only to syslog when it runs in the background, and Burrow has none. Give it a log file before `burrow-apk create`:

  ```sh
  printf '[network]\npasta_options = ["--log-file", "%s/pasta.log"]\n' "$HOME" > ~/pasta.conf
  export CONTAINERS_CONF_OVERRIDE=$HOME/pasta.conf
  ```

  When the container's network dies, `ip route` inside it has only `lo` left: pasta has exited (BUG-0247 and BUG-0250 were two ways it did).
- Firefox's own log: `MOZ_LOG=timestamp,nsHttp:3,nsSocketTransport:4,pipnss:4 MOZ_LOG_FILE=$HOME/moz.log`. NSPR error -5980 is "network unreachable"; a certificate refusal names its `MOZILLA_PKIX_ERROR_*` code.
- "Close Firefox" at start means the profile's lock is held: by another Firefox, or (before BUG-0252) by one that has exited. The kernel's SysRq dump (Alt+SysRq) lists every record lock held and its owner.

### The native browser

Firefox from Alpine works today, at Firefox's size: a few hundred MB on disk and about 1 GB of memory with two tabs. NetSurf is small and fast but has no JavaScript in Burrow's build. The choice for a native browser, WebKit (E67) or a native Firefox later, is the owner's; this section is the evidence for it. Until then, released images can offer Firefox through `burrow-apk` with no build of their own.
