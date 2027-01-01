# Burrow on a real PC

Burrow boots from UEFI firmware as well as from a BIOS (W26), and since W27 it drives the devices a PC of the last decade has: interrupts through the I/O APIC and MSI, SATA disks behind AHCI, NVMe disks, and USB keyboards, mice and sticks behind an xHCI controller; since W28 also behind USB hubs, the Intel 82574L network card, HD Audio, and ACPI restart as well as power-off. Two images can go on a USB stick. This guide explains how to make them, how to boot one, and what to send back. Everything here is tested on QEMU's `q35` machine with OVMF and no legacy devices (`make usb-desktop-smoke`, and `make q35-full-smoke`: the stick behind a hub, NVMe, the e1000e, HD Audio, a restart); a real PC is the next test, and your report is how it happens. [WAVE-27-real-pc.md](../04-plan/waves/WAVE-27-real-pc.md) has the design, [WAVE-26-uefi.md](../04-plan/waves/WAVE-26-uefi.md) and [BOOT_PROTOCOL.md](../02-architecture/BOOT_PROTOCOL.md) the UEFI loader.

## Which image

| Image | Make it with | What it needs from the PC | What you get |
|---|---|---|---|
| `build/burrow-initrd-usb.img` (about 100 MiB) | `make busybox doom usb-initrd` | the firmware, the screen and a USB keyboard | the Go console, busybox and Doom, all in the initrd: no disk driver at all. The hardware report is printed on the screen before the prompt. **Try this one first.** |
| `build/burrow-usb.img` (about 260 MiB) | `make busybox x11 net-ports browser uefi-usb` | the above, and the stick read as a disk (USB storage) | a login on an ext4 root from the stick, the X desktop, the network ports. The hardware report is saved in `/var/log/hw.txt`. |
| `build/burrow-all-usb.img` (about 930 MiB; about 1.9 GiB with W30's GCCDATA and PYDYN partitions, added when `make gcc python-dyn` built them: `gcc`, `g++` and `make` at `/opt/gcc`, the dynamic `python3` at `/opt/pydyn`; about 2.1 GiB with W31's NODEDATA partition when `make node` built it: `node`, `npm` and `npx` at `/opt/node`) | `make busybox doom ports x11 net-ports browser python qt usb-all` | the same as `burrow-usb.img` | every program on one stick: the root also holds the initrd's programs, Doom with its WAD (`freedoom` runs it on the console, as root), Lua, TinyCC with its C library, kilo; the X desktop (dwm, st, dmenu, NetSurf, Doom in a window), curl, dropbear, Python 3.14 and the Qt programs (`qtpad`) on their own partitions. `make usb-all-smoke` boots it under OVMF as a PC would and runs a little of each. |

`build/burrow-usb.img` is a GPT disk with these partitions:

