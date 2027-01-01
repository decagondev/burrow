#!/usr/bin/env python3
"""screens_to_gallery.py - turn the smoke tests' screendumps into the docs
site's screenshot gallery: every `screendump build/screen-<name>.ppm` that a
tests/smoke/keys/*.keys file names becomes docs/gallery/<name>.png (full
size) and docs/gallery/thumbs/<name>.png (half size), and
docs/gallery/gallery.json describes each one: a caption, what its .screen
file checks, the test that takes it, and the slice that introduced it (the
first commit whose diff adds the dump's name; its subject starts with the
slice id), with the wave and a link to the slice's heading.

It never runs QEMU or a test and never writes outside docs/gallery/. A dump
that is missing or half written (a test may be running) keeps its last PNG;
a slice it cannot find in git is left out, never guessed (the wave then comes
from the keys file's header comment). Rerun it after any test run.

Usage: python3 scripts/screens_to_gallery.py   (from anywhere; stdlib only)
Docs: docs/06-guides/PUBLISHING_THE_SITE.md ("Keep it current").
"""
import glob
import json
import os
import re
import struct
import subprocess
import sys
import time
import unicodedata
import zlib

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), '..'))
KEYS_GLOB = 'tests/smoke/keys/*.keys'
EXPECT_DIR = 'tests/smoke/expect'
WAVES_DIR = 'docs/04-plan/waves'
OUT_DIR = 'docs/gallery'
THUMB_DIR = 'docs/gallery/thumbs'
MANIFEST = 'docs/gallery/gallery.json'
SIZES = {}                              # dump name -> (w, h) read from its PPM
RETRIES, RETRY_WAIT_S = 3, 30           # a dump mid-write gets this long
DUMP_RE = re.compile(r'^screendump\s+build/(screen-([\w.-]+))\.ppm\s*$')
SLICE_RE = re.compile(r'^(W(\d+)-S(\d+))(?:-S(\d+))?\b')
# Keys files whose screens show machines booted from the owner's own ROM set
# (USER_ROMS): never published, so never in the gallery.
PRIVATE_KEYS = {'86box.keys', 'emu-demo-pc.keys'}

