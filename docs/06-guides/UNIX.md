# Users and permissions

Burrow is a multi-user system (W19): people log in, files have owners and permissions, links work, and an ext2 disk keeps it all. This guide is the short version; [WAVE-19-unix.md](../04-plan/waves/WAVE-19-unix.md) has the details and [POSIX_COVERAGE.md](../02-architecture/POSIX_COVERAGE.md) the rules each call follows.

## Start it

From the repository, in WSL or Linux (it needs e2fsprogs and openssl on the host):

```sh
make busybox           # once: downloads (pinned) and builds busybox, with the login tools
make run-unix          # boots in a QEMU window from a root disk (ext4 since W57), to a login: prompt
```

The first run creates `burrow-root.img` in the repository root (`scripts/mkroot.py`): busybox and a link per applet in `/bin`, `/etc` with two accounts, `/root`, `/home/burrow`. It is git-ignored and `make` never overwrites it; delete it to start again. The kernel mounts it at `/` in the initrd's place because its label is `BURROWROOT`; `/tmp` (mode 1777) and `/dev` stay mounted over it.

| Account | Password | uid | Home |
|---|---|---|---|
| `root` | `root` | 0 | `/root` (0700) |
| `burrow` | `burrow` | 1000 | `/home/burrow` (0700) |

These are a test machine's passwords. Change them with `passwd` once you are in.

## A session

```text
burrow login: burrow
Password:                    (nothing echoes)
$ id                         uid=1000(burrow) gid=1000(burrow) groups=1000(burrow)
$ echo x >> /etc/passwd      -sh: can't create /etc/passwd: Permission denied
$ ln -s /etc/hostname n      a symbolic link; readlink n, cat n
$ su                         root's password; # is root's prompt
# adduser -D alice           a new account (uid 1001, its own group, /home/alice)
# passwd alice               give it a password
# exit                       back to burrow
$ exit                       logged out: the burrow> console; poweroff ends the session
```

