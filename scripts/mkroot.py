#!/usr/bin/env python3
"""mkroot.py - Burrow's ext2 root disk (W19-S06): busybox with a link per
applet in /bin, /etc from the initrd plus passwd, group, shadow and musl's
loader path (W31-S05), /root, /home/burrow, and the mount points /tmp, /dev, /mnt. The volume is made by
mke2fs -d (label BURROWROOT, which the kernel mounts at /), then every
inode gets its owner and mode from here with debugfs, so the image is the
same whoever builds it and wherever the tree lived (WSL's /mnt/c keeps no
modes). Accounts: root (password "root") and burrow (uid 1000, password
"burrow"): a test machine's. W25-S05: with --xserver, a set-user-id root
copy of the X server at /usr/bin/<its name> (Xorg since W32-S01; the X disk is FAT, which keeps
no set-id bits), which startx prefers, so a user can start X; /etc/profile
gives login sessions the data disks' environment files. With --extra DIR
(any number of times), DIR's tree is copied in as well, never replacing
what is already there (busybox's links win), for the all-programs stick
(make usb-all). W40-S10: /etc/group has video (44) and input (97), the
groups of /dev/fb0, /dev/input/* and /dev/uinput, with no members; with
--player burrow is in both, so it runs SDL on the console and a pad (the
user's own stick). W46-S01: when an --extra tree brings bin/bash (the
Makefile's root-lib), burrow's login shell is /bin/bash and /etc/shells
names it; root keeps /bin/sh, busybox ash. W50-S01: when an --extra tree
brings usr/share/zoneinfo, /etc/localtime links to the zone --tz names
(UTC when none is named) and /etc/timezone names it. W57-S07: ROOT_FS=ext4 in
the environment makes an ext4 volume (as mke2fs makes them: extents,
checksums, a journal) instead of an ext2 one. W58-S01: with --man DIR
(scripts/man.sh's output), man, less and the manual (scripts/manpages.py).
Never writes outside a temporary directory and the output image.

Usage: scripts/mkroot.py [--xserver Xorg] [--extra DIR]... [--player] [--tz Area/City] [--man DIR] <busybox> <etc-dir> <out.img> [size]
Docs: docs/06-guides/UNIX.md, docs/04-plan/waves/WAVE-19-unix.md (S06),
docs/04-plan/waves/WAVE-25-speed.md (S05).
"""
import os
import shutil
import subprocess
import sys
import tempfile

import manpages

SBIN = ['/usr/sbin', '/sbin']
SALT = 'burrowsalt'  # fixed: the same image every build
USERS = [  # name, uid, gid, password, home
    ('root', 0, 0, 'root', '/root'),
    ('burrow', 1000, 1000, 'burrow', '/home/burrow'),
]  # and nobody (65534, no password, no shell; etc_files), which Linux systems have (W31-S03),
# and www (80, the same; W38-S06: busybox httpd's user under svc)
SYSTEM_USERS = [('nobody', 65534, '/'), ('www', 80, '/var/www')]
DEVICE_GROUPS = [('video', 44), ('input', 97)]  # W40-S10: kernel/cmd/kernel/initrd.go's gidVideo, gidInput
AUDIO_GROUP = ('audio', 29)  # W60-S04: may record from /dev/dsp (kernel/cmd/kernel/initrd.go's gidAudio); burrow is in it
CAMERA_GROUP = ('camera', 98)  # W60-S07: may use /dev/video0 to 7 (gidCamera); burrow is in it. Not video's, which may read the screen
RENDER_GROUP = ('render', 105)  # W61-S03: may draw with the GPU (/dev/dri/renderD*, gidRender), which shows nobody's screen; burrow is in it
DISK_GROUP = ('disk', 6)  # BUG-0312: kernel/fs/devfs/blocks.go's DiskGID; nobody is in it
SPECIAL = {  # path: (mode, uid, gid)
    'root': (0o040700, 0, 0),
    'home/burrow': (0o040700, 1000, 1000),
    'etc/shadow': (0o100600, 0, 0),
    'bin/busybox': (0o104755, 0, 0),  # set-uid root: su and passwd need it
    'tmp': (0o041777, 0, 0),
    'var/tmp': (0o041777, 0, 0),  # W41-S03: podman stages image layers there
    'etc/dropbear': (0o040700, 0, 0),  # W24-S02: dropbear -R makes its host keys here
    'usr/bin/Xfbdev': (0o104755, 0, 0),  # W25-S05: set-uid root, as TinyX needs to start for a user
    'usr/bin/Xorg': (0o104755, 0, 0),  # W32-S01: the same for Xorg 21.1 (/opt/x11/bin/X prefers it)
    'bin/newuidmap': (0o104755, 0, 0),  # W41-S08: set-uid root, as shadow-utils' helpers are (in /bin: login's PATH)
    'bin/newgidmap': (0o104755, 0, 0),
    'usr/bin/slock': (0o104755, 0, 0),  # W50-S03: set-uid root to read /etc/shadow; it drops to nobody
    'var/spool/cron/crontabs': (0o040700, 0, 0),  # W50-S02: written by the set-uid crontab, read by crond
    'var/spool/cron/crontabs/root': (0o100600, 0, 0),  # W50-S02: root's, with logrotate's daily run
}
# W41-S08: the ids a user may map into its user namespaces through
# newuidmap and newgidmap (rootless podman's), as distributions give them
SUBIDS = 'burrow:100000:65536\n'