| Partition | Label | What it holds |
|---|---|---|
| 1, EFI system partition | `BURROWBOOT` (FAT32) | `\EFI\BOOT\BOOTX64.EFI`, the UEFI loader, plus `\burrow\`: the manifest, the nucleus, the Go kernel, the initrd, the kargs (`login`) and the video request |
| 2 | `BURROWROOT` (ext4 since W57-S07, so a stick pulled out while Burrow writes mounts again; `ROOT_FS=ext2` for the old kind) | a fresh root, made by `scripts/mkroot.py`: busybox, `/etc` with the `root` and `burrow` accounts, the set-user-id X server |
| 3 | `NETDATA` (FAT32) | `/opt/net`: curl, dropbear, NetSurf (when `make net-ports browser` ran) |
| 4 | `X11DATA` (FAT32) | `/opt/x11`: the X server, dwm, st, dmenu (when `make x11` ran) |

`build/burrow-all-usb.img` has the same four, a 512 MiB root with every program, and two more: 5, `PYDATA` (`/opt/python`), and 6, `QTDATA` (`/opt/qt`). Use a stick of 1 GB or more for it, or of 8 GB once every optional port is built (6.0 GB at W56). Doom on the console needs root (`/dev/fb0` is root's): log in as `root` and run `freedoom`, or as `burrow` run `startx` and start `doom` from dmenu (Alt+p).

`build/burrow-initrd-usb.img` has only the first partition; its initrd also holds `/bin/busybox`, `/bin/doom` and `/opt/doom/freedoom1.wad`, and its kargs say `hwreport`.

The kernel reads the partitions of every disk it finds, whatever its interface (IDE, SATA, virtio, NVMe or USB), and mounts each volume by its label (`kernel/block/part`, `kernel/cmd/kernel/bootparts.go`). The boot partition, and any disk's EFI system partition, is named in the log and never mounted. **A FAT32, exFAT (since W56), ext2, ext3 or ext4 (since W57) volume with any other label is mounted at `/mnt`, read-write**, wherever it is: if the PC has an internal disk with such a volume whose data matters, don't run programs that write to `/mnt`. An ext3 or ext4 volume that Linux did not unmount cleanly is changed by the mount itself, which puts its journal's blocks in their places, as Linux would: shut Linux down properly first, never hibernate it. **NTFS volumes, Windows' own, are mounted read-only** (since W56): Burrow has no code that writes one. The largest gets `/mnt` when no other volume did; `mount -t ntfs /dev/<name> <directory>` mounts another (`/var/log/boot.log` names them). A volume locked with BitLocker, files encrypted by Windows and program files that Windows packed (`compact /exe`) are refused, and `/var/log/boot.log` says why. Other file systems are not mounted at all.

Try them in QEMU first. `make run-usb` boots `burrow-usb.img` with OVMF in a window: log in as `burrow` (password `burrow`) and run `startx`. `make usb-desktop-smoke` boots both images the way a modern PC would see them: `q35`, the stick on USB storage, a USB keyboard and mouse, no PS/2. They need the `ovmf` package.

## Write it to a stick

Use a stick of 512 MB or more. **Everything on the stick is erased.**

- **Linux or WSL with the stick passed through:** find the stick's whole-disk device with `lsblk` (for example `/dev/sdb`, not `/dev/sdb1`). Make sure it is the stick, then run:

  ```sh
  sudo dd if=build/burrow-initrd-usb.img of=/dev/sdX bs=4M conv=fsync status=progress
  ```

- **Windows:** use [Rufus](https://rufus.ie) and pick **DD Image mode** when it asks. balenaEtcher also writes the image as it is.
- **Don't use Ventoy.** Ventoy boots an image as a file inside its own partition, so the firmware does start Burrow's loader. But the kernel sees Ventoy's disk, not Burrow's partitions, and finds no root and no data volumes.

The images have no BIOS boot code: their MBR is only GPT's protective one. To boot Burrow on a BIOS-only PC, write `build/go.img` or another BIOS image instead.

## Tested on

- **Lenovo ThinkCentre E73** (Haswell i5-4430S, Intel H81, AMI UEFI 4028e, 4 GiB): boots `burrow-all-usb.img` from a USB stick to `burrow login:`, with the USB keyboard and mouse, Python, Doom and the X desktop (2026-11-22, after BUG-0071 to BUG-0082), and since W36-S04 its Realtek RTL8111 on a home network (2026-11-27: a DHCP lease, pings of the router under 1 ms). No sound then: Burrow tried only the first of its two HD Audio controllers (BUG-0345, mended in W61-S01, to be heard on the E73). One of its USB ports gave the stick transaction errors on every try: if the boot waits for the stick and then finds no root, try another port (a rear one is wired straight to the board).

## Boot it

1. **Turn Secure Boot off** in the firmware's setup. Burrow's loader is not signed, so firmware with Secure Boot on refuses to run it. Leave the setup's other options as they are.
2. Open the firmware's one-time boot menu (often F12, F11, F8 or Esc while the maker's logo shows) and choose the stick. It may be listed as "UEFI: <stick name>". The loader is `\EFI\BOOT\BOOTX64.EFI`, the path firmware tries for removable disks, so no boot entry is needed.

## What to expect

Everything below appears on the screen as well as on COM1. Most PCs have no serial port, so the screen is the report.

1. **The loader's lines:** first `Burrow: UEFI loader` and a `Burrow: ...` line for each step that can take a while (claiming memory, reading the manifest and each file from the stick with its size, starting the screen), printed through the firmware; then `[efi] ...`, the firmware's memory map, the ACPI tables, each payload's CRC and the screen's mode through GOP. Since W51 the sticks ask for the monitor's own size: the loader reads the size from the monitor's EDID through GOP, and if there is none it keeps the firmware's mode, which real firmware sets to the panel's (images built with a fixed `VIDEO=` ask for that size, and keep the firmware's mode when the screen does not offer it). If it stops here with `[efi] PANIC: the firmware owns ...`, that firmware keeps a page Burrow needs at a fixed address (PIT-94); since BUG-0072 `boot_info` moves on its own, and the loader prints what owns the AP trampoline's page and the nucleus's 1-4 MiB before it stops, so one photo shows everything. Since BUG-0071 a stop before the loader's own screen console starts shows `Burrow's loader stopped. Its last lines:` and those lines through the firmware's console; a photo of that screen is the report.
2. **The nucleus's lines:** `[nucleus] ... ok` for each part, among them `[nucleus] irq: i/o apic ...` with the interrupt routes the ACPI tables gave, the CPUs coming online, and `BURROW:NUCLEUS:OK`. A crash here leaves `[trap] ...` or `PANIC` and the registers on the screen. If only one CPU starts, `smp: the other CPUs stay off: ...` says why (BUG-0074). If the Go kernel dies before its own console starts, the screen is cleared and shows its last output (`--- the Go kernel's last output ---`: a Go panic and its goroutines) above the nucleus's `PANIC` line (BUG-0073).
3. **The Go kernel:** the drivers' lines (`[xhci] INFO: port N: ...` for each USB device, `[ahci]`, `[nvme]`), the volumes it mounted, then the hardware report (the initrd stick) and the prompt: `burrow>` on the initrd stick, `burrow login:` on the full one.

The console's `hw` command prints the hardware report again at any time; `irqs` lists every interrupt line and how many interrupts each driver took.

What Burrow drives, and what it does not yet:

| A real PC has | Burrow since W27 |
|---|---|
| The I/O APIC, MSI and MSI-X | yes: the ISA lines through the I/O APIC (the MADT's overrides), PCI devices by MSI-X or MSI where they have it |
| A USB keyboard and mouse (xHCI) | yes: HID boot protocol, on the xHCI's root ports or behind USB 2 hubs (W28-S02: a monitor's, a dock's or a keyboard's own ports; five tiers); a USB 3 hub's devices are found through its USB 2 half |
| The stick, a USB disk | yes: USB mass storage (bulk-only, SCSI), `uba`, `ubb`, ... |
| SATA through AHCI, NVMe | yes: `sda`.., `nvme0n1`.., their FAT32, exFAT, ext2, ext3, ext4 (W57) and NTFS (read-only) volumes mounted (see above) |
| PS/2, IDE | yes, as before |
| An Intel 82540EM or 82574L network card | yes (W28-S01): `eth0`; the 82574L is the e1000e |
| A Realtek RTL8111/8168 or RTL8169 network card | yes since W36-S04 (the E73's RTL8111, 2026-11-27): `eth0` (driver `r8169`), on MSI; the all-programs stick asks for its address by DHCP |
| An Intel I210/I219 or Wi-Fi network card | no: the report lists it as "no driver" |
| HD Audio | yes (W28-S03): every controller is tried and the first codec that can be heard plays (W61-S01); headphones in their socket silence the speakers, and a microphone plugged in is taken before a built-in one (W60-S04, W61-S01); the report names the codec, the path and every node; a monitor's speakers over HDMI or DisplayPort from Intel's graphics (W61-S09, not heard on a real one yet) |
| Power off and restart | yes (W28-S04): `poweroff` through ACPI S5 (ACPI mode switched on first, `\_S5` from the DSDT or an SSDT); `reboot` tries the FADT's reset register, then port 0xCF9, then the keyboard controller, then a triple fault, each said on the screen first; `reboot cf9`, `reboot kbc` or `reboot triple` starts further down when one hangs |
| A GPU | Intel's of the sixth to tenth generation, and the fourth on paper (below); any other: the firmware's framebuffer (GOP) |

### Your screen, scrollback and boot logs (W51)

- **The screen's size** is the monitor's own (above). The console's font is drawn at twice its size, and larger on very wide screens (three times from 3840 pixels across); kargs `fontscale=1` or `fontscale=3` choose another scale.
- **Scrollback:** Shift+PageUp and Shift+PageDown scroll the console through the last 2,000 lines that went off its top; any other key returns to the bottom.
- **Boot logs:** every boot's lines, from the nucleus's first to the power-off or restart, are in `/var/log/boot.log` on the root, and the four boots before it in `boot.log.1` to `boot.log.4`. After a crash and a restart, `boot.log.1` is the boot that crashed: copy it to a USB stick or another disk and send it with the photo. kargs `bootlog=off` turns it off. The Go console's `dmesg` prints this boot's lines; a login's shell has no `dmesg`, read the file.
- **burrowfetch** prints the machine in one screen: the CPU, memory, disks, the screen's size, the kernel's wave and commit.

### The Realtek card (W36-S04)

Most desktop boards, the E73 among them, have a Realtek RTL8111/8168. QEMU has no model of it, so its driver (`kernel/drivers/r8169`) was tested against a fake card first; its first real run, on the E73 behind a home router, took a DHCP lease and answered pings at under 1 ms with no frame dropped (2026-11-27). `burrow-all-usb.img` boots with kargs `login net=dhcp`, so plug the PC into a network with a DHCP server (a home router) before it boots. Look for, on the screen or in `/var/log/boot.log`:

- `[r8169] INFO: eth0: RTL8111/8168 xid 0x..., <MAC>, link up, 1000 Mb/s full duplex, phy ocp, msi ..., 64-entry rings`: the card started. The XID names the chip's version (0x4c0 is an 8168G, 0x541 an 8168H). `phy mii` or `phy ocp` is the way the driver found the PHY; `phy none` means neither answered, and the link is whatever the firmware left. A link that says `down` here may still come up a moment later, once autonegotiation ends.
- `[net] INFO: eth0 dhcp <address> via <gateway>, lease ...`: frames went out and came back. Without an answer in about 8 s the kernel says so and uses QEMU's fixed addresses, which no real network routes.
- `net` on the console shows the counters (frames sent and received, drops); `hw` names the card's driver and XID.

Then, logged in: `ping -c 3 <gateway>`, and `wget -O - http://example.com/` if the network reaches the internet. A photo of the `[r8169]` line and of `net` is the report, working or not.