Everything is on the disk at once: after a reboot alice logs in, and burrow's home is closed to her (`ls: can't open '/home/burrow': Permission denied`). The tools are busybox's: `id`, `su`, `passwd`, `adduser`/`deluser`, `addgroup`/`delgroup`, `chmod`, `chown`, `chgrp`, `stat`, `ln`, `readlink`.

The manual is on the disk too (W58): `man burrow` is where it starts, `man 2 pledge` shows a system call, `apropos word` looks for one. A root disk made before W58 has none; delete `burrow-root.img` to make a new one. More in [MANUAL.md](MANUAL.md).

## How it works

- **Who you are** is a process's credentials (`kernel/proc/cred.go`): real, effective, saved and file-system user and group ids, and supplementary groups, changed with Linux's rules. busybox is set-user-id root on the root disk; it keeps root only for the applets that need it (`su`, `passwd`) and drops it for the rest.
- **Who may do what** is checked as Linux checks it (`kernel/proc/perm.go`): one class of a file's bits counts (owner, else group, else others); every directory on a path needs search permission; creating and removing need write on the directory, and the sticky bit (`/tmp`) keeps others' files from you. Root passes, except that it too needs an execute bit to run a program.
- **Paths** are walked a component at a time (`vfs.Resolve`): links are followed, `..` after a link goes back to where the link led, and permission is checked on every directory the walk passes, a link's included.
- **Files keep owners** on ext2 (`kernel/fs/ext2`), in `/tmp` (memfs) and on the initrd (tar headers). FAT and exFAT keep none: there root owns every file and every file is 0755, as Linux's vfat shows it. To write to a stick as yourself, have root mount it for you: `mount -t exfat -o uid=1000 /dev/uba1 /home/burrow/stick` (`vfat` for FAT; `gid=`, `umask=`, `fmask=` and `dmask=` too, BUG-0289). NTFS, which is read only, is shown the same way (0555 for a file marked read-only): Windows' owners and access lists are not read.
- **Linux's disks** (W57): ext3 and ext4 volumes are read and written, mounted by their label at boot or with `mount -t ext4 /dev/sda2 /mnt`. **Back up what matters first:** this code is new. After a crash or a power cut such a volume is as it was at the last sync, at most 5 seconds before, and needs no `e2fsck`; what a program wrote with `fsync` is kept whole. A disk that ignores flushes breaks that promise; `dmesg` names one that refuses them. One that was not unmounted cleanly has changes in its journal that the rest of the disk lacks: Burrow puts them in their places, or, on a volume it only reads, reads them from there, and `dmesg` says so. A volume whose journal is damaged, or on another disk, is refused. Encrypted volumes, and those with `bigalloc`, `inline_data` or `casefold`, are refused by name.
- **Logging in**: go-unix.img's kernel arguments say `login`, so the kernel runs `/bin/login` (busybox) on the console before its own `burrow>` prompt; login checks `/etc/shadow` (SHA-512), sets the ids with `setgroups`, `setgid` and `setuid`, and starts the user's shell from `/etc/passwd`. Since W56 a login's `LANG` is `C.UTF-8`, or what `/etc/locale.conf` says (DESKTOP.md, "Fonts and languages"). Since W46-S01 burrow's is `/bin/bash` (bash 5.3, static, on every root `scripts/mkroot.py` makes, with its terminfo in `/usr/share/terminfo`; `/etc/shells` names both shells); root's stays `/bin/sh`, busybox ash, and so does `/bin/sh` itself. bash reads `/etc/profile` at login as ash does and keeps its history in `~/.bash_history`; a root disk made before W46 has no bash: delete `burrow-root.img` to make a new one.

## Outside Burrow

The root disk is an ordinary ext4 image (one made before W57 is ext2 and works as before; `ROOT_FS=ext2 make run-unix` makes a new one so). With QEMU stopped, `debugfs -R "cat /etc/passwd" burrow-root.img` reads a file, `debugfs -R "ls -l /home" burrow-root.img` lists with owners, and `e2fsck -fn burrow-root.img` checks it. `make unix-smoke` types the session above over two boots on a fresh copy and runs those checks.

## Limits

- No journal: after a crash, run `e2fsck -fy burrow-root.img` before the next boot.
- Record locks (`fcntl F_SETLK`) are granted and not kept; nothing on Burrow contends for one yet.
- A program running from the disk must not be rewritten or deleted while it runs (no `ETXTBSY` yet): it reads its pages from the disk as it goes.
- `/dev/shm` is not checked (since W24 a pseudo-terminal belongs to whoever opened it, and ssh gives it to the user); there is no `/proc`, so tools that look there (`ps`, `w`) are not built.

## Time zones and the clock (W50)

Every ext2 root has IANA's zones in `/usr/share/zoneinfo`. `/etc/localtime` links to the machine's zone and `/etc/timezone` names it: `UTC` on a root `mkroot.py` makes unless `--tz Area/City` names another, and `Europe/London` on the sticks (`make usb-all`, `usb-mine`; `USB_TZ` changes it). `tzset` prints the zone; root changes it with `tzset Europe/Paris`, for programs started afterwards. A program may use another zone with `TZ=America/New_York`; musl, Go, Python and ICU read the same files.

The PC's clock keeps UTC. root reads and sets it with busybox `hwclock -r` and `hwclock -u -w` (through `/dev/rtc0`, root's only). To take the time from the network, write the servers into `/etc/ntp.conf` (`server pool.ntp.org`, one line each) and run `svc start ntpd` (or restart): svc's `ntpd` service, with no capability but `CAP_SYS_TIME`, steps the clock, keeps it, and writes it back to the PC's clock, so the next boot starts from it. Without `/etc/ntp.conf` the service is absent.

## Scheduled jobs and old logs (W50)

svc runs busybox `crond`. Each user edits their own jobs with `crontab -e` (or `crontab file`, `crontab -l`, `crontab -r`), five time fields and a command as on Linux, run as that user in local time; `%` in a command is a newline unless written `\%`. busybox has no `at` and no `/etc/cron.d`. root's crontab already runs `logrotate /etc/logrotate.conf` every day at 03:17: `/var/log/messages` is rotated weekly and kept for four weeks, compressed from the second rotation. Rules for other logs go in `/etc/logrotate.d`; `logrotate -f /etc/logrotate.conf` (in root's `/usr/sbin`) rotates now. The audit log keeps its own rotation and must not be listed there.

## Processes and logs (W23)

busybox's process tools read `/proc`: `ps`, `top` (CPU time is counted by the nucleus), `free`, `uptime`, `pidof`, `pgrep`, `pkill`, `killall`, `tty`, `df`, `mount` (it lists; mounting is not served), `fuser` and `lsof`. A process's `/proc/<pid>/fd`, `exe`, `cwd` and `maps` are readable by its own user and root only.

`syslogd` takes the messages programs send to `/dev/log` (`logger`, or `syslog(3)`): `syslogd -O /tmp/messages` writes them to a file (the initrd has no writable `/var`; an ext2 root does), and `syslogd -C16` keeps them in a 16 KiB circular buffer in shared memory, which `logread` prints (`logread -f` follows it).

## Logging in over ssh (W24)

With the NETDATA disk attached (`make net-ports`; `make run-unix` attaches it and forwards host port 2222 to 22), root starts the server:

```text
# /opt/net/bin/dropbear -R          host keys made at the first connection, into /etc/dropbear (0700)
```

then from the host `ssh -p 2222 burrow@localhost` (burrow's password, or a key). Keys go in `~/.ssh/authorized_keys`, which with `~/.ssh` and every directory above must be writable only by its owner: dropbear refuses a file anyone else could change. Each session gets a pseudo-terminal of its own, given to the user (`/dev/pts/N`, mode 0620), a login shell with the user's ids, `/etc/profile`'s `PATH` (W25-S05: `/opt/x11/bin:/bin:/opt/net/bin`), window changes (`stty size`) and `^C`; `exit` returns the shell's status to the host. `ps` shows every user's processes, the console's and the desktop's included. Host keys are made on the machine and never shipped; a fresh root disk makes new ones, so the host's ssh will warn that the key changed.

**The desktop as a user** (W25-S05): the X server must be set-user-id root to start for a user, and the X disk is FAT, which keeps no set-id bits, so when the X disk is built `scripts/mkroot.py --xserver` puts a set-user-id root copy on the root disk at `/usr/bin/Xorg` (mode 4755; `/usr/bin/Xfbdev` before W32), and `/opt/x11/bin/X` prefers it. `/etc/profile` gives every login shell (the console's and ssh's) the variables of the data disks' `x11.env` and `net.env`, and `PATH=/opt/x11/bin:/bin:/opt/net/bin`. So burrow logs in and runs `startx`; dwm, st and NetSurf are burrow's, the server runs with root's effective id. A root disk made before W25 has no X server: delete `burrow-root.img` to make a new one (`make unix-desktop-smoke` shows the session).