# Captions for the gallery, written from each dump's .screen comments (which
# list pixel checks rather than describe the picture). A dump not listed
# here gets its caption from those comments as they are.
CAPTIONS = {
    'boot_to_go': "The Go kernel's console at its first prompt: the gradient band with the Burrow title, drawn in the hand-made bitmap font on the BGA framebuffer.",
    'boot_to_go-end': 'The same console at the end of the session typed into it over the PS/2 keyboard: signal tests, ttytest, a pipeline in sh, ^C on a spinning program, and back at the prompt.',
    'busybox-vi': 'busybox vi editing a file on the screen console. The console understood the VT100 sequences vi sent: rows addressed directly, tildes, a status line and a cursor.',
    'desk-paint': "paint takes the screen the way an X server would (KD_GRAPHICS, the keyboard off): a palette along the top and a red stroke dragged with the PS/2 mouse.",
    'desk-back': 'After Esc, paint hands the screen back (KD_TEXT) and the console repaints its band and paper.',
    'desk-crash': 'paint crashed while it held the screen; the kernel gave the screen back to the console by itself.',
    'desktop-doom': "The finished desktop: Doom started from dmenu, floating over two terminals in dwm's focused border.",
    'desktop': "After Quit Game: dwm's bar, the two tiled terminals, and the master terminal focused.",
    'desktop-back': 'Alt+Shift+q ends the session: startx stops the X server and the console is back.',
    'dev-kilo': "kilo editing hello.c on the screen console, with C syntax colours (SGR 31-36) and a status bar in reverse video.",
    'devices-fb0': 'fbtest holds /dev/fb0 and paints eight colour bars; the console draws nothing over them while it is open.',
    'devices-after': 'fbtest closed /dev/fb0 and the console repainted its band and paper.',
    'devices-mouse': 'mousetest reads the PS/2 mouse through /dev/input and moves its small white cursor away from the centre of the screen.',
    'doom-title': "Doom (doomgeneric with Freedoom) on /dev/fb0: its title picture, centred on a screen the console cleared to black.",
    'doom-e1m1': 'E1M1 after New Game, with the status bar at the bottom of the frame.',
    'qt-window': 'qtwindow, a Qt 6 program drawing through linuxfb: three rectangles and text set in DejaVu Sans by FreeType.',
    'qt-after': 'After the Qt program quit, the console repainted its band and paper.',
    'qt-crash': 'A Qt program aborted with the screen taken; the kernel gave the console back.',
    'qt-demo': 'qtdemo, Qt widgets driven by keyboard and mouse: two lines added to the list, and the File menu opened with a click.',
    'qtpad': 'qtpad, a Qt editor, editing /home/hello.c: a line-number gutter, red keywords and the grey comment line typed during the test.',
    'x11-xhello': "The X server (Xorg since W32, TinyX's Xfbdev before it) on /dev/fb0 with its first client, xhello: three rectangles and Xft text over X's root weave.",
    'fb-x11': 'The X server and xhello on a 1280x1024 firmware mode with a padded 5248-byte pitch: the root weave reaches every edge.',
    'browser-second': 'NetSurf after a click on a link: the second test page, fetched from the host over HTTP.',
    'browser-scrolled': 'The same page after PageDown: NetSurf scrolled it, the scroll bar moved down.',
    'browser-local': "A URL typed into NetSurf's address bar: a page served by busybox httpd inside Burrow over loopback.",
    'browser-secure': 'An HTTPS page from the host, its certificate checked by NetSurf (libcurl over mbedTLS) against the test CA.',
    'browser-refused': "A server with a bad certificate: NetSurf refuses it with its Privacy error page.",
    'boot_to_go_uefi': "The same console booted by OVMF through Burrow's UEFI loader, drawn on the screen GOP set up.",
    'usb-paint': 'paint driven over xHCI by a USB mouse on q35, with no PS/2 controller: red picked and a stroke dragged.',
    'usb-initrd-title': "The USB stick's initrd image on q35 under UEFI: Doom and its WAD from the initrd, no disk driver needed.",
    'python-repl': "CPython 3.14's REPL on the screen console: five of CPython's own test files passed, then the colour REPL defines and calls a function.",
    'python-st': "The same REPL in st under dwm, its history kept on the ext2 home.",
    'gtk-demo-tiled': 'The M32 desktop: the GTK widget factory, st, qtpad over xcb and gedit tiled by dwm, NetSurf floating over them.',
    'gtk-demo-monocle': "dwm's monocle layout: NetSurf on top, gedit filling the screen beneath.",
    'gtk-demo-gedit': 'gedit on its own tag after a line was typed and saved with its Save button.',
    'gtk-demo-qtpad': 'qtpad, a Qt program on X through xcb, after a line was typed and saved.',
    'gtk-demo-factory': "GTK's widget factory focused, before a click.",
    'gtk-demo-switch': "The widget factory's first switch clicked on with the tablet: Adwaita's blue.",
    'gtk-demo-netsurf': "Tag 2: NetSurf's page from the home directory.",
    'gtk-demo-doom': 'Doom started from dmenu over NetSurf on tag 2.',
    'gtk-demo-end': 'Back on tag 1 after Doom quit: gedit and qtpad hold the lines each saved, st and the widget factory beside them.',
    'gdb-tui': "gdb 16's TUI in st: stopped at a breakpoint in crash.c's inner(), the source window above the command window.",
    'fb-console': 'The console on a 1280x1024 firmware mode with a padded 5248-byte pitch: band and paper reach every edge.',
    'fb-bars': "fbtest's eight bars across the 1280-pixel mode, laid out from the driver's line_length.",
    'fb-paint': 'paint on the 1280x1024 mode: the red swatch picked and a stroke dragged with the mouse.',
    'fb-doom': "Doom's title scaled 2x to 1280x800 and centred on the larger mode.",
    'tablet-paint': "paint driven by QEMU's virtio tablet alone: absolute pointer moves pick red and drag a stroke.",
    'browser-page': "NetSurf 3.11 on X, fetching a test page from the host over HTTP.",
    'gtk-start': "GTK 3's widget factory on Xorg, tiled by dwm.",
    'gtk-typed': 'The widget factory after typed text and a tablet click: the switch is on, in Adwaita blue.',
    'gtk-page2': "The widget factory's Page 2 after a click on its tab: a text view and a list.",
    'gtk-demo': "gtk3-demo's Builder demo beside st.",
    'gedit-open': "gedit 51 tiled by dwm, its header bar icons from Adwaita drawn as PNGs.",
    'gedit-saved': 'gedit after a typed line and Ctrl+S, saving ~/notes.txt on the ext2 root.',
    'gedit-reopened': 'After a reboot, gedit opens ~/notes.txt again with both lines still there.',
    'qt-x11-start': "Qt over X through xcb: dwm tiles qtpad and qtdemo.",
    'qt-x11-typed': "A line typed into each Qt program, and qtpad's file saved.",
    'nvim-console': 'Neovim 0.12 with its own init.lua on the screen console (TERM=linux), a file reopened after saving.',
    'nvim-st': 'The same Neovim in st under dwm.',
    'geany-open': 'Geany 2.1 on hello.c, syntax-coloured by Scintilla, tiled by dwm.',
    'geany-build': "After F9: Geany built hello.c with Burrow's own gcc. \"Compilation finished successfully.\"",
    'geany-make': "After Shift+F9: Geany ran the Makefile and the program's output.",
    'tmux-attached': 'tmux 3.5 split in two in st, attached again to the session started on the console.',
    'tmux-nvim': "fzf's pick from ripgrep's list opened in Neovim in tmux's right pane.",
    'devdemo-geany': 'The M34 demo: a repository cloned over HTTPS, its msg.h opened in Geany.',
    'devdemo-make': 'The edit saved and built with Make in Geany, before the commit and the push over ssh.',
    # W40: SDL, games and emulators
    'sdl-start': 'sdltest, an SDL2 program, in a 640x400 window that dwm floats: its blue ground, red square and green bar.',
    'sdl-click': 'A tablet click moved the square to the pointer.',
    'sdl-odd': "sdltest through SDL's burrowfb driver on a 1280x1024 mode with a padded 5248-byte pitch.",
    'sdl-odd-killed': 'sdltest killed with SIGKILL: the console takes the screen back and paints itself again.',
    'sdl-console': "sdltest on the console with no X at all, through SDL's burrowfb video driver.",
    'sdl-console-click': 'A click on the console moved the square: the mouse reaches SDL through evdev.',
    'sdl-console-after': 'sdltest gone and the console back.',
    'games-doom-e1m1': "Chocolate Doom 3.1 over SDL2, started from its own menu by keys, in a window dwm floats.",
    'games-tyrian-title': "OpenTyrian's title screen in a dwm window.",
    'games-tyrian-menu': "OpenTyrian's game menu, its ship and upgrades.",
    'games-tyrian-level': 'The first level of Tyrian under way.',
    'games-console-e1m1': 'Chocolate Doom on the console, E1M1 started from a gamepad that uinput makes.',
    'mesa-sdltest': "sdltest drawn through OpenGL: Mesa's software renderer (llvmpipe) under SDL.",
    'dosbox-bars': "DOSBox Staging running a DOS program that draws the VGA colour bars.",
    'dosbox-bars-gl': 'The same bars with DOSBox drawing through OpenGL on Mesa.',
    'dosbox-console': 'DOSBox on the console through burrowfb, no X.',
    'scummvm-launcher': "ScummVM's launcher with two free games added: Beneath a Steel Sky and Flight of the Amazon Queen.",
    'scummvm-sky': "Beneath a Steel Sky's first room in ScummVM.",
    'scummvm-sky-walk': 'Foster walks down the gantry after a click.',
    'scummvm-queen': 'Flight of the Amazon Queen: Joe in the hotel room, the verb bar below.',
    'scummvm-queen-walk': 'Joe walked to the window after a click.',
    'scummvm-console': 'Beneath a Steel Sky in ScummVM on the console.',
    'scummvm-console-walk': 'The same scene on the console after a click: Foster has moved.',
    'amiberry-wb': "Amiberry, an Amiga emulator, booting AROS's Workbench on an emulated A1200.",
    'amiberry-menu': "Workbench's Wanderer menu opened with the emulated Amiga mouse.",
    'amiberry-shell': 'An AROS Shell on the emulated Amiga: echo burrow.',
    'amiberry-gui': "Amiberry's own settings window, its A1200 configuration.",
    'amiberry-jit-wb': "The same Workbench with Amiberry's JIT compiler on.",
    'amiberry-jit-shell': 'An AROS Shell under the JIT: echo jit.',
    'amiberry-console-wb': 'Amiberry on the console, no X: the Workbench full screen.',
    'amiberry-console-shell': 'An AROS Shell in Amiberry on the console.',
    'emu-demo-doom': 'The M40 demo: Chocolate Doom in a window.',
    'emu-demo-dosbox': 'The M40 demo: DOSBox and its colour bars.',
    'emu-demo-scummvm': 'The M40 demo: Beneath a Steel Sky in ScummVM.',
    'emu-demo-amiga': "The M40 demo: AROS's Workbench in Amiberry.",
    'emu-demo-amiga-shell': 'The M40 demo: an AROS Shell in Amiberry.',
    'emu-demo-console-doom': 'The M40 demo on the console: Doom, no X.',
    'emu-demo-console-dosbox': 'The M40 demo on the console: DOSBox, no X.',
    # W45: Java
    'java-swing-shown': 'A Swing window from OpenJDK 25 on Xorg: a text field and a button.',
    'java-swing-typed': 'A word typed into the Swing text field: the ground turns orange.',
    'java-swing-clicked': 'The Go button clicked: the ground turns green.',
    'java-demo': 'The M45 demo in Java: a file fetched over HTTPS and checked, then the primes below two million counted on one CPU and on four.',
    # W46, W48: bash and .NET
    'bash-st': 'bash 5.3, the login shell since W46, in st under dwm.',
    'pwsh-st': 'PowerShell 7 on .NET in st, writing to the console from a pipeline.',
    'avalonia-shown': 'An Avalonia window from .NET on Xorg: a text box and a button.',
    'avalonia-typed': 'A word typed into the Avalonia text box: the ground turns orange.',
    'avalonia-clicked': 'The button clicked: the word shown below and the ground green.',
    'dotnet-demo': 'The M48 demo in C#: primes on one thread and on four CPUs, and a megabyte over HTTPS.',
    # W49: remote desktop
    'rdp-session': "xfreerdp in dwm, showing the host's X desktop over RDP: xhello's rectangles and text.",
    'rdp-full': "xfreerdp tiled across the screen on rdptestd's desktop, the orange band down its right edge.",
    'rdp-stack': "An st opened beside xfreerdp: the host followed the resize and the band moved with the window's edge.",
    'rdp-odd': 'sdl-freerdp full screen through burrowfb on a 1280x1024 mode with a padded pitch: the remote 800x600 centred, unsheared.',
    'rdp-console': "sdl-freerdp on the console, no X: the host's 800x600 desktop centred on the screen.",
    'rdp-demo-app': "The M49 demo: one remote program (RemoteApp) tiled by dwm like a local window, its button at the top left.",
    'rdp-demo-dialog': 'A click on the remote button opened a dialog, which floats over it as its own window.',
    'rdp-demo-console': "The M49 demo on the console: sdl-freerdp full screen on the remote desktop.",
    # W50: everyday basics
    'x11-basics-st': 'Copy and paste between X programs and the shell: xsel, xclip, and a word put on the clipboard.',
    'x11-basics-locked': 'slock locked the screen; a password is being typed.',
    'x11-basics-refused': 'A wrong password: slock turns red.',
    'x11-basics-open': 'The right password: slock let go, and xshot saved a screenshot.',
    'x11-basics-note': "slstatus's line in dwm's bar, and a notify-send note shown by dunst at the top right.",
    'x11-basics-closed': 'The note dismissed with dunstctl.',
    'basics-demo-note': "The M50 demo: slstatus in dwm's bar with the clock ntpd set, and a notification.",
    'basics-demo-locked': 'The M50 demo: the screen locked.',
    'basics-demo-open': 'The M50 demo: unlocked, notes closed, and a screenshot taken and pasted as a PNG.',
    # W51: quality of life
    'scrollback-back': "The screen console scrolled back with Shift+PageUp: lines that had left the screen.",
    'scrollback-live': 'Scrolled forward again to the live screen.',
    'scrollback-typed': 'A line typed while scrolled back brings the live screen back.',
    'boot_to_go_uefi_native': "Booted by UEFI at the firmware's own mode, wider than 1024x768: the console fills it.",
    'btop-console': 'btop on the screen console in 16 colours: CPUs, memory, network and processes.',
    'btop-st': 'btop in st under dwm, in its own theme.',
    'qol-fetch': 'The M51 demo: burrowfetch on a 1600x900 mode, with what this machine is.',
    'qol-back': 'The M51 demo: Shift+PageUp shows lines from the history.',
    'qol-live': 'The M51 demo: back at the live screen.',
    'qol-btop': 'The M51 demo: btop on the console, filtered to a busy loop named yes.',
    'qol-st-btop': 'The M51 demo: btop in st under dwm.',
    'qol-doom-title': 'The M51 demo: Doom started from the shell in st, its title in a window.',
    'qol-doom-e1m1': "The M51 demo: Doom's E1M1.",
    # W52: Alpine's packages in a container
    'apk-htop': "htop from Alpine's packages, run in a rootless podman container by burrow-apk on the console.",
    'alpine-ristretto': "ristretto, a GTK 3 image viewer from Alpine, showing a PNG from Burrow's home.",
    'alpine-mousepad': "mousepad from Alpine editing a note from Burrow's home: the change lands in the same file.",
    'alpine-galculator': 'galculator (GTK 3) from Alpine after 6*7.',
    'alpine-qalculate': 'qalculate-qt, a Qt 6 program from Alpine, beside the GTK ones.',
    'alpine-ff-secure': 'Firefox ESR from Alpine, on a page served over TLS by the host.',
    'alpine-ff-long': 'Firefox ESR with a second tab, a long page.',
    'alpine-ff-restored': 'Firefox ESR started again: both tabs restored from its profile.',
    'alpine-demo-terminals': "The M52 demo: Burrow's own btop beside htop from Alpine, both in st under dwm.",
    'alpine-demo-tiled': "The M52 demo: qterminal (Qt) and ristretto (GTK) from Alpine tiled by dwm.",
    'alpine-demo-firefox': 'The M52 demo: Firefox ESR from Alpine on the test page.',
    # W53: everyday programs from Alpine
    'alpine-docs-wall': "feh, from Alpine, set dwm's wallpaper.",
    'alpine-docs-zathura1': 'zathura (MuPDF) from Alpine on page 1 of a PDF.',
    'alpine-docs-zathura2': 'zathura on page 2, after J.',
    'alpine-docs-nsxiv': "nsxiv's thumbnails of four pictures.",
    'alpine-docs-thunar': 'Thunar, the Xfce file manager, from Alpine.',
    'alpine-docs-thunar-selected': 'Thunar with the PDF selected.',
    'alpine-docs-thunar-zathura': 'The PDF opened from Thunar: zathura tiled beside it by dwm.',
    'alpine-office-writer': 'LibreOffice Writer from Alpine on a .docx letter.',
    'alpine-office-calc': 'LibreOffice Calc on an .xlsx sheet.',
    'alpine-office-calc-typed': 'Calc with cell C4 open for the formula being typed.',
    'alpine-office-gnumeric': 'Gnumeric from Alpine on the same sheet.',
    'alpine-keys-pinentry': "GnuPG asking for a key's passphrase in st.",
    'alpine-keys-locked': 'KeePassXC from Alpine asking for the database\'s password.',
    'alpine-keys-entries': "KeePassXC's entries, unlocked.",
    'alpine-media-mpv': "mpv from Alpine holding a test clip's last frame, its sound played through OSS.",
    'alpine-media-gimp': 'GIMP 3 from Alpine editing a PNG.',
    'alpine-media-inkscape': 'Inkscape from Alpine on an SVG drawing.',
    'alpine-mail-neomutt': 'neomutt from Alpine in st, its index of three mails coloured by rules.',
    'alpine-mail-compose': 'neomutt about to send a reply through msmtp.',
    'alpine-mail-newsboat': "newsboat from Alpine on a feed of the host's.",
    'alpine-mail-tb1': 'Thunderbird from Alpine, its local Inbox.',
    'alpine-mail-tb2': 'Thunderbird showing an HTML message.',
    'alpine-programs-demo-writer': 'The M53 demo: a line typed into a letter in LibreOffice Writer.',
    'alpine-programs-demo-zathura': "The M53 demo: the letter's PDF opened from Thunar in zathura.",
    'alpine-programs-demo-pinentry': 'The M53 demo: gpg asks for the passphrase to sign the PDF.',
    'alpine-programs-demo-mpv': 'The M53 demo: a clip in mpv.',
    'x11-after': 'The X server exited and the console is back.',
    'x11-st': 'st, the suckless terminal, running busybox sh on a pseudo-terminal, after a line was typed into it.',
    'x11-dwm': "dwm tiling two terminals, the focused one as master, with tag 1 and the title in dwm's bar.",
    'x11-dwm-tag2': 'Tag 2 selected in the bar: nothing on it but the root weave.',
    'x11-doom-title': "Doom started from dmenu, floating at its fixed 640x400 inside dwm's focused border: the title.",
    'x11-doom-e1m1': 'Doom in its window: E1M1 with the status bar.',
    'x11-doom-gone': 'After Quit Game the terminals are back, with the focus on the one it was on before.',
    'fonts-st': "Sixteen lines in as many scripts, and emoji, in st: a terminal puts each character in its own cell, so scripts that join letters look apart here.",
    'fonts-gedit': "The same file in gedit: Pango shapes Devanagari, Arabic and Khmer and orders Hebrew from the right, from the Noto fonts; the emoji are in colour.",
    'fonts-qt': "And in qtpad, Qt's side of it: the same fonts, found by the same fontconfig.",
    'keymap-console': "A German keyboard on the console: a dead accent and e give é, a Compose sequence gives ñ, and AltGr gives €.",
    'keymap-gedit': "The same keys in gedit under Xorg, which reads the layout from the same /etc/vconsole.conf.",
    'print-gedit': "Ctrl+P in gedit: GTK's dialog lists the network printer that `printing add` set up. The black blocks are what the test looks for on the printed page.",
    'print-qtpad': "Qt's own print dialog in qtpad, with the same printer.",
    'print-writer': "LibreOffice Writer from Alpine's packages, in its container: the printer comes through cupsd's socket.",
    'print-zathura': "zathura, also in the container, about to print a PDF with a red page.",
    'alpine-camera': "A USB webcam in mpv: the test's software Logitech C920 sends eight coloured bars, and /dev/video0 hands its pictures to Alpine's programs as Linux would.",
    'alpine-webapp-ready': "burrow-apk webapp makes a program of a web page: started from dmenu, in a window without tabs or address bar.",
    'alpine-video-window': "One window shown in the camera's place while the far end's own moving picture plays beside it.",
    'alpine-gl': "WebGL in Alpine's Firefox drawn by the graphics card, with how many pictures a second it made.",
    'alpine-gl-cpu': "The same page with Firefox told to draw with the processor.",
    'alpine-graphics-doom': "The M61 demo: Chocolate Doom running its own demo as fast as it goes, its window drawn by the graphics card, while a note plays.",
    'alpine-graphics-page': "The M61 demo: a WebGL page in Firefox drawn by the card while the note goes on.",
    'alpine-calls-ring': "The M60 demo: a message answered in a chat page that runs as a program of its own, and a notification that the other end is calling.",
    'alpine-calls-call': "The M60 demo: the call, taken on a USB headset with the webcam on, while music plays from another program.",
    'alpine-calls-shown': "The M60 demo: the whole screen shown in the call; the headset is pulled out next, and the call goes on.",
    'everyday-letter': "The M56 demo: a letter typed on a German keyboard in gedit and saved to an exFAT stick, while another machine watches this screen over RDP through a WireGuard tunnel.",
    'everyday-print': "The same letter on its way to the network printer; its page came out with the emoji in colour.",
}


