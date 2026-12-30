"""man_sources.py - where the programs' own manual pages come from (W58-S07),
for scripts/man-brand.py. SOURCES[disk] is a list of
    (name, licence, tree whose name ends in the version, page globs, also)
with globs below ~/.cache (or build/ for BUILD/...); of the pages found, those
stay that a program on the disk is named after, or that `also` matches. A page
glob may be `!name`: a function in man_made.py that makes the pages. ALIASES
are other names of a program with a page; NO_PAGE says why a program has none,
and man-brand.py and manpages.py stop at a program that is in neither.
Licences were read in the sources on 2026-12-30. GFDL: such a page ships word
for word, with gfdl(7) on the same disk; every other licence here lets a page
be changed if it says so, which man-brand.py's comment and colophon do.
Never holds a page's text itself, but for the short NOTES.
Docs: docs/04-plan/waves/WAVE-58-manual.md (S07), docs/06-guides/PORTING.md.
"""
GPL, GFDL, MIT, BSD, APACHE = 'GPL', 'GFDL', 'MIT', 'BSD', 'Apache-2.0'
DEV, GCC, X11, GTK, EMU, POD, NET = ('burrow-' + d for d in ('dev', 'gcc', 'x11', 'gtk', 'emu', 'pod', 'net'))
OWN = "one of Burrow's own demonstrations or tests"
HELP = 'has no manual page; %s explains it'
DOCBOOK = "its page is in DocBook, which Burrow's build cannot turn into one; --help explains it"

