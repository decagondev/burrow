#!/bin/sh
# alpine-graphics-session.sh - the M61 demo's session (W61-S11), run by
# burrow's ~/.xinitrc with its output on /dev/tty1: a note plays all the
# while; Doom (Chocolate Doom, its window drawn by OpenGL) runs its own demo
# as fast as it goes; Firefox from Alpine draws gl.html. By the graphics card
# first, then, the note over, by the CPU, for the numbers beside each other.
# With ~/headless (make real-demo-smoke) the card is the PC's own, which has
# no screen here: neither has a window, and the PC's microphone records while
# each draws. Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S11).
. ~/web-lib.sh
G=/opt/emu/share/games/doom
HZ=440
WINDOW='800 600'
REAL=
[ ! -f ~/headless ] || { REAL=1 HZ=1000 WINDOW='1920 1200'; }
web_setup
echo 'user_pref("webgl.sanitize-unmasked-renderer", false);' >> "$P/user.js"
echo 'user_pref("dom.allow_scripts_to_close_windows", true);' >> "$P/user.js"
ls -l /dev/dri/ | sed 's/^/  | /'
# Doom writes its settings when it ends, so it gets copies
mkdir -p ~/doom
sed 's/^snd_musicdevice.*/snd_musicdevice 0/' $G/default.cfg > ~/doom/default.cfg
{
	grep -v '^window_\|^force_software\|^fullscreen' $G/chocolate-doom.cfg
	echo "fullscreen 0"
	echo "window_width ${WINDOW% *}"
	echo "window_height ${WINDOW#* }"
	echo "force_software_renderer 0"
} > ~/doom/extra.cfg
# doom NAME VAR=VALUE...: demo1 as fast as it goes, and its pictures a second
doom() {
	name=$1; shift
	env SDL_RENDER_DRIVER=opengl ${REAL:+SDL_VIDEODRIVER=offscreen} "$@" timeout 300 /opt/emu/bin/chocolate-doom \
		-iwad $G/freedoom1.wad -config ~/doom/default.cfg -extraconfig ~/doom/extra.cfg \
		-nosound -nogui -timedemo demo1 > ~/doom.log 2>&1
	fps=$(sed -n 's/.*(\([0-9.]*\) fps).*/\1/p' ~/doom.log)
	[ -n "$fps" ] && say "doom $name $fps a second" || { say "doom $name: FAIL"; show ~/doom.log; }
}
# hear FILE: the microphone, for five seconds, once what it is beside runs
hear() { [ -z "$REAL" ] || { sleep "$2"; /bin/rec ~/"$1".wav 5 | sed 's/^/  | /'; }; }
if [ -n "$REAL" ]; then
	/bin/tone rec ~/quiet.wav $HZ 0 > /dev/null
	/bin/tone rec ~/alone.wav $HZ 50 > /dev/null # and leaves the volume there
fi
/bin/tone $HZ 900000 > ~/tone.log 2>&1 &
music=$!
say the music plays
hear doom 3 &
ear=$!
doom card
wait $ear
if [ -n "$REAL" ]; then
	hear page 15 &
	ear=$!
	$A run timeout 300 firefox-esr --profile "$P" --headless "$S/gl.html?card&close" > ~/ff.log 2>&1
	say page closed $?
	wait $ear
else
	web_open "/gl.html?card"
	web_title "gl done" 600 && say gl done || say gl: no page: FAIL
	wait $web_pid
	say page closed $?
fi
kill $music 2> /dev/null && say the music played on || { say "the music: FAIL"; show ~/tone.log; }
doom cpu LIBGL_ALWAYS_SOFTWARE=1 GALLIUM_DRIVER=llvmpipe
if [ -n "$REAL" ]; then
	$A run env LIBGL_ALWAYS_SOFTWARE=1 timeout 300 firefox-esr --profile "$P" --headless "$S/gl.html?cpu&close" > ~/ff.log 2>&1
	say page closed again $?
fi
$A rm > /dev/null 2>&1
say session done