def git(*args):
    return subprocess.run(['git', *args], cwd=ROOT, capture_output=True, text=True, check=True).stdout


def slug(text):
    """GitHub's heading anchor, as tools/site/lib/md.mjs computes it."""
    keep = (c for c in text.strip().lower() if c.isalnum() or c in ' _-' or c.isspace() or unicodedata.category(c).startswith('M'))
    return re.sub(r'\s', '-', ''.join(keep))


def sentences(lines):
    """Comment lines joined into prose, without the files' boilerplate."""
    text = ' '.join(l.strip() for l in lines)
    text = re.sub(r'\s*Append-only\.\s*', ' ', text)
    text = re.sub(r'\s+', ' ', text).strip()
    text = re.sub(r'^S\d+:\s*', '', text)
    if text and text[-1] not in '.)':
        text += '.'
    if re.match(r'(the|a|an|after|while|its|tag)\b', text):   # program names keep their case
        text = text[:1].upper() + text[1:]
    return text


def keys_dumps():
    """[(test, keys path, dump name, wave from the header)] in file order."""
    found = []
    for path in sorted(glob.glob(os.path.join(ROOT, KEYS_GLOB))):
        if os.path.basename(path) in PRIVATE_KEYS:
            continue
        rel = os.path.relpath(path, ROOT).replace(os.sep, '/')
        lines = open(path, encoding='utf-8').read().splitlines()
        header = ' '.join(l for l in lines if l.startswith('#'))
        m = re.search(r'\bW(\d+)\b', header)
        for line in lines:
            d = DUMP_RE.match(line.strip())
            if d:
                found.append({'test': os.path.basename(path)[:-5], 'keys': rel, 'dump': d.group(1), 'name': d.group(2),
                              'header_wave': f'W{m.group(1)}' if m else None})
    return found