# /etc/profile, read by every login shell (the console's login, dropbear's
# sessions): /opt/net holds the NETDATA disk's programs (W24); W25-S05: the
# variables of the data disks' .env files (which the kernel gives programs
# the console starts, but login clears), PATH last so neither file's hides
# the other's programs. W29-S06: the PYDATA disk's python.env too, and
# /opt/python/bin last in PATH when the disk is there; the Qt disk's qt.env
# and /opt/qt/bin the same way (the all-programs stick, make usb-all);
# W30-S01: the GCCDATA disk's gcc.env and /opt/gcc/bin; W31-S01: the
# NODEDATA disk's node.env and /opt/node/bin; W32-S04: the GTKDATA disk's
# gtk.env and /opt/gtk/bin (gedit, the demos, for dmenu too); W34-S01: the
# DEVDATA disk's dev.env and /opt/dev/bin (git; first, so a host's git in
# another disk's bin never wins); W40-S01: the EMUDATA disk's emu.env and
# /opt/emu/bin (SDL's programs and the emulators); W41-S01: the PODDATA
# disk's pod.env and /opt/pod/bin (podman, nft); W41-S09: XDG_RUNTIME_DIR,
# the run directory busybox login makes in /run (login-rundir.patch);
# W43-S01: the GODATA disk's go.env and /opt/go/bin (the go command);
# W45-S01: the JAVADATA (or JAVAMIN) disk's java.env and /opt/java/jdk/bin;
# W45-S06: /opt/java/maven/bin (mvn) when the disk has Maven; W48-S01: the
# DOTNETDATA disk's dotnet.env and /opt/dotnet (the dotnet muxer); W50-S02:
# /usr/sbin (logrotate) for root, as on Linux; W54-S01: the RUSTDATA
# disk's rust.env and /opt/rust/bin (cargo, rustc and cc); W56-S01: LANG,
# C.UTF-8 unless /etc/locale.conf (LANG=pt_PT.UTF-8) names another, and
# where musl finds its messages (scripts/locales.py); W60-S09: a user's own
# ~/.local/bin (what burrow-apk export and webapp write), last.
PROFILE = r'''for f in /opt/x11/x11.env /opt/net/net.env /opt/python/python.env /opt/qt/qt.env /opt/gcc/gcc.env /opt/node/node.env /opt/gtk/gtk.env /opt/dev/dev.env /opt/emu/emu.env /opt/pod/pod.env /opt/go/go.env /opt/java/java.env /opt/dotnet/dotnet.env /opt/rust/rust.env; do
	[ -r "$f" ] || continue
	while IFS= read -r line; do
		case "$line" in
		''|'#'*|PATH=*) ;;
		*=*) export "$line" ;;
		esac
	done < "$f"
done
PATH=/bin:/opt/net/bin
[ -d /opt/x11/bin ] && PATH=/opt/x11/bin:$PATH
[ -d /opt/python/bin ] && PATH=$PATH:/opt/python/bin
[ -d /opt/qt/bin ] && PATH=$PATH:/opt/qt/bin
[ -d /opt/gcc/bin ] && PATH=$PATH:/opt/gcc/bin
[ -d /opt/node/bin ] && PATH=$PATH:/opt/node/bin
[ -d /opt/gtk/bin ] && PATH=$PATH:/opt/gtk/bin
[ -d /opt/emu/bin ] && PATH=$PATH:/opt/emu/bin
[ -d /opt/pod/bin ] && PATH=$PATH:/opt/pod/bin
[ -d /opt/go/bin ] && PATH=$PATH:/opt/go/bin
[ -d /opt/java/jdk/bin ] && PATH=$PATH:/opt/java/jdk/bin
[ -d /opt/java/maven/bin ] && PATH=$PATH:/opt/java/maven/bin
[ -x /opt/dotnet/dotnet ] && PATH=$PATH:/opt/dotnet
[ -d /opt/rust/bin ] && PATH=$PATH:/opt/rust/bin
[ -d /opt/dev/bin ] && PATH=/opt/dev/bin:$PATH
if [ "$(id -u)" = 0 ]; then PATH=$PATH:/usr/sbin; else PATH=$PATH:$HOME/.local/bin; fi
export PATH
if [ -z "$LANG" ]; then
	LANG=C.UTF-8
	[ -r /etc/locale.conf ] && . /etc/locale.conf
	export LANG
fi
export MUSL_LOCPATH=/usr/share/i18n/locales/musl
d=/run/user/$(id -u)
[ -d "$d" ] && [ -O "$d" ] && export XDG_RUNTIME_DIR="$d"
unset d
[ -x /bin/less ] && export PAGER=less MANPAGER='less --use-color -DdC -DuG -Ps[h=help,q=quit]'
'''
# /etc/ld-musl-x86_64.path, where musl's loader looks for shared libraries
# (it replaces the built-in /lib:/usr/local/lib:/usr/lib, so those come
# first). W31-S05: GCCDATA's libstdc++.so.6 and libgcc_s.so.1, which what
# Burrow's g++ links dynamically needs (node-gyp's addons, loaded by
# dlopen with no LD_LIBRARY_PATH); a directory that is not there costs
# nothing. W45-S08: GTKDATA's lib last, where the JDK's AWT dlopens
# libfontconfig.so.1 from (musl looks only in java's own rpath). W48-S01:
# DOTNETDATA's lib before it, where .NET dlopens OpenSSL and ICU from.
LOADER_PATH = '/lib\n/usr/local/lib\n/usr/lib\n/opt/gcc/lib64\n/opt/dotnet/lib\n/opt/gtk/lib\n'