SOURCES = {
    'root': [
        ('bash', GPL, DEV + '/build/bash/bash-*', [DEV + '/build/bash/bash-*/doc/bash.1'], ''),
        ('logrotate', GPL, 'burrow-logrotate/build/logrotate-*',
         ['burrow-logrotate/build/logrotate-*/logrotate.8', 'burrow-logrotate/build/logrotate-*/logrotate.conf.5'], r'logrotate\.conf'),
        ('slock', MIT, X11 + '/src/slock-*', [X11 + '/src/slock-*/slock.1'], ''),
        ('shadow', BSD, POD + '/build/shadow-*', [POD + '/build/shadow-*/man/man1/new[ug]idmap.1'], ''),
        ('busybox', GPL, 'burrow-busybox/src/busybox-*', ['!busybox'], '.*'),
    ],
    'x11': [
        ('dwm', MIT, X11 + '/src/dwm-*', [X11 + '/src/dwm-*/dwm.1'], ''),
        ('st', MIT, X11 + '/src/st-*', [X11 + '/src/st-*/st.1'], ''),
        ('dmenu', MIT, X11 + '/src/dmenu-*', [X11 + '/src/dmenu-*/*.1'], ''),
        ('slock', MIT, X11 + '/src/slock-*', [X11 + '/src/slock-*/slock.1'], ''),
        ('slstatus', 'ISC', X11 + '/src/slstatus-*', [X11 + '/src/slstatus-*/slstatus.1'], ''),
        ('xclip', GPL, X11 + '/src/xclip-*', [X11 + '/src/xclip-*/xclip.1'], ''),
        ('xsel', MIT, X11 + '/src/xsel-*', [X11 + '/src/xsel-*/xsel.1x'], ''),
        ('xrandr', MIT, X11 + '/src/xrandr-*', [X11 + '/src/xrandr-*/man/xrandr.man'], ''),
        ('xset', MIT, X11 + '/src/xset-*', [X11 + '/src/xset-*/man/xset.man'], ''),
        ('setxkbmap', MIT, X11 + '/src/setxkbmap-*', [X11 + '/src/setxkbmap-*/man/setxkbmap.man'], ''),
        ('xkbcomp', MIT, GTK + '/src/xkbcomp-*', [GTK + '/build/xkbcomp/man/xkbcomp.1'], ''),
        ('xorg-server', MIT, GTK + '/src/xorg-server-*',
         [GTK + '/build/xserver/hw/xfree86/Xorg.1', GTK + '/build/xserver/hw/xfree86/xorg.conf.5',
          GTK + '/build/xserver/Xserver.1', GTK + '/build/xserver-xvfb/hw/vfb/Xvfb.1'], r'xorg\.conf|Xserver'),
    ],
    'dev': [
        ('coreutils', GPL, DEV + '/src/coreutils-*', [DEV + '/build/gnu-coreutils/man/*.1'], ''),
        ('diffutils', GPL, DEV + '/src/diffutils-*', [DEV + '/src/diffutils-*/man/*.1'], ''),
        ('findutils', GPL, DEV + '/src/findutils-*',
         [DEV + '/src/findutils-*/%s.1' % p for p in ('find/find', 'xargs/xargs', 'locate/locate', 'locate/updatedb')], ''),
        ('gawk', GPL, DEV + '/src/gawk-*', [DEV + '/src/gawk-*/doc/gawk.1'], ''),
        ('grep', GPL, DEV + '/src/grep-*', [DEV + '/build/gnu-grep/doc/grep.1'], ''),
        ('sed', GPL, DEV + '/src/sed-*', [DEV + '/src/sed-*/doc/sed.1'], ''),
        ('tar', GPL, DEV + '/src/tar-*', [DEV + '/src/tar-*/doc/tar.1'], ''),
        ('gzip', GPL, DEV + '/src/gzip-*', [DEV + '/src/gzip-*/*.1'], ''),
        ('patch', GPL, DEV + '/src/patch-*', [DEV + '/build/gnu-stage/opt/dev/share/man/man1/patch.1'], ''),
        ('git', GPL, DEV + '/src/git-*', ['!git'], 'git.*|scalar'),
        ('neovim', APACHE, DEV + '/src/neovim-*', [DEV + '/src/neovim-*/src/man/nvim.1'], ''),
        ('tmux', 'ISC', DEV + '/src/tmux-*', [DEV + '/src/tmux-*/tmux.1'], ''),
        ('less', GPL, DEV + '/src/less-668', [DEV + '/build/tmux-sys/share/man/man1/less.1'], ''),
        ('fzf', MIT, DEV + '/src/fzf-*', [DEV + '/src/fzf-*/man/man1/fzf.1'], ''),
        ('ripgrep', MIT, DEV + '/src/ripgrep-*', ['!ripgrep'], ''),
        ('fd', MIT, DEV + '/src/fd-*', [DEV + '/src/fd-*/doc/fd.1'], ''),
        ('strace', 'LGPL', DEV + '/src/strace-*', [DEV + '/build/strace/doc/strace.1'], ''),
        ('util-linux', GPL, DEV + '/src/util-linux-*',
         [DEV + '/src/util-linux-*/misc-utils/%s.8' % p for p in ('lsblk', 'blkid', 'findmnt')], ''),
        ('gdb', GFDL, DEV + '/src/gdb-*',
         [DEV + '/src/gdb-*/gdb/doc/%s' % p for p in ('gdb.1', 'gdbserver.1', 'gdbinit.5')], 'gdbinit'),
        ('gcc', GFDL, GCC + '/src/gcc-*', [GCC + '/src/gcc-*/gcc/doc/gfdl.7'], 'gfdl'),
    ],
    'gcc': [
        ('gcc', GFDL, GCC + '/src/gcc-*',
         [GCC + '/build/stage/opt/gcc/share/man/man1/%s.1' % p for p in ('gcc', 'cpp', 'gcov', 'gcov-dump', 'gcov-tool')] +
         [GCC + '/src/gcc-*/gcc/doc/%s.7' % p for p in ('gfdl', 'gpl', 'fsf-funding')], 'cpp|gfdl|gpl|fsf-funding'),
        ('make', GPL, GCC + '/src/make-*', [GCC + '/src/make-*/doc/make.1'], ''),
        ('binutils', GFDL, GCC + '/src/binutils-*', [GCC + '/build/stage/opt/gcc/share/man/man1/*.1'], ''),
    ],
    'net': [
        ('curl', 'curl', NET + '/src/curl-*', ['!curl'], ''),
        ('dropbear', MIT, NET + '/src/dropbear-*', [NET + '/src/dropbear-*/manpages/*.[18]'], ''),
        ('wireguard-tools', GPL, NET + '/src/wireguard-tools-*', [NET + '/src/wireguard-tools-*/src/man/wg.8'], ''),
        ('netsurf', GPL, NET + '/src/netsurf-all-*', ['!netsurf'], ''),
    ],
    'pod': [
        ('podman', APACHE, POD + '/src/podman-*', ['!podman'], 'podman.*|quadlet'),
        ('nftables', 'GPL and CC BY-SA 4.0', POD + '/src/nftables-*', [POD + '/src/nftables-*/doc/nft.8'], ''),
    ],
    'gtk': [
        ('dunst', BSD, GTK + '/src/dunst-*', ['!dunst'], 'dunst'),
        ('geany', GPL, GTK + '/src/geany-*', [GTK + '/src/geany-*/doc/geany.1'], ''),
        ('gedit', GPL, GTK + '/src/gedit-*', [GTK + '/src/gedit-*/data/gedit.1'], ''),
    ],
    'emu': [
        ('cups', APACHE, EMU + '/src/cups-*', [EMU + '/build/emu-cups/man/*.[158]'], r'(cupsd|printers|client)\.conf'),
        ('amiberry', GPL, EMU + '/src/amiberry-*', [EMU + '/src/amiberry-*/packaging/linux/man/amiberry.1.gz'], ''),
        ('dosbox-staging', GPL, EMU + '/src/dosbox-staging-*', [EMU + '/src/dosbox-staging-*/docs/dosbox.1'], ''),
        ('scummvm', GPL, EMU + '/src/scummvm-*', [EMU + '/src/scummvm-*/dists/scummvm.6'], ''),
        ('opentyrian', GPL, EMU + '/src/opentyrian-*', [EMU + '/src/opentyrian-*/linux/man/opentyrian.6'], ''),
        ('x11vnc', GPL, EMU + '/src/x11vnc-*', [EMU + '/emu-stage/opt/emu/share/man/man1/x11vnc.1'], ''),
    ],
    'node': [
        ('node', MIT, 'burrow-node/src/node-v*', ['burrow-node/src/node-v*/doc/node.1'], ''),
        ('npm', 'Artistic-2.0', '', ['burrow-node/src/node-v*/deps/npm/man/man[157]/*.[157]'], '.*'),
    ],
    'python': [('Python', 'PSF', 'burrow-python/src/Python-*', ['!python'], '')],
    'pydyn': [('Python', 'PSF', 'burrow-python/src/Python-*', ['!python'], '')],
    'java': [('OpenJDK', GPL, 'burrow-java/src/jdk-*', ['BUILD/java-root/jdk/man/man1/*.1'], '')],
    'javamin': [('OpenJDK', GPL, 'burrow-java/src/jdk-*', ['BUILD/java-root/jdk/man/man1/*.1'], '')],
    'rust': [('Rust', 'MIT or Apache-2.0', '', ['burrow-runtimes/root/rust/share/man/man1/*.1'], 'cargo.*|rust(c|doc)')],
    'dotnet': [('.NET', MIT, '', ['burrow-dotnet/vmr-src/src/sdk/documentation/manpages/sdk/*.1'], 'dotnet.*')],
    'ports': [
        ('lua', MIT, 'burrow-ports/src/lua-*', ['burrow-ports/src/lua-*/doc/lua.1'], ''),
        ('tcc', 'LGPL', '', ['burrow-ports/stage-tcc/usr/share/man/man1/tcc.1'], ''),
    ],
}
# Where a disk's programs are and where its pages go, if not bin and
# share/man; user/root/etc/man.conf names the same folders.
PLACES = {'emu': (['bin', 'sbin'], 'share/man'), 'java': (['jdk/bin'], 'jdk/man'), 'javamin': (['jdk/bin'], 'jdk/man'),
          'dotnet': (['.'], 'share/man'), 'ports': (['bin'], 'usr/share/man')}