def screen_notes():
    """dump name -> {'screen': file, 'shows': text of the comments above its
    size line, 'checks': [text of each comment group among its pixel lines]}.
    The file's header (up to "Append-only.") says only which file it is."""
    notes = {}
    for path in sorted(glob.glob(os.path.join(ROOT, EXPECT_DIR, '*.screen'))):
        rel = os.path.relpath(path, ROOT).replace(os.sep, '/')
        pending, cur, first = [], None, True
        for line in open(path, encoding='utf-8').read().splitlines():
            s = line.strip()
            if s.startswith('#'):
                pending.append(s.lstrip('#').strip())
                continue
            word = s.split()
            if not word:
                continue
            if word[0] == 'size' and len(word) > 1:
                text = ' '.join(pending)
                if first:
                    text = text.split('Append-only.', 1)[-1] if 'Append-only.' in text else ''
                    first = False
                name = re.sub(r'^build/screen-|\.ppm$', '', word[1])
                shows = sentences([text]) or (cur['shows'] if cur else '')   # several dumps under one comment
                cur = notes.setdefault(name, {'screen': rel, 'shows': shows, 'checks': []})
                pending = []
            elif word[0] == 'pixel' and cur:
                if pending:
                    cur['checks'].append(sentences(pending))
                pending = []
    return notes