### Sound (W61-S01)

No test can hear a PC's own speakers. Log in as root on the full stick, with nothing in the sockets at first.

1. `grep dsp /var/log/boot.log`: a line `/dev/dsp: codec 0 ..., pin 27 (speaker) <- ...` names what plays. Another controller that was `passed over` is as it should be: it belongs to the monitor's cable.
2. `tone 440 10000` plays ten seconds. Listen at the PC's own speaker, if it has one, then in each socket with headphones, the green one at the back first. Plug them in while it plays: the sound should move within a second.
3. With a microphone: `rec /tmp/a.wav 5` and speak. Its last line has the loudest sample (`peak`): some thousands is a voice, under 50 is silence.
4. `cp /var/log/hw.txt /opt/x11/; cp /var/log/boot.log /opt/x11/; sync`, then `poweroff`. In Windows the stick's `X11DATA` drive has the two files (its other partitions Windows cannot read; do not let it format them).

Send back: the two files, and for each socket whether it was heard. If nothing was, the files are enough to work out why.

### Intel's graphics (W61)

OpenGL is drawn by the chip on a PC with an Intel processor of the sixth to tenth generation (Gen9), and, so far only on paper, of the fourth (Haswell, as in the E73): that half has passed its tests against a made-up chip and **has not been run on a real one**.

