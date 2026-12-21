#!/bin/sh
# alpine-docs-session.sh - the X session of alpine-programs-smoke's docs
# part (W53-S02), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1, so the keys file (tests/smoke/keys/alpine-docs.keys) only
# waits, takes screendumps and types into each window. Makes the keep-id
# container once the X socket exists (PIT-219), installs the documents and
# pictures group from the host's mirror, then: mutool draws page 1 of
# ~/doc.pdf to ~/page.png (alpine.sh checks it after the boot); feh sets
# ~/wall.png as the root window's background; zathura opens ~/doc.pdf (the
# keys page to page 2 and quit); nsxiv shows ~/pics as thumbnails; Thunar
# opens ~/Documents and the keys open doc.pdf from it, which must start
# zathura through the .desktop files (GIO's default for application/pdf,
# which xdg-mime sets and reports). Each window prints "alpine: <name> up" once
# xfocus finds it and "alpine: <name> closed" when it ends.
# The files come from tests/smoke/alpine_files.py. Never installs anything
# outside the container. Docs: WAVE-53-alpine-programs.md (S02).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add zathura zathura-pdf-mupdf mupdf-tools nsxiv feh thunar xdg-utils shared-mime-info \
	desktop-file-utils font-dejavu dbus > ~/add.log 2>&1
say added $?
tail -2 ~/add.log

# window NAME CLASS [args]: start NAME in the container, wait for its window
# (CLASS), say so, and wait for it to end (the keys close it)
window() {
	name=$1 class=$2
	shift 2
	$A run "$name" "$@" > ~/"$name".log 2>&1 &
	pid=$!
	if $X -w -t 300 "$class" > ~/"$name".xfocus 2>&1; then
		say "$name up"
	else
		say "$name: no window"
		cat ~/"$name".xfocus
		show ~/"$name".log
		kill $pid 2> /dev/null
	fi
	wait $pid
	say "$name closed"
}

$A run mutool draw -q -r 72 -o ~/page.png ~/doc.pdf 1 > ~/mutool.log 2>&1 && say mutool drew page 1 || show ~/mutool.log
$A run feh --no-fehbg --bg-fill ~/wall.png > ~/feh.log 2>&1 && say wallpaper set || show ~/feh.log
sleep 2
say wallpaper shown
sleep 8 # the keys take the wallpaper's screendump while no window covers it

window zathura org.pwmt.zathura ~/doc.pdf
mkdir -p ~/pics && mv ~/pic?.png ~/pics/
window nsxiv Nsxiv -t ~/pics

# Alpine's zathura-pdf-mupdf.desktop leaves application/pdf out of its
# MimeType (Linux finds no default either), so the user names zathura once;
# GIO (Thunar) and xdg-open read ~/.config/mimeapps.list
mkdir -p ~/.config
$A run xdg-mime default org.pwmt.zathura.desktop application/pdf > ~/xdgmime.log 2>&1
mime=$($A run xdg-mime query default application/pdf 2>> ~/xdgmime.log)
case $mime in
*zathura*) say "pdf opens in zathura ($mime)" ;;
*) say "pdf opens in: $mime"; show ~/xdgmime.log ;;
esac
# Thunar on a folder holding only doc.pdf (the home fills with logs); the
# keys select it and press Return, and zathura's window comes from Thunar
mkdir -p ~/Documents && cp ~/doc.pdf ~/Documents/
$A run thunar ~/Documents > ~/thunar.log 2>&1 &
thunar=$!
if $X -w -t 300 Thunar > ~/thunar.xfocus 2>&1; then
	say thunar up
	$X -w -t 300 org.pwmt.zathura > ~/thunar-zathura.xfocus 2>&1 && say zathura from thunar up || {
		say zathura from thunar: no window; cat ~/thunar-zathura.xfocus; show ~/thunar.log; }
else
	say thunar: no window
	cat ~/thunar.xfocus
	show ~/thunar.log
	kill $thunar 2> /dev/null
fi
wait $thunar
say thunar closed

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
$A rm > /dev/null 2>&1
say session done
