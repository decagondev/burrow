# The Burrow desktop

Burrow runs an X11 desktop (W16): an X server on `/dev/fb0` (Xorg 21.1 since W32; TinyX's `Xfbdev` before), the dwm window manager, st terminals and the dmenu launcher, all static programs on a FAT disk mounted at `/opt/x11`. This guide is how to use it; [WORKBENCH.md](WORKBENCH.md) is the console workbench underneath, and [PORTING.md](PORTING.md#x11-w16) is how the X stack is built.

## Start it

From the repository, in WSL or Linux:

```sh
make busybox ports doom x11   # once: downloads (pinned) and builds what the desktop needs
make run-desktop              # boots in a QEMU window: your home disk and the X disk
```

At the `burrow>` console:

```text
run /opt/x11/bin/startx       or from busybox sh: startx
```

`startx` starts the server, runs your session script and, when it ends, stops the server; the console comes back as it was. On the ext2 root (`make run-unix`, W25-S05) a user logged in runs it too: it starts the root disk's set-user-id `/usr/bin/Xfbdev` when there is one, and the session script is `~/.xinitrc` (UNIX.md). `make run-desktop` uses the same `burrow-home.img` as `make run-dev`, so your files are the same on both.

## dwm's keys

dwm tiles windows: the newest is the master on the left, the others stack on the right. Alt is dwm's key (`Mod`).

| Keys | What they do |
|---|---|
| Alt+Shift+Enter | a terminal (st running busybox `sh`, in `/home`) |
| Alt+p | dmenu: type part of a program's name, Enter starts it (`doom`, `st`, `xhello`) |
| Alt+j, Alt+k | focus the next, the previous window |
| Alt+Enter | swap the focused window with the master |
| Alt+h, Alt+l | a narrower, a wider master |
| Alt+t, Alt+f, Alt+m | tiled, floating, one window at a time (monocle) |
| Alt+Shift+Space | float the focused window, or tile it again |
| Alt+1 ... Alt+9 | show tag 1-9; Alt+Shift+1-9 moves the focused window there |
| Alt+Shift+c | close the focused window |
| Alt+Shift+q | quit dwm: the session ends, the console comes back |

The screen is whatever mode the boot image asked the firmware for (W21: 1024x768 by default; `make fb-smoke` runs X at 1280x1024 with a padded scanline), and Xfbdev takes its size from `/dev/fb0`, so nothing in the session should assume 1024x768.

Doom asks for a fixed 640x400, so dwm floats it above the tiled windows instead of tiling it. Its keys are Doom's: arrows, Ctrl fires, Space opens doors, Escape is the menu (Quit Game ends it).

## Your session

`startx` runs the first of these it finds: `$HOME/.xinitrc`, `/home/.xinitrc`, `/opt/x11/etc/xinitrc` (which only starts dwm). The starter home disk has a `.xinitrc`:

```sh
cd /home
exec /opt/x11/bin/dwm
```

The session lasts as long as the script, so dwm is last, with `exec`. To start programs with the desktop, put them before it with a trailing `&`, for example `/opt/x11/bin/st -e /bin/busybox sh &`. A home disk made before W16 has no `.xinitrc`; `startx` then uses the default, and you can write one with `vi /home/.xinitrc`.

## Adding programs

dmenu lists every program in `$PATH` (`/opt/x11/bin:/bin`, set by `/opt/x11/x11.env`). A program is an X client if it is a static x86-64 Linux binary linked with Xlib: build it the way `scripts/x11-apps.sh` builds `user/x11/*.c` (the ports' musl cross compiler and the libraries in `~/.cache/burrow-x11/sysroot`), put it in `build/x11-root/bin`, and the next `make` puts it on the X disk. TinyCC on Burrow cannot build X programs yet: the X libraries are not in its sysroot.

## Copy, screenshots, the lock, notifications and the bar (W50)

- **Copy and paste:** select text in st with the mouse (that is PRIMARY; the middle button pastes it), Ctrl+Shift+C copies it to the CLIPBOARD and Ctrl+Shift+V pastes. From a shell, `xclip` and `xsel` read and set either: `xclip -o -selection clipboard`, `printf hi | xclip -selection clipboard`, `xsel -p -o`.
- **Screenshots:** Print saves the screen to `~/shots/<date>.png`; Shift+Print waits for a rectangle dragged with the mouse (Esc cancels). `xshot` does the same from a shell: `xshot file.png`, `xshot -w file.png` for the focused window, `xshot -s file.png` for a region, `xshot -c` to put the PNG on the clipboard instead of a file.
- **Notifications:** with the GTK disk, `startx` runs the session under a D-Bus session bus (`dbus-run-session`), and `notify-send "title" "text"` shows a box at the top right through dunst, started on demand; a left click closes it, a right click closes them all, and `dunstctl` lists, closes and pauses them.
- **The bar:** `slstatus` writes CPU, memory, the root's disk use, eth0's receive rate, the volume and the local date and time into dwm's bar once a second (the default xinitrc starts it; a `~/.xinitrc` of your own should run `slstatus &` before `dwm`).
- **Screen and keys:** `xset r rate 300 40` sets the keyboard's repeat delay and rate, `xset q` shows them; `xrandr` lists the screen's modes. On a graphics card of its own ("On a graphics card" below) `xrandr --output Virtual-1 --mode 1280x720` changes it while programs run; on the firmware's framebuffer there is one mode, set at boot (`VIDEO=`).
- **Locking:** Alt+Shift+L runs `slock`: the screen goes black, turns blue as you type and red after a wrong password; your login password opens it. On an ext2 root `/usr/bin/slock` is set-user-id root to read `/etc/shadow`, then drops to `nobody`; a root made before W50, or the FAT home of `make run-desktop`, has no such copy and cannot check passwords.
- **What is running:** `btop` (on DEVDATA, W51) shows the CPUs, memory, disks and processes in st, or on the screen console with `btop -t`; select a process with the arrow keys and press `k` and Enter to kill it. `burrowfetch` sums up the machine.

## Qt programs in X (W32)

With the Qt disk (`QTDATA` at `/opt/qt`), `qtpad` and `qtdemo` run in X as ordinary windows that dwm tiles: `startx` gives its session `QT_QPA_PLATFORM=xcb`, while on the console the disk's `qt.env` keeps them on `/dev/fb0` (linuxfb). A login's `PATH` has `/opt/qt/bin`, so dmenu lists them. `make qt-x11-smoke` runs both side by side.

## GTK programs (W32)

With the GTK disk (`make gtk`: `build/gtk-data.img`, label `GTKDATA`, mounted at `/opt/gtk`), GTK 3 programs run in X: `gedit` (since W32-S04), `gtk3-widget-factory` and `gtk3-demo` in `/opt/gtk/bin`, which a login's `PATH` has (`/etc/profile` on the ext2 root, which also reads the disk's `gtk.env`), so dmenu lists them there; on the other images, by their full paths. Their settings live in memory (gedit's preferences last only while it runs; since W50 the session has a D-Bus bus for notifications, not for settings), their fonts are DejaVu and Noto ("Fonts and languages" below), and their icons are Adwaita's, drawn from PNGs made at build time. gedit keeps the cursor's place per file in `~/.local/share/gedit`. `make gtk-smoke` shows the widget factory and the demo in dwm, `make gtk-editor-smoke` edits a file in the ext2 home with gedit across a reboot.

A GTK program takes a few seconds to start (gedit about 4 s under KVM, much longer on TCG: its libraries are read from the disk every time); once up, it draws at an ordinary pace. `make gtk-bench` measures both beside the host.

## Everything at once (W32-S06)

`make gtk-demo-smoke` is the M32 demo, and a session you can copy: on the ext2 root (`make run-unix`, with the X, GTK, Qt and net disks), a `~/.xinitrc` of `sh ~/demo.sh &` and `exec dwm`, where `demo.sh` starts the widget factory, st, `qtpad`, NetSurf and gedit one after another, each waiting for the one before (`xfocus -w`). dwm tiles them; NetSurf floats at its fixed size (Alt+Shift+2 sends it to tag 2), Alt+m shows one window at a time and Alt+j moves between them, and Doom from dmenu floats on whichever tag is showing.

## The X server (W32)

Since W32-S01 the server is **Xorg 21.1** with `xf86-video-fbdev` on `/dev/fb0` and `xf86-input-evdev` on the event devices, started by `/opt/x11/bin/X` (which `startx` and the smokes call; it falls back to TinyX's `Xfbdev` on an X disk without Xorg). Its configuration is `/opt/x11/etc/X11/xorg.conf` (`user/x11/xorg/xorg.conf`): Burrow has no udev, so every input is named there, the keyboard (`event0`), the mouse (`event1`) and the tablet (`event2`, absolute); a missing one is logged and skipped. Its log is `/tmp/Xorg.0.log`, its keymaps are compiled by `xkbcomp` from xkeyboard-config's data in `/opt/x11/share/X11/xkb`, and it loads its drivers from `/opt/x11/lib/xorg/modules` through musl's loader. It draws X's classic root weave (`-retro`), as TinyX did.

What that adds over TinyX: **XKB** (the `us` layout with evdev's keycodes; `setxkbmap` is not built yet) and **XInput 2** (`user/x11/xi2test` lists the devices and takes keys and clicks through it), which GTK and Qt's xcb platform use. What Burrow gives Xorg for it: `/sys/class/graphics/fb0` on the platform bus (fbdevhw opens only a framebuffer that is not PCI's; `kernel/cmd/kernel/sysfs.go` is the whole of `/sys`), event devices that take writes (BUG-0095), and evdev's rules for the core keyboard from the start (BUG-0094).

### On a graphics card (W61)

`/opt/x11/bin/X` chooses. Where `/dev/dri/card0` is more than the firmware's framebuffer and the EMUDATA disk is there (Mesa is on it), Xorg uses its `modesetting` driver:

| The card | The driver | OpenGL |
|---|---|---|
| the firmware's framebuffer (`simpledrm`) | `fbdev`, as before | Mesa with the CPU |
| one that only shows (QEMU's `virtio-vga`) | `modesetting`, X draws by itself | Mesa with the CPU |
| one that draws (`virtio-vga-gl`; an Intel chip with the console on its screen, not seen on a real one yet) | `modesetting` with glamor: X draws with the card too | the card, through DRI3; windows are shown by flipping, at the screen's rate |

On a card the pointer is the card's own, and `xrandr` changes the size while programs run; dwm follows. Burrow has no udev, so X hears of a window that QEMU's user drags to another size only when something asks: run `xrandr --output Virtual-1 --auto`. `X_DRIVER=fbdev startx` or `X_DRIVER=modesetting startx` decides by hand. `glxinfo -B` says what draws; `/tmp/Xorg.0.log` says what X chose. Programs in a container draw with the card too ([GRAPHICS.md](GRAPHICS.md), which also says what to do when a picture is wrong).

What is still off:

- **No Xvideo.** MIT-SHM works since W18 (SysV shared memory): Doom draws through it at about three quarters of its fbdev frame rate; programs that do not use it send images through the socket, as before: Doom gets about a third of its fbdev frame rate in a window (`make x11-bench`), still above its 35 tics a second.
- **No XINERAMA.** dmenu says so on start and carries on; one screen is all there is.
- **One display, one screen**, and no display manager; clients connect over the Unix socket `/tmp/.X11-unix/X0` (Burrow has no TCP until W17).
- **Fonts:** the core font `fixed` (and the cursor font), plus DejaVu and, since W56, Noto through Xft and fontconfig for st, dmenu and dwm's bar ("Fonts and languages" below).
- **Input:** under Xorg, the event devices (the keyboard's keymap from XKB); under TinyX, the US keymap read from the console with `KDGKBENT` and the pointer through `/dev/input/mice` (the PS/2 mouse, and since W22 QEMU's tablet as moves; see below).

## Fonts and languages (W56)

Text in most of the world's living scripts, and emoji in colour, show in st, GTK and Qt programs (NetSurf has its own bitmap font). DejaVu draws what it has, as before; the Noto fonts (`scripts/noto.sh`, pinned in `scripts/noto.lock`, 21 MB, OFL) draw the rest. `serif` is Noto Serif. `make x11` and `make qt` copy them; `make fonts` adds them to trees built before W56.

- **Chinese, Japanese and Korean** are an option, 19 MB more on each of the two disks: `make fonts NOTO_CJK=1`, then build the disk images again. `make fonts` without it takes the font off again.
- **st draws one character per cell.** Arabic letters are not joined, Indian and Khmer vowel signs sit in the wrong place, and a flag, a skin tone or the red heart shows as its parts. GTK and Qt programs draw them properly.
- **Your own fonts:** GTK and st read `user/x11/noto.conf` on the X disk (`/opt/x11/etc/fonts/noto.conf`). Qt has no fontconfig here and takes every `.ttf` and `.otf` in `/opt/qt/fonts`.
- **The locale** is `C.UTF-8` for logins and services. A file `/etc/locale.conf` with a line such as `LANG=pt_PT.UTF-8` changes it for the next login; a service can have its own `LANG`. musl has day and month names, date formats and messages in 13 languages (`ls /usr/share/i18n/locales/musl`), but many of the messages are still English upstream: "No such file or directory" is translated only in Czech, European Portuguese, Russian and Serbian. Sorting stays by character code.

`make fonts-smoke` shows one text of 14 scripts, symbols and emoji in st, gedit and qtpad and checks it by pixel.

## Keyboard layouts (W56)

The keyboard is US until `/etc/vconsole.conf` says otherwise. As root:

```sh
echo KEYMAP=de > /etc/vconsole.conf   # the next boot's console, and the next startx
loadkmap < /usr/share/keymaps/de.bmap # the console now
```

- **Names** are X's, for the console and X alike: `gb` (or `uk`), `de`, `fr`, `es`, and `<layout>-<variant>` as in `us-intl` or `de-nodeadkeys`; `ls /usr/share/keymaps` lists about 400, made from X's own by `scripts/keymaps.py`. `XKBLAYOUT` and `XKBVARIANT` in the same file give X another one.
- **In X**, `setxkbmap fr` changes the running session, any of X's layouts included. Greek, Russian and others with no Latin letters are X's only (`setxkbmap us,ru -option grp:alt_shift_toggle`): on the console nobody could log in with them.
- **AltGr** gives a key's third and fourth characters. On the US layout it is a plain Alt, as before.
- **Dead keys** wait for a letter: `´` then `e` is é; before a space they type themselves.
- **Compose** is the Menu key, in every layout, the US one too: Compose `'` `e` is é, `s` `s` ß, `=` `e` €, `-` `L` £, `o` `a` å. The console knows the accents and about 40 signs; X has its whole table.
- **On the console,** Latin, Greek and Cyrillic letters have pictures; other scripts are hollow boxes. Backspace takes a whole character. The kernel's own `burrow>` prompt takes ASCII only.

`make keymap-smoke` types é ß ñ £ € on the console, in st and in gedit and compares the bytes saved. A Qt program drawn straight on the framebuffer, without X, still reads the keyboard as US.

## Sticks, printers and other machines (W56)

- **A USB stick** is mounted at `/mnt` as root's. To save to it from a program, have root mount it as yours: `mount -t exfat -o uid=1000 /dev/uba1 /home/burrow/stick` (UNIX.md; `cat /proc/partitions` names it).
- **Print** (Ctrl+P) in gedit, qtpad and Alpine's programs lists the printers once root has run `printing on` and `printing add` (PRINTING.md).
- **An emoji** in a GTK program: Ctrl+Shift+U, its number (`1f600`), then a space.
- **This desktop from another machine:** `remote-desktop on` (REMOTE_DESKTOP.md, section 7), through a WireGuard tunnel if you like (NETWORKING.md).

`make everyday-demo-smoke` does all of it in one session.

## Sound and the pointer (W22)

`make run-desktop` (and every run target) boots with an AC'97 card and QEMU's virtio tablet. The tablet is an absolute pointer: X's pointer sits where the host's is, with no click into the window to grab it and no Ctrl-Alt-G to let go (`startx` runs `xaccel` first, which turns X's acceleration off so the moves stay exact). `TABLET=0 make run-desktop` leaves only the PS/2 mouse, which needs the grab again.

Sound goes nowhere by default (`RUN_AUDIO ?= none`: the card is there and plays into nothing). To hear it, give QEMU a host backend:

```sh
make run-desktop RUN_AUDIO=pa     # PulseAudio; WSLg provides it on Windows
```

Doom from dmenu then plays its effects. Several programs can play at once; Doom itself has no music.

## What to know

- **While X runs it owns the keyboard and the screen;** the serial terminal you started QEMU from still shows the console's output, so messages from programs started by the session appear there.
- **st sets its title** in dwm's bar from Xlib's locale data on the X disk (`XLOCALEDIR`).
- **If the server does not start,** `startx` prints the end of `/tmp/x.log`, the server's log.

## virtio by default (W23-S07)

The run targets attach their data disks as virtio-blk (`vda`, `vdb`, ... in the log, mounted by label as before) and their network card as virtio-net: both are much faster under QEMU (`make disk-bench`, `make net-bench`). `RUN_DISK_IF=ide` and `NIC=e1000` bring back the IDE disks and the e1000. The boot disk is IDE either way: the BIOS reads it.

## A browser: NetSurf (W24)

`make browser` builds NetSurf onto the NETDATA disk; with that disk attached, run it from a terminal on the desktop:

```text
/opt/net/bin/netsurf http://host:8000/ &          a page from the host (10.0.2.2)
/opt/net/bin/netsurf --ca_bundle=/tmp/ca.pem https://host:8443/
```

It is NetSurf's framebuffer front end in an X window of its own size (`-w 800 -h 600`), with its toolbar, address bar and status line, and NetSurf's own bitmap font (no FreeType yet). It shows HTML and CSS, PNG, GIF, BMP and SVG; JavaScript, JPEG and WebP are off. HTTPS checks certificates against the CA bundle (or `--ca_bundle`), and a bad one gets its "Privacy error" page. Click links with the pointer; type a URL in the address bar after clearing it with End and Backspace: Ctrl does not reach NetSurf through libnsfb's X surface, so Ctrl+U does nothing. PageDown and PageUp scroll.

`make browser-smoke` drives all of that and checks the pixels; `make browser-bench` budgets the first page (laid out about 3.5 s after NetSurf starts, on TCG). Run it from a terminal, from `startx`'s session, or from the console as a background job.