def tool(name):
    for d in os.environ.get('PATH', '').split(':') + SBIN:
        p = os.path.join(d, name)
        if os.access(p, os.X_OK):
            return p
    sys.exit('mkroot: %s not found (install e2fsprogs and openssl)' % name)


def kind(asked='ROOT_FS'):
    """The file system the environment asks for, for mke2fs -t."""
    fs = os.environ.get(asked) or 'ext2'
    if fs not in ('ext2', 'ext3', 'ext4'):
        sys.exit('%s=%s: ext2, ext3 or ext4' % (asked, fs))
    return fs


def crypt(password):
    out = subprocess.run([tool('openssl'), 'passwd', '-6', '-salt', SALT, password],
                         check=True, capture_output=True, text=True)
    return out.stdout.strip()


# W59-S03, BUG-0314: the root's net.conf is read once the root is mounted.
# It says nothing until the owner does: the initrd's addresses, QEMU's,
# would undo an image made for DHCP.
NET_CONF = '''# net.conf - this machine's network cards; see net.conf(5).
# The kernel reads it when it starts. Until a line says otherwise the image's
# own settings hold (DHCP on a real PC). A fixed address:
#
#address 192.168.1.20/24
#gateway 192.168.1.1
#dns     192.168.1.1
'''


def etc_files(etc_src, etc, player=False):
    shutil.copytree(etc_src, etc, dirs_exist_ok=True)
    with open(os.path.join(etc, 'net.conf'), 'w') as f:  # W59-S03: the root's own, not the initrd's
        f.write(NET_CONF)
    with open(os.path.join(etc, 'passwd'), 'w') as f:
        for name, uid, gid, _, home in USERS:
            f.write('%s:x:%d:%d:%s:%s:/bin/sh\n' % (name, uid, gid, name, home))
        for name, uid, home in SYSTEM_USERS:
            f.write('%s:x:%d:%d:%s:%s:/bin/false\n' % (name, uid, uid, name, home))
    for name in ('subuid', 'subgid'):  # W41-S08
        with open(os.path.join(etc, name), 'w') as f:
            f.write(SUBIDS)
    with open(os.path.join(etc, 'group'), 'w') as f:
        for name, _, gid, _, _ in USERS:
            f.write('%s:x:%d:\n' % (name, gid))
        for name, uid, _ in SYSTEM_USERS:
            f.write('%s:x:%d:\n' % (name, uid))
        for name, gid in DEVICE_GROUPS:
            f.write('%s:x:%d:%s\n' % (name, gid, 'burrow' if player else ''))
        f.write('%s:x:%d:\n' % DISK_GROUP)
        f.write('%s:x:%d:burrow\n' % AUDIO_GROUP)
        f.write('%s:x:%d:burrow\n' % CAMERA_GROUP)
        f.write('%s:x:%d:burrow\n' % RENDER_GROUP)
    with open(os.path.join(etc, 'shadow'), 'w') as f:
        for name, _, _, password, _ in USERS:
            f.write('%s:%s:19000:0:99999:7:::\n' % (name, crypt(password)))
        for name, _, _ in SYSTEM_USERS:
            f.write('%s:*:19000:0:99999:7:::\n' % name)  # no password: never logs in
    with open(os.path.join(etc, 'profile'), 'w') as f:
        f.write(PROFILE)
    with open(os.path.join(etc, 'ld-musl-x86_64.path'), 'w') as f:
        f.write(LOADER_PATH)