def read_ppm(path):
    """(w, h, rgb) of a binary 8-bit PPM, or None if it is not one (yet)."""
    try:
        data = open(path, 'rb').read()
        m = re.match(rb'P6\s+(?:#[^\n]*\n\s*)*(\d+)\s+(\d+)\s+255\s', data)
        if not m:
            return None
        w, h = int(m.group(1)), int(m.group(2))
        rgb = data[m.end():m.end() + w * h * 3]
        return (w, h, rgb) if len(rgb) == w * h * 3 else None
    except OSError:
        return None


def png(w, h, rgb):
    def chunk(kind, body):
        return struct.pack('>I', len(body)) + kind + body + struct.pack('>I', zlib.crc32(kind + body) & 0xFFFFFFFF)
    stride = w * 3
    rows = b''.join(b'\x00' + rgb[y * stride:(y + 1) * stride] for y in range(h))
    return (b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0))
            + chunk(b'IDAT', zlib.compress(rows, 9)) + chunk(b'IEND', b''))


def half(w, h, rgb):
    """A 2x2 box average: the thumbnail."""
    stride, out = w * 3, bytearray()
    for y in range(0, h - 1, 2):
        a, b = rgb[y * stride:(y + 1) * stride], rgb[(y + 1) * stride:(y + 2) * stride]
        for x in range(0, stride - 3, 6):
            out += bytes(((a[x + c] + a[x + 3 + c] + b[x + c] + b[x + 3 + c] + 2) >> 2) for c in range(3))
    return w // 2, h // 2, bytes(out)