ALIASES = {
    'x11': {'X': 'Xorg', 'dmenu_path': 'dmenu', 'dmenu_run': 'dmenu'},
    'dev': {'[': 'test', 'awk': 'gawk', 'egrep': 'grep', 'fgrep': 'grep', 'uncompress': 'gunzip', 'zegrep': 'zgrep', 'zfgrep': 'zgrep'},
    'gcc': {'g++': 'gcc', 'c++': 'gcc', 'gcc-ar': 'ar', 'gcc-nm': 'nm', 'gcc-ranlib': 'ranlib', 'ld.bfd': 'ld'},
    'emu': {'tyrian': 'opentyrian', 'cupsdisable': 'cupsenable', 'cupsreject': 'cupsaccept'},
    'pydyn': {'python3.14': 'python3'},
    'node': {'npx': 'npm-exec'},
    'rust': {'cc': 'rustc'},
}
WRAPPER = "a script of Burrow's that starts the program with its settings; see the page of the program"
NO_PAGE = {
    'root': {'doom': HELP % 'its menu', 'freedoom': HELP % 'its menu', 'kilo': HELP % 'its last line', 'cxxtest': OWN, 'dynhello': OWN, 'wxtest-needed': OWN,
             'burrow-oci-enter': 'burrow-oci(8) starts it, nobody else does', 'Xorg': 'its page is on the X disk', 'Xfbdev': 'its page is on the X disk'},  # and the tests: manpages.py
    'x11': dict({p: OWN for p in ('xaccel', 'xbench', 'xfocus', 'xhello', 'xi2test', 'xshot')},
                doom=HELP % 'its menu', Xfbdev='the X server for when Xorg is not there; Xserver(1)'),
    'dev': {'btop': HELP % 'its key h'}, 'gcc': {},
    'net': {'scp': HELP % 'scp alone', 'wireguard-go': 'wg-quick(8) starts it'},
    'pod': {},
    'gtk': dict({p: DOCBOOK for p in (
        'dbus-daemon', 'dbus-monitor', 'dbus-run-session', 'dbus-send', 'dbus-uuidgen', 'gtk3-demo', 'gtk3-demo-application',
        'gtk3-icon-browser', 'gtk3-widget-factory', 'gtk-query-immodules-3.0', 'gtk-update-icon-cache', 'notify-send')}, gtkbench=OWN),
    'emu': dict({p: WRAPPER for p in ('86box-run', 'amiberry-run', 'dosbox-run', 'scummvm-run')},
                **{p: OWN for p in ('padtest', 'rdptestd', 'sdltest', 'xclipt')},
                **{p: HELP % '/help' for p in ('freerdp-shadow-cli', 'sdl-freerdp', 'sfreerdp-server', 'xfreerdp')},
                **{p: HELP % '-h' for p in ('winpr-hash', 'winpr-makecert', 'glxgears', 'glxinfo', '86Box')},
                **{p: HELP % 'its menu' for p in ('cdoom', 'chocolate-doom', 'chocolate-doom-setup')}),
    'node': {'corepack': HELP % '--help'},
    'python': {}, 'pydyn': {}, 'javamin': {}, 'java': {'jimage': HELP % '--help'},
    'rust': {p: HELP % '--help' for p in ('cargo-clippy', 'clippy-driver', 'cargo-fmt', 'rustfmt', 'rust-analyzer')},
    'dotnet': {'dnx': "the same as dotnet tool exec, which dotnet-tool-exec(1) explains", 'pwsh': HELP % 'its Get-Help'},
    'ports': {'cxxtest': OWN, 'kilo': HELP % 'its last line'},
    'go': {'go': HELP % 'go help', 'gofmt': HELP % 'go doc cmd/gofmt'},
    'qt': {p: OWN for p in ('qtbench', 'qtdemo', 'qthello', 'qtpad', 'qtwindow')},
}
# What is different on Burrow, for the section BURROW NOTES
NOTES = {
    'bash': 'This is the login shell. /etc/profile puts the programs of the disks under /opt in PATH.',
    'logrotate': 'cron runs it. /etc/logrotate.conf and /etc/logrotate.d say what it does here.',
    'logrotate.conf': 'The settings Burrow comes with are in /etc/logrotate.conf and /etc/logrotate.d.',
    'slock': 'The copy in /usr/bin is set-user-ID root, since only root may read the passwords.',
    'dwm': 'startx(1) starts it. Burrow changed how it takes its keys at the start, not what they do.',
    'Xorg': 'startx(1) starts it. It draws on /dev/fb0 and reads /dev/input; its settings are in /opt/x11/etc/X11/xorg.conf.',
    'dropbear': 'svc(8) starts it with the machine if svc is among the words of kargs(7); its file is /etc/svc/dropbear.conf.',
    'nft': 'No rules are set at first.',
    'podman': 'The program that starts a container is burrow-oci(8). containers(7) says how to begin.',
    'cupsd': 'printing(8) turns it on and off.',
    'lp': 'Printing is off until root turns it on with printing(8).',
    'x11vnc': 'remote-desktop(8) turns it on.',
    'strace': 'Calls and flags have the names and numbers of Linux, as they do on Burrow; section 2 says what each does here.',
    'lsblk': 'It reads /sys/block, where Burrow has what this program needs and little more.',
}