def merge(src, root):
    """Copy src's tree into root, keeping whatever root already has."""
    for dirpath, dirnames, filenames in os.walk(src):
        rel = os.path.relpath(dirpath, src)
        dest = os.path.normpath(os.path.join(root, rel))
        os.makedirs(dest, exist_ok=True)
        for name in sorted(filenames):
            to = os.path.join(dest, name)
            if not os.path.lexists(to):
                shutil.copy(os.path.join(dirpath, name), to)


def tree(root, busybox, etc_src, xserver, player=False):
    for d in ['bin', 'etc', 'etc/dropbear', 'root', 'home/burrow', 'tmp', 'dev', 'mnt', 'usr/bin',
              'run', 'var/log', 'var/www', 'var/lib/auditshipd', 'var/tmp', 'var/spool/cron/crontabs']:  # W38-S06: what svc's services write
        os.makedirs(os.path.join(root, d))
    with open(os.path.join(root, 'var/www/index.html'), 'w') as f:
        f.write('<html><body><p>svc: httpd serves this page</p></body></html>\n')
    shutil.copy(busybox, os.path.join(root, 'bin/busybox'))
    if xserver:
        shutil.copy(xserver, os.path.join(root, 'usr/bin', os.path.basename(xserver)))
    applets = subprocess.run([busybox, '--list'], check=True, capture_output=True, text=True).stdout.split()
    for a in applets:
        if a != 'busybox':
            os.symlink('busybox', os.path.join(root, 'bin', a))
    # W31-S03: #!/usr/bin/env lines, and programs that spawn it by that path (Node's tests);
    # W45-S03: /usr/bin/uptime, which OpenJDK's GetSystemLoadAverage runs by that path
    for tool in ['env', 'uptime']:
        if tool in applets:
            os.symlink('../../bin/busybox', os.path.join(root, 'usr/bin', tool))
    etc_files(etc_src, os.path.join(root, 'etc'), player)


LOGIN_BASH = ['burrow']  # W46-S01: users whose login shell is bash; root keeps ash for su and the rescue