def write_if_changed(path, data):
    if os.path.exists(path) and open(path, 'rb').read() == data:
        return
    with open(path, 'wb') as f:
        f.write(data)


def convert(d):
    """Write the PNG and thumbnail for one dump; True if a PNG exists afterwards."""
    src = os.path.join(ROOT, 'build', d['dump'] + '.ppm')
    full = os.path.join(ROOT, OUT_DIR, d['name'] + '.png')
    for attempt in range(RETRIES):
        img = read_ppm(src) if os.path.exists(src) else None
        if img:
            SIZES[d['name']] = img[:2]
            write_if_changed(full, png(*img))
            write_if_changed(os.path.join(ROOT, THUMB_DIR, d['name'] + '.png'), png(*half(*img)))
            return True
        if not os.path.exists(src):
            break
        if attempt + 1 < RETRIES:
            print(f'gallery: {src} is not a whole PPM dump yet; retrying in {RETRY_WAIT_S} s', file=sys.stderr)
            time.sleep(RETRY_WAIT_S)
    kept = os.path.exists(full) and os.path.exists(os.path.join(ROOT, THUMB_DIR, d['name'] + '.png'))
    print(f'gallery: no usable build/{d["dump"]}.ppm; {"kept the last PNG" if kept else "left out"}', file=sys.stderr)
    return kept