The screen is the chip's too (W61-S09) when the firmware put the console on it. Burrow never sets a mode: it takes over the one that is there and only changes which picture is read, at the moment the screen begins a new one, so nothing tears. **This too has met no real screen yet**; the test box's chip has none. What to look for in `/var/log/boot.log`:

- `[i915] INFO: screen: pipe A, port B (HDMI), 1920x1080 at 60 Hz, monitor "..."`: taken over. `the screen stays the firmware's: ...` says why not, and then everything works as before W61, with pictures copied by the CPU.
- `[i915] INFO: the monitor takes sound: ...` and `[hdaudio] INFO: /dev/dsp1: codec 0 80862807 (Haswell), monitor ..., HDMI, 48000 Hz`, or `no sound in the monitor: ...` with the reason. `OSS_AUDIODEV` or a program's own option chooses `/dev/dsp1`; it also stands in for `/dev/dsp` while the PC's sockets are all empty and it has no speaker of its own.

A monitor exchanged or plugged in later is not noticed, a second one shows the same picture if the firmware had it so, and only Haswell's screen has a cursor drawn by the chip. If the screen goes wrong, build the image with kargs `off=i915.screen` (the chip still draws) or `off=i915`.

On Haswell, one thing is weaker than a program might expect. All programs share one address space on the chip, so one that is allowed to use the chip (the group `render`) and guesses an address can read or change what another is drawing. What a program leaves in the chip's registers and caches is not cleared for the next one either. Don't give people who should not see each other's windows the group `render` on such a PC. On Gen9 every program has an address space of its own.

