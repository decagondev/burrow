#!/bin/sh
# alpine-media-session.sh - the X session of alpine-programs-smoke's media
# part (W53-S06), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1, so the keys file (tests/smoke/keys/alpine-media.keys) only
# waits, takes screendumps and closes windows. Makes the keep-id container
# once the X socket exists, installs mpv, GIMP, Inkscape and ffmpeg from
# the host's mirror, then: ffmpeg makes ~/clip.mkv, six seconds of
# #2060d0 with ~/tone.wav's 440 Hz then 880 Hz as its sound; GIMP 3's
# console exports ~/photo.png as ~/photo.jpg by Script-Fu, which ffmpeg
# turns into ~/photo-jpg.ppm for the host's pixel check; Inkscape exports
# ~/drawing.svg as ~/drawing.png; mpv starts five times. Then windows: mpv plays the clip
# (sound through ALSA's pcm_oss to /dev/dsp; --keep-open holds the last
# frame until the keys press q) and says how many frames it dropped, GIMP
# shows photo.png and Inkscape drawing.svg. mpv looks for PulseAudio as it
# starts, whose mutexes need futex's PI operations (BUG-0261). Each window prints
# "alpine: <name> up" once xfocus finds it and "alpine: <name> closed"
# when it ends. Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S06).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add mpv gimp inkscape ffmpeg alsa-plugins font-dejavu dbus > ~/add.log 2>&1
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
		cat ~/"$name".xfocus
		show ~/"$name".log
		say "$name: no window: FAIL" # the keys would wait for it: stop here
		kill $pid 2> /dev/null
	fi
	wait $pid
	say "$name closed"
}

t0=$(date +%s)
$A run ffmpeg -loglevel error -f lavfi -i color=c=0x2060d0:s=640x480:r=25:d=6 -i ~/tone.wav \
	-c:v mpeg4 -q:v 2 -c:a pcm_s16le ~/clip.mkv > ~/ffmpeg.log 2>&1 &&
	say "clip made in $(($(date +%s) - t0)) s" || show ~/ffmpeg.log
t0=$(date +%s)
$A run gimp-console -n -i --batch-interpreter=plug-in-script-fu-eval \
	-b "(let* ((img (car (gimp-file-load RUN-NONINTERACTIVE \"$HOME/photo.png\")))) (gimp-file-save RUN-NONINTERACTIVE img \"$HOME/photo.jpg\" -1))" \
	-b '(gimp-quit 0)' > ~/gimp-batch.log 2>&1
[ -s ~/photo.jpg ] && say "gimp exported photo.jpg in $(($(date +%s) - t0)) s" || show ~/gimp-batch.log
$A run ffmpeg -loglevel error -y -i ~/photo.jpg ~/photo-jpg.ppm > ~/jpg-ppm.log 2>&1 || show ~/jpg-ppm.log
t0=$(date +%s)
$A run inkscape ~/drawing.svg --export-filename="$HOME/drawing.png" > ~/inkscape-export.log 2>&1
[ -s ~/drawing.png ] && say "inkscape exported drawing.png in $(($(date +%s) - t0)) s" || show ~/inkscape-export.log

# Five short starts: each runs eight LuaJITs at once, which used to be given
# the same memory (BUG-0264)
i=0 good=0
while [ $i -lt 5 ]; do
	i=$((i + 1))
	if $A run mpv --vo=null --ao=null --length=0.2 ~/clip.mkv > ~/mpv-start.log 2>&1; then
		good=$((good + 1))
	else
		show ~/mpv-start.log
	fi
done
say "mpv started $good times of 5"
t0=$(date +%s)
# mpv keeps 85 ms of sound at the card unless told; a busy CPU takes longer (BUG-0271)
window mpv mpv --vo=x11 --ao=alsa --alsa-buffer-time=1000000 --keep-open=yes ~/clip.mkv
say "mpv ran $(($(date +%s) - t0)) s"
grep -a -E 'Assertion|Aborting' ~/mpv.log | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'
# mpv's status line names dropped frames only when there were some
drop=$(tr '\r' '\n' < ~/mpv.log | sed -n 's/.*Dropped: \([0-9]*\).*/\1/p' | tail -1)
say "mpv dropped ${drop:-0} frames"
window gimp gimp --no-splash ~/photo.png
grep -a 'GIMP-Error' ~/gimp.log | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'
window inkscape org.inkscape.Inkscape ~/drawing.svg

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
$A rm > /dev/null 2>&1
say session done