def introduced(dumps):
    """dump -> the first commit whose diff adds a line naming it under
    tests/smoke (one pass over the history, oldest first)."""
    found, commit = {}, None
    log = git('log', '--reverse', '--unified=0', '--format=%x01%h%x09%aI%x09%ct%x09%s', '--', 'tests/smoke')
    for line in log.splitlines():
        if line.startswith('\x01'):
            h, date, ts, subject = line[1:].split('\t', 3)
            commit = {'commit': h, 'date': date[:10], 'ts': int(ts), 'subject': subject}
        elif commit and line.startswith('+') and not line.startswith('+++'):
            for d in dumps:
                if d not in found and f'{d}.ppm' in line:
                    found[d] = commit
    return found


def wave_info(wave):
    """Wave file, title and slice headings (id -> (heading text, anchor))."""
    files = glob.glob(os.path.join(ROOT, WAVES_DIR, f'WAVE-{int(wave[1:]):02d}-*.md'))
    if not files:
        return None
    rel = os.path.relpath(files[0], ROOT).replace(os.sep, '/')
    text = open(files[0], encoding='utf-8').read()
    m = re.search(r'^# W\d+\s+(.+?)(?:\s+\(M\d+\))?(?:\s+—.*)?$', text, re.M)
    slices = {}
    for h in re.findall(r'^### (.+)$', text, re.M):
        h = re.sub(r'^\[[ xX~]\]\s*', '', h).strip()
        plain = re.sub(r'\[([^\]]*)\]\([^)]*\)', r'\1', h).replace('`', '').replace('**', '')
        sid = SLICE_RE.match(plain)
        if sid:
            slices[sid.group(1)] = (plain, slug(plain))
    return {'file': rel, 'title': m.group(1).strip() if m else wave, 'slices': slices}


