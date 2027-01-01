# Alpine's programs on Burrow

Burrow runs Alpine Linux's packages in a long-lived rootless container, as distrobox does on Linux: `burrow-apk` makes one per name from the pinned Alpine 3.25 image, with the user inside being the user outside (podman's `--userns=keep-id`), their home, the X socket, shared memory, `/dev/dsp` and cupsd's socket shared in. apk installs as the container's root; programs run as the user, on Burrow's dwm and Xorg. The wave is [WAVE-52](../04-plan/waves/WAVE-52-alpine-containers.md); containers themselves are [CONTAINERS.md](CONTAINERS.md).

```mermaid
flowchart LR
    U["burrow (uid 1000)"] -->|burrow-apk run| C["container 'alpine'<br/>Alpine 3.25, keep-id: uid 1000 inside"]
    C -->|"X socket, MIT-SHM (host IPC)"| X["Burrow's Xorg + dwm"]
    C -->|"/dev/dsp, /dev/mixer"| S["Burrow's OSS"]
    C -->|"/dev/dri (W61)"| G["Burrow's graphics cards"]
    C -->|"/dev/video0"| V["Burrow's V4L2 (USB webcams)"]
    C -->|"$HOME bind"| H["/home/burrow"]
    C -->|"pasta"| N["the network"]
    A["burrow-apk add"] -->|"apk as the container's root"| C
```

## Setting up