### The DATATOM demos, before and after W36

The same AMD Athlon 200GE (2 cores, 4 threads, 16 GB) ran the demo stick's `run-all.sh` on 2026-11-25 and again on 2026-11-27 with W36's `burrow-all-usb.img`:

| Demo | 2026-11-25 | 2026-11-27 |
|---|---|---|
| Node's AES-256-GCM | 112 MiB/s | 420 MiB/s (the host 635) |
| Node's 4 workers against the main thread | 1.35x | 1.46x |
| Python's pool, 2 million points | 0.41x | 0.44x (Linux 0.35x with the same build) |
| Python's pool, 20 million points | not run | 2.08x (8.58 s, 4.12 s) |
| `tinyhttpd`, a fork per request | 937 a second | 1115 a second |
| `primes` on 4 threads | 1.51x | 1.01x (two busy threads on one core's hyperthreads, BUG-0127) |
| 300 forks | 5510 a second | 5622 a second |
| Single-thread work (primes, mandelbrot, matmul, hashes) | | the same |
| 64 MiB written to the FAT stick | 0.5 MiB/s | 0.4 MiB/s (FAT writes are slow: BACKLOG E33) |

`smpdiag.sh` on the stick showed four processes using all four CPUs at once, and nothing busy at idle.
With BUG-0127 fixed (2026-11-28) the Athlon prints `smp: 2 threads a core`
at start-up and `primes` on four threads is 2x again: its two busy threads
now run on different cores.

### A phone's tethering (W42-S07)

M42's real proof: the E73 with no network cable, online through an Android phone on USB. `burrow-all-usb.img` asks for its address by DHCP on every card; a phone's tethering is a USB network card in RNDIS (most Android phones), CDC-NCM (some newer ones) or CDC-ECM, and Burrow drives all three. Boot the stick with no cable in the Realtek port, plug the phone into a USB port (if one port shows nothing, try one of the other colour), and turn on *USB tethering* in the phone's settings (Network, Hotspot and tethering). Expect:

- `[xhci] INFO: eth1: rndis, MAC ..., MTU 1500` (or `cdc-ncm`, `cdc-ecm`) and a `port ...:` line naming the phone and the configuration chosen; the Realtek card is eth0 with no link.
- `[net] INFO: eth1 dhcp 192.168.x.y/24 via 192.168.x.z, lease ...`, `default route through eth1` and `resolv.conf from eth1: [...]` (the phone's own DNS server).

Then, logged in as burrow: `ip route` and `cat /etc/resolv.conf`; `wget -O /dev/null https://github.com/`; `git clone https://github.com/<a small repository>`; `python3 -m venv v && v/bin/pip install requests`; `mkdir a && cd a && npm init -y && npm install semver`; `dbclient user@<another machine on the home network>`; a long download timed (`time wget -O /dev/null <a big file>`); then pull the phone out (`no default route`), plug it in again and turn tethering on again (eth1, perhaps a new subnet), and `git -C <the clone> fetch`; finally plug the cable in (`default route through eth0`).

Send back: the phone's make, model and Android version; photos of the `[xhci]` and `[net]` lines (`/var/log/boot.log` has them too) and of each command's end; the long download's speed. A phone that shows no `eth1` line: a photo of `hw`'s USB part, which names the phone's interfaces (`02.06.00`, `e0.01.03` and so on).

### A remote desktop (W49-S04)

M49's real proof: the E73 on the home network shows a Windows PC's desktop over RDP. `make rdp usb-all` puts FreeRDP on the stick's `EMUDATA` partition (`/opt/emu`, in a login's `PATH`). On the Windows PC (Pro or Enterprise: Home has no RDP server), turn on *Remote Desktop* in Settings, System, Remote Desktop, and note the PC's name or address. Then on the E73, logged in as burrow:

- **In X:** `startx`, open st (Alt+Shift+Return) and run `xfreerdp /v:<the PC> /u:<your Windows user> /dynamic-resolution +clipboard /drive:home,$HOME`. It asks for the password, and the first time also whether to trust the PC's certificate: answer Y once you have checked its fingerprint. Then: type and click in it; copy text on one side and paste it on the other; open `home` under *This PC* on Windows and copy a file both ways; open another st beside it (Alt+Shift+Return) and watch Windows resize its desktop to the tile. The E73's own sound does not work yet, so leave `/sound` out there.
- **On the console, no X:** `/dev/fb0` and the input devices are root's and the `video` and `input` groups', so log in as root (or use `make usb-mine`'s stick, where burrow is in both) and run `sdl-freerdp /v:<the PC> /u:<your Windows user> /f`. Ctrl+Alt+Enter leaves full screen; closing the session ends it.

Send back: the Windows PC's edition; photos of each step (the session in dwm, the pasted text, the copied files, the resized desktop, the console session); and `~/.config/freerdp`'s absence of anything you did not mean to keep (FreeRDP remembers the certificate there, never the password).

### Burrow's desktop from Windows (W56-S06)

The one part of `make remote-smoke` no test can do: Windows' own client. As root on Burrow, `remote-desktop on --headless`, a password, then `remote-desktop status`. On Windows, Remote Desktop Connection to the PC's address (or `localhost:3390` for `make run-unix`), user `burrow`. Check the certificate's thumbprint, that dwm shows, and that Alt+Shift+Return opens a terminal that takes typing.

Send back: a photo or screenshot; on failure, the message Windows gives and Burrow's `/run/svc.d/log` (with `svc` at boot, `grep remote-rdp /var/log/messages`).

### A real printer (W56-S07)

As root on Burrow: `printing on`, `printing add office <the printer's address>` (its own network menu shows it), then `echo hello | lp` and `lp` of a PDF with colours; on a printer that prints both sides, also `lp -o sides=two-sided-long-edge` of a PDF of three pages.

Send back: the printer's make and model, a photo of the pages (is the second side the right way up?), and on failure `lpstat -t` and `/var/log/cups/error_log`.

### A PC's own Linux disk (W57)

`make ext4-interop` checks Burrow against Linux's driver on images; this is the same on a real disk. **Back up what matters on it first:** the code is new.

1. In Linux, note a few sums (`sha256sum /etc/passwd ...` and some large files), then shut it down with `poweroff`; do not hibernate.
2. Boot the stick and log in as root. `grep ext /var/log/boot.log` names every volume, how it is mounted or why it is not. The first with an unknown label is at `/mnt`; `mount -t ext4 /dev/<name> <directory>` mounts another.
3. **Read only, first:** `mount -o remount,ro /mnt`, then compare the sums and walk the tree (`find /mnt | wc -l`).
4. If all of that is right and you want to go on: `mount -o remount,rw /mnt`, make a folder of its own there, copy some files into it, note their sums, and `poweroff`.
5. From another Linux, or a live stick, with the volume not mounted: `e2fsck -fn /dev/<name>` must find nothing. Then boot the disk and compare the sums of the copies.

Send back: `/var/log/boot.log` (or `/var/log/hw.txt`), and `e2fsck`'s output if it finds anything.

### The ThinkCentre E73's second sitting (W61)

The first time Burrow drives a Haswell's graphics. Half an hour, with the monitor the PC always has; if that one has speakers, the better. The stick is written anew from `burrow-all-usb.img`. Nothing touches the PC's own disks unless you mount them.

1. **Boot it.** If the screen goes black or to stripes before `login:` and stays so for two minutes, take a photo, switch off, and write the other image (`burrow-all-usb-safe.img`, made with `make usb-all USB_KARGS=off=i915.screen`: the chip draws, the firmware keeps the screen). If that one is no better, stop here and send the photos.
2. **Log in as root (password `root`), then:** `grep 'i915\|drm\|hda' /var/log/boot.log`. A photo.
3. **The chip by itself:** `gltest file /tmp/a.ppm; GBM_ALWAYS_SOFTWARE=1 gltest file /tmp/b.ppm; gltest same /tmp/a.ppm /tmp/b.ppm`, then `gltest rate 5 1920 1080` and the same with `GBM_ALWAYS_SOFTWARE=1` before it.
4. **The screen:** `gltest spin 600`. A ring turns for ten seconds (about a minute if the processor draws it, which is worth telling): does it tear, flicker or show stripes?
5. **The desktop:** `exit` leaves root's shell for the `burrow>` prompt; `run /bin/login` there asks for a login again. Log in as `burrow` (password `burrow`), `startx`, open st (Alt+Shift+Return): `glxinfo -B`, then `glxgears`, and move its window about. Then quit dwm (Alt+Shift+Q): is the console back?
6. **The monitor's sound**, if it has any: `OSS_AUDIODEV=/dev/dsp1 tone 440 5000`. Is the note heard there? `ls /dev/dsp*` shows whether there is a second device at all.
7. `exit`, `run /bin/login`, and as root: `cp /var/log/hw.txt /var/log/boot.log /opt/x11/; sync; poweroff`.

Send back the two files from the stick's `X11DATA` drive, the photos, and what you saw at 4, 5 and 6.

## What to send back

1. **A photo of the screen** where it stopped, or of the hardware report (the initrd stick prints it before `burrow>`; type `hw` to see it again, and scroll with the photo in parts if it is long).
2. From the full stick, if it booted: **the file `/var/log/hw.txt`** on its `BURROWROOT` partition (any Linux can read the ext4 volume), or a photo of `hw`'s output.
3. The PC's make and model, and the firmware's version if the setup shows it.

The report names the firmware, the CPUs, the interrupt controller, every PCI function with its driver or "no driver", every USB device and controller, the disks, the mounts and each interrupt line's count. Lines that matter most when something failed are `[efi] PANIC`, `[trap]` or `PANIC`, the last `[nucleus]` line, `[xhci] WARN` lines (a port that did not enumerate), and the report's "no driver" lines.