def login_shells(root):
    """W46-S01: with bash on the root (--extra's bin/bash), burrow logs in to
    it; /etc/shells names both shells. /bin/sh stays busybox ash."""
    shells = ['/bin/sh']
    if os.path.exists(os.path.join(root, 'bin/bash')):
        shells.append('/bin/bash')
        path = os.path.join(root, 'etc/passwd')
        with open(path) as f:
            lines = f.read().splitlines()
        for i, line in enumerate(lines):
            fields = line.split(':')
            if fields[0] in LOGIN_BASH:
                fields[6] = '/bin/bash'
                lines[i] = ':'.join(fields)
        with open(path, 'w') as f:
            f.write('\n'.join(lines) + '\n')
    with open(os.path.join(root, 'etc/shells'), 'w') as f:
        f.write('\n'.join(shells) + '\n')


def localtime(root, zone):
    """W50-S01: /etc/localtime and /etc/timezone for zone, when the root
    has the zones (the Makefile's root-lib); a zone it lacks is an error."""
    zones = os.path.join(root, 'usr/share/zoneinfo')
    if not os.path.isdir(zones):
        if zone != 'UTC':
            sys.exit('mkroot: --tz %s, but no usr/share/zoneinfo in the --extra trees' % zone)
        return
    if zone.startswith('/') or '..' in zone or not os.path.isfile(os.path.join(zones, zone)):
        sys.exit('mkroot: no zone %s in usr/share/zoneinfo' % zone)
    os.symlink('/usr/share/zoneinfo/' + zone, os.path.join(root, 'etc/localtime'))
    with open(os.path.join(root, 'etc/timezone'), 'w') as f:
        f.write(zone + '\n')


def machine_id(root):
    """W50-S04: /etc/machine-id, 32 random hex digits as on Linux, which
    D-Bus reads for the bus's GetMachineId; one per root made."""
    with open(os.path.join(root, 'etc/machine-id'), 'w') as f:
        f.write(os.urandom(16).hex() + '\n')


def program(path):
    with open(path, 'rb') as f:
        head = f.read(4)
    return head == b'\x7fELF' or head[:2] == b'#!'


def debugfs_script(root):
    lines = []
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames.sort()
        for name in sorted(dirnames) + sorted(filenames):
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, root).replace(os.sep, '/')
            if os.path.islink(full):
                mode, uid, gid = None, 0, 0
            elif os.path.isdir(full):
                mode, uid, gid = 0o040755, 0, 0
            else:
                mode, uid, gid = (0o100755 if program(full) else 0o100644), 0, 0
            mode, uid, gid = SPECIAL.get(rel, (mode, uid, gid))
            lines += ['sif /%s uid %d' % (rel, uid), 'sif /%s gid %d' % (rel, gid)]
            if mode is not None:
                lines.append('sif /%s mode 0%o' % (rel, mode))
    return '\n'.join(lines) + '\n'


def main():
    args, xserver, extras, player, zone, man = sys.argv[1:], None, [], False, 'UTC', None
    while args[:1] in (['--xserver'], ['--extra'], ['--player'], ['--tz'], ['--man']):
        if args[0] == '--player':
            player, args = True, args[1:]
            continue
        if args[0] == '--xserver':
            xserver = args[1]
        elif args[0] == '--tz':
            zone = args[1]
        elif args[0] == '--man':
            man = args[1]
        else:
            extras.append(args[1])
        args = args[2:]
    busybox, etc_src, out = args[0], args[1], args[2]
    size = args[3] if len(args) > 3 else '64M'
    work = tempfile.mkdtemp(prefix='burrow-root-')
    try:
        root = os.path.join(work, 'root')
        tree(root, busybox, etc_src, xserver, player)
        for extra in extras:
            merge(extra, root)
        if man:
            manpages.install(root, man)
        login_shells(root)
        localtime(root, zone)
        machine_id(root)
        if os.path.exists(out):
            os.remove(out)
        subprocess.run([tool('mke2fs'), '-q', '-F', '-t', kind(), '-L', 'BURROWROOT', '-E', 'root_owner=0:0',
                        '-d', root, out, size], check=True)
        script = os.path.join(work, 'owners.debugfs')
        with open(script, 'w') as f:
            f.write(debugfs_script(root))
        subprocess.run([tool('debugfs'), '-w', '-f', script, out], check=True, capture_output=True)
        subprocess.run([tool('e2fsck'), '-fn', out], check=True, capture_output=True)
    finally:
        shutil.rmtree(work)


if __name__ == '__main__':
    main()