Burrow needs its podman disk (PODDATA, `make podman`; `/opt/pod`), a root it can write (ext2, `make run-unix`'s kind) and, for windows, the X disk. Then, as an ordinary user:

```sh
burrow-apk create                  # pull the pinned image, make and start the container
burrow-apk add htop qterminal      # apk add, as the container's root
burrow-apk run htop                # as you, in the current directory
burrow-apk export qterminal        # ~/.local/bin/qterminal starts it from the shell or dmenu
burrow-apk rm                      # the container and everything installed in it
```

The settings are `/etc/burrow-apk.conf`, else `/opt/pod/etc/burrow-apk.conf`, in shell syntax: `IMAGE` (Alpine 3.25, pinned by its amd64 digest), `REPOS` (written to the container's `/etc/apk/repositories`) and `PULL_FLAGS`. The shipped file names Docker Hub and Alpine's CDN (`dl-cdn.alpinelinux.org`); the tests name a registry and a mirror on the host instead (`tests/smoke/oci-registry.py`, `apk-mirror.py`) and never reach the internet. `BURROW_APK_NAME` names a second container (the default is `alpine`). A real PC with a network reaches the CDN as any Alpine machine does; that path is not in the suite, and a stable branch keeps only each package's newest build, so what it installs is newer than what the tests pinned.

## The subcommands

| | does | as |
|---|---|---|
| `create` | pulls `IMAGE`, makes the container (`--userns=keep-id --ipc=host --init`, the home, X socket, `XDG_RUNTIME_DIR` and sound devices bound in), writes the repositories, gives the user `/bin/sh` if keep-id copied a shell Alpine lacks | podman, rootless |
| `add`, `del`, `search`, `upgrade`, `info` | apk with those arguments, then the W^X preference for Firefox and Thunderbird if they are there | the container's root |
| `run PROGRAM [args]` | the program in the current directory with `DISPLAY`, `TERM`, `LANG`; a GUI program gets its own `dbus-run-session` when Alpine has one | the user |
| `export PROGRAM` | a two-line launcher in `~/.local/bin` that runs `burrow-apk run PROGRAM` | the user |
| `webapp NAME URL` | a launcher in `~/.local/bin` that opens the page in Firefox with a profile (`~/.local/share/webapps/NAME`) and a window class of its own, without tabs and address bar (W60) | the user |
| `rm` | `podman rm -f`: the container and its packages; the image stays, as podman keeps it | podman |

Each failure prints one line (`burrow-apk: ...`) and exits non-zero. `burrow-apk` only touches containers it labelled itself, and never runs apk as the user.

## What is shared, and why

- **The user.** `--userns=keep-id` makes uid 1000 inside the container uid 1000 outside, so files written in the home are the user's own and Xorg's MIT-SHM check sees the same ids on both sides.
- **The home**, bound at the same path: documents, dotfiles and profiles are the user's, whatever program writes them, and survive `burrow-apk rm`.
- **The X socket** (`/tmp/.X11-unix`) and **the host's IPC namespace** (`--ipc=host`): windows go to Burrow's Xorg through the real socket, and images through MIT-SHM rather than over the socket.
- **`/run`**, read-only at `/run/host`: cupsd's socket is there once root runs `printing on`, and `CUPS_SERVER` names it, so Print in LibreOffice, Firefox or zathura reaches Burrow's printers ([PRINTING.md](PRINTING.md), W56-S08).
- **`/dev/dsp` and `/dev/mixer`**: OSS directly (mpg123's `-o oss`) and ALSA through `alsa-plugins`' `pcm_oss` and `ctl_oss` (aplay, sox, amixer, Firefox). `burrow-apk add` writes `/etc/asound.conf` and installs `alsa-plugins` as soon as something brought ALSA's library in (BUG-0333). The microphone works for members of `audio` (burrow is one), whose groups the container keeps (`--group-add keep-groups`); a container made before W60 has to be made again to record.
- **`/dev/dri`**, the graphics cards (W61): links to Burrow's, made at each start of the container; the group `render` may draw.
- **Not shared:** `/usr`, `/etc` and the rest of Burrow's root. Alpine's libraries never shadow Burrow's, and Alpine's programs never run outside the container.

## Limits

- **x86_64 only.** The image is pinned by its amd64 digest; Burrow is x86-64.
- **No sound server.** Burrow's kernel mixes what the programs play (ADR-0022), so several are heard at once; a program that speaks only to PulseAudio is heard once Firefox is installed, since `burrow-apk` then runs one over `/dev/dsp`; there is no PipeWire.
- **A graphics card only where Burrow has a driver** (W61: Intel's, and QEMU's virtio card). Then Firefox and the others draw with it ([GRAPHICS.md](GRAPHICS.md)); elsewhere with the processor.
- **Alpine moves on.** See Setting up: a fresh machine without the test cache gets newer builds than the tests pinned, and a new build can make a call Burrow lacks; `make alpine-census` is how such a call is found.
- **Not tried:** Flatpak, Wayland, other distributions (Debian's and Fedora's programs are glibc ones and would need their own census).

## Everyday programs (W53)

W53 tests the everyday programs a desktop is used for, a group at a time, each on its own fresh root (`make alpine-programs-smoke`, `PROGRAM_PARTS` picks the groups):

- **Documents and pictures** (S02, `ALPINE_PART=docs`): `burrow-apk add zathura zathura-pdf-mupdf mupdf-tools nsxiv feh thunar xdg-utils shared-mime-info desktop-file-utils`, about 460 MiB. zathura pages through a PDF (`J` and `K`; it reopens a file at the page it was left on), `mutool draw` renders a page headless, `nsxiv -t <dir>` shows thumbnails, `feh --bg-fill <picture>` sets dwm's wallpaper, and Thunar opens a file with its default program.
- **Office** (S03, `ALPINE_PART=office`): `burrow-apk add libreoffice-writer libreoffice-calc font-liberation gnumeric`, about 1 GiB, so give the root room. LibreOffice's first start makes its profile and takes about 25 s on four CPUs (45 s on one); a window then takes 12-15 s. `soffice --headless --convert-to pdf|csv|docx|xlsx` and Gnumeric's `ssconvert` convert without a window. Gnumeric warns of "number format id '42'" in a sheet LibreOffice saved; the sheet is still read.
- **Passwords and keys** (S04, `ALPINE_PART=keys`): `burrow-apk add gnupg pinentry pass keepassxc`. gpg-agent asks for a passphrase through pinentry-curses on the terminal gpg runs in (set `GPG_TTY=$(tty)` there). `burrow-apk export gpg` gives Burrow's git a `gpg.program`; give git a `TMPDIR` in your home, since the container cannot see Burrow's `/tmp`. KeePassXC's copied password clears from the clipboard after 10 s, as on Linux.
- **Files and backup** (S05, `ALPINE_PART=files`): `burrow-apk add rsync restic rclone`. rsync needs an ssh inside the container: copy Burrow's static `dbclient` into your home and pass it with `-e "$HOME/dbclient -i <key>"`. restic's repository and rclone's configuration live in your home as on Linux.
- **Video, sound and drawing** (S06, `ALPINE_PART=media`): `burrow-apk add mpv gimp inkscape ffmpeg alsa-plugins font-dejavu dbus`. mpv plays in a window with `mpv --vo=x11 --ao=alsa <file>`; if the sound breaks up on a busy machine add `--alsa-buffer-time=1000000` (mpv keeps only 85 ms at the card by itself); `alsa-plugins` carries ALSA's `oss` plugin, which `burrow-apk add` points at `/dev/dsp`. It also tells libpulse not to look for a server to start, since Burrow has none. On four CPUs, GIMP 3 and Inkscape with a picture take about 40 s until it is drawn. Both also export without one: `gimp-console -n -i --batch-interpreter=plug-in-script-fu-eval -b '...'` and `inkscape a.svg --export-filename=a.png`.
- **Mail, news and a calendar** (S07, `ALPINE_PART=mail`): `burrow-apk add neomutt msmtp newsboat calcurse thunderbird font-dejavu dbus`. neomutt, newsboat and calcurse run in st (`st -e burrow-apk run neomutt`) with their usual files in your home, which the container shares; neomutt sends through msmtp (`set sendmail="msmtp"`, `~/.msmtprc` with mode 600). Thunderbird is Firefox's engine and gets the same W^X preference from `burrow-apk add` (below); W^X stays on. Only a local account was tested, no IMAP server.
- **Opening a PDF from Thunar:** Alpine's `zathura-pdf-mupdf.desktop` leaves `application/pdf` out of its MimeType, so a PDF has no default program, on Linux as on Burrow. Name zathura once: `mkdir -p ~/.config && burrow-apk run xdg-mime default org.pwmt.zathura.desktop application/pdf`. Thunar and `xdg-open` both read the `~/.config/mimeapps.list` it writes.

The programs, each with what a smoke checked it doing. The size is what `burrow-apk add <program>` installs into an empty container; together they share most of it (the M53 demo's 17 packages from five groups take 1.2 GiB, installed in 43 s on four CPUs from a mirror on the host). The time is from `burrow-apk run` to the program's first mapped window, which may still be filling, on its second start under KVM; the programs were started without a document but for zathura, nsxiv and mpv. Writer's first start took 9.9 s and 20.5 s, Thunderbird's 5.7 s and 13.1 s. Between the two starts each program was killed, not closed, so what it keeps only on a clean exit did not help the second:

| Program | Size | Window after (four CPUs, one) | Checked |
|---|---|---|---|
| zathura, with zathura-pdf-mupdf | 460 MiB | 1.6 s, 5.0 s | pages through a PDF; opened from Thunar |
| mutool (mupdf-tools) | 26 MiB | - | draws a page to PNG, reads a PDF's text |
| nsxiv, feh | 25, 39 MiB | nsxiv 1.2 s, 3.5 s | thumbnails; dwm's wallpaper |
| Thunar | 74 MiB | 1.8 s, 4.7 s | opens a file with its default program |
| LibreOffice Writer, Calc | 983, 995 MiB | Writer 5.9 s, 13.6 s; Calc 2.8 s, 7.8 s | a `.docx` and an `.xlsx` opened, changed, saved; PDF and CSV made |
| Gnumeric | 119 MiB | 2.8 s, 8.3 s | the `.xlsx` opened; `ssconvert` to CSV |
| GnuPG with pinentry, pass | 26, 25 MiB | - | a key, signatures, encryption, git's signed commits; a password kept and read |
| KeePassXC | 358 MiB | 2.1 s, 5.6 s | a database unlocked, a password copied and cleared |
| rsync, restic, rclone | 11, 62, 123 MiB | - | over ssh; backup and restore; WebDAV and an HTTP server |
| mpv | 392 MiB | 1.4 s, 4.3 s | a clip, seen and heard |
| GIMP, Inkscape | 313, 177 MiB | 46 s, 95 s; 1.8 s, 5.1 s | an image shown and exported as JPEG; an SVG shown and exported as PNG |
| neomutt, msmtp | 40, 21 MiB | - | a reply sent over SMTP; a mail with two attachments |
| newsboat, calcurse | 25, 9 MiB | - | a feed fetched and listed; an `.ics` imported |
| Thunderbird | 401 MiB | 4.1 s, 10.2 s | a local Inbox, an HTML message |

## The M53 demo

`make alpine-programs-demo-smoke` (W53-S08) is one story in one container: a line typed into a letter in Writer and saved; its PDF opened from Thunar in zathura; signed with gpg, the passphrase asked by pinentry in st; the letters committed with Burrow's own git, signed by the same key; backed up with restic, one lost and restored; a clip in mpv; the PDF and its signature mailed by neomutt, and compared on the host; and `burrow-apk rm`, after which the root's used space is back where it was.

## The M52 demo

`make alpine-demo-smoke` (W52-S07) runs the whole story on a fresh root: the container, then htop, ristretto, qterminal, mpg123 and Firefox ESR from the host's mirror; htop in st beside Burrow's own btop; ristretto and qterminal tiled in dwm; a tone through mpg123, heard in QEMU's recording; Firefox on the host's page; qterminal exported and started from dmenu; and `burrow-apk rm`, after which the root's used space is back where it was before the packages. `make alpine-smoke` tests each GTK and Qt program, sound and Firefox in more depth.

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
- **No GPU:** Burrow has no GPU driver, so Firefox draws in software, as every X program on Burrow does.
- **`strace -f` of Firefox** stops with a kernel error (BUG-0248, open); `strace` of one process works.

### Chat programs (W60)

```sh
burrow-apk add firefox-esr font-dejavu dbus dunst libnotify
burrow-apk run firefox-esr https://app.slack.com/client
```

`dunst` draws what a page notifies in the desktop's corner; D-Bus starts it when the first notification comes. Without `dunst` and `libnotify` a page is told that its notification could not be shown.

`make chat-smoke` runs a chat page of our own (`tests/smoke/chat/`) that asks of the browser what such programs do: a WebSocket that the server cuts and the page opens again, a service worker, messages kept in IndexedDB over a restart, WebAssembly in a worker, colour emoji (Firefox brings its own), a notification, cut and paste, a file chosen in GTK's dialog, sent and fetched. All of it works on Burrow as it is.

The real services were looked at by hand on 2026-12-31, on a machine with the internet and without an account. None turned Firefox on Burrow away:

| Site | What came up |
|---|---|
| Slack (`slack.com/signin`, `app.slack.com/client`) | the sign-in page; the client's page asks for the workspace |
| Teams (`teams.microsoft.com/v2/`) | its start page; Firefox asks whether `login.microsoftonline.com` may use its cookies there, and waits for Allow |
| Zoom (`app.zoom.us/wc/join`) | the box for a meeting's number |
| Google Meet (`meet.google.com`) | its front page |
| Discord (`discord.com/login`) | the sign-in page with its QR code |

What comes after signing in was not tried: that takes an account.

### Sound in Firefox (W60)

`<audio>`, `<video>` and WebAudio are heard beside whatever else plays; `make browser-sound-smoke` listens to all three. Nothing has to be installed for it: with a Firefox, `burrow-apk` installs PulseAudio, and `burrow-apk run` starts it in the container before the program (`/etc/pulse/burrow.pa`: `/dev/dsp` in and out; its log is `/tmp/pulseaudio.log`). Other programs may use it or go through ALSA to `/dev/dsp` themselves. Firefox could use ALSA too, but does not reliably find a microphone that way (BUG-0336).

### The webcam (W60)

A USB webcam is `/dev/video0` in the container too, whenever it is plugged in: the container has all of Burrow's `/dev` at `/run/burrow-dev`, and `burrow-apk` makes `/dev/video0` to `video3` lead there at each start. Who may open one is decided by the group `camera`, as outside (burrow is in it). Linux gives cameras to `video`; here that group may read the screen, so they have their own. A root disk made before W60 has not the group yet: `su -c 'addgroup -g 98 camera; addgroup burrow camera'`, then log in again. A container made before W60 has to be made again. What takes pictures:

```sh
burrow-apk add v4l-utils ffmpeg mpv
burrow-apk run v4l2-ctl --list-formats-ext
burrow-apk run mpv --vo=x11 --profile=low-latency --untimed av://v4l2:/dev/video0
burrow-apk run ffmpeg -f v4l2 -input_format mjpeg -i /dev/video0 -frames:v 1 -c copy ~/me.jpg
```

`make camera-programs-smoke` tries all of them and `v4l2-compliance` on a Logitech C920 of software.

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