def entry(d, notes, c):
    n = notes.get(d['name'], {'screen': None, 'shows': '', 'checks': []})
    e = {'name': d['name'], 'image': f'{OUT_DIR}/{d["name"]}.png', 'thumb': f'{THUMB_DIR}/{d["name"]}.png',
         'width': SIZES.get(d['name'], (1024, 768))[0], 'height': SIZES.get(d['name'], (1024, 768))[1],
         'caption': CAPTIONS.get(d['name']) or n['shows'] or (n['checks'][:1] or [d['name']])[0],
         'shows': n['shows'], 'checks': n['checks'], 'test': d['test'], 'keys': d['keys'], 'screen': n['screen'],
         'wave': d['header_wave'], 'wave_title': None, 'wave_file': None,
         'slice': None, 'slice_label': None, 'slice_title': None, 'slice_link': None,
         'commit': None, 'date': None, 'subject': None, 'ts': None}
    m = SLICE_RE.match(c['subject']) if c else None
    if c:
        e.update(commit=c['commit'], date=c['date'], subject=c['subject'], ts=c['ts'])
    if m:
        e['wave'] = f'W{m.group(2)}'
        e['slice'] = m.group(1)
        e['slice_label'] = m.group(1) + (f'..S{m.group(4)}' if m.group(4) else '')
    w = wave_info(e['wave']) if e['wave'] else None
    if w:
        e['wave_title'], e['wave_file'] = w['title'], w['file']
        if e['slice'] in w['slices']:
            e['slice_title'], anchor = w['slices'][e['slice']]
            e['slice_link'] = f'{w["file"]}#{anchor}'
    return e


def main():
    os.makedirs(os.path.join(ROOT, THUMB_DIR), exist_ok=True)
    dumps, notes = keys_dumps(), screen_notes()
    commits = introduced([d['dump'] for d in dumps])
    entries = []
    for i, d in enumerate(dumps):
        if not convert(d):
            continue
        e = entry(d, notes, commits.get(d['dump']))
        e['order'] = i
        entries.append(e)
    wave_no = lambda e: int(e['wave'][1:]) if e['wave'] else 1 << 30
    entries.sort(key=lambda e: (wave_no(e), e['ts'] if e['ts'] is not None else 1 << 62, e['order']))
    for e in entries:
        del e['ts'], e['order']
    keep = {os.path.basename(e['image']) for e in entries}
    for stale in glob.glob(os.path.join(ROOT, OUT_DIR, '*.png')) + glob.glob(os.path.join(ROOT, THUMB_DIR, '*.png')):
        if os.path.basename(stale) not in keep:
            os.remove(stale)
    write_if_changed(os.path.join(ROOT, MANIFEST), (json.dumps({'screenshots': entries}, indent=2, ensure_ascii=False) + '\n').encode())
    size = sum(os.path.getsize(p) for p in glob.glob(os.path.join(ROOT, OUT_DIR, '**', '*.png'), recursive=True))
    unmatched = [e['name'] for e in entries if not e['slice_link']]
    print(f'gallery: {len(entries)} screenshots, {size // 1024} KiB of PNG in {OUT_DIR}'
          + (f'; no slice link for {", ".join(unmatched)}' if unmatched else ''))


if __name__ == '__main__':
    main()
