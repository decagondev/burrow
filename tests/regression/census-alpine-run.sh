#!/bin/sh
# census-alpine-run.sh - W52-S01: the steps of Alpine's census, run inside
# the pinned Alpine 3.25 image by tests/regression/census-alpine.sh, with
# the package cache at /mirror (read-only, the only repository), the
# packages list at /work/packages.txt, a test page and image in /work, and
# the traces written to /out. No network. Each program runs under strace
# (-f) inside a timeout; a step prints `ac: <name> exit <status>`, and the
# host checks the ones that must succeed. GUI programs draw on a headless
# X (Xvfb, untraced) inside dbus-run-session, as burrow-apk starts them
# (S04); the sound programs find no /dev/dsp here, so their calls run up
# to the open. Never writes outside the container but to /out.
# Usage (by census-alpine.sh only): sh /work/census-alpine-run.sh
# Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S01).
set -u
REPOS="--no-cache --repositories-file /dev/null -X /mirror/v3.25/main -X /mirror/v3.25/community"
apk add -q $REPOS strace util-linux-misc > /out/setup.log 2>&1 || { echo "ac: setup failed"; cat /out/setup.log; exit 1; }
T() { n=$1 t=$2; shift 2; timeout -s KILL "$t" strace -f -qq -s 256 -o "/out/$n.strace" "$@" > "/out/$n.stdout" 2>&1; echo "ac: $n exit $?"; }
# in a pseudo-terminal: the program under strace inside script(1), so script's own calls are not counted
PT() { n=$1 t=$2; shift 2; TERM=xterm timeout -s KILL "$((t + 5))" script -q -c "strace -f -qq -s 256 -o /out/$n.strace timeout $t $*" /dev/null > "/out/$n.stdout" 2>&1; echo "ac: $n exit $?"; }

# apk itself: every package of the list into the image, from the mirror only
T apk 900 apk add $REPOS $(sed 's/#.*//' /work/packages.txt)

# terminal programs, stopped by timeout's SIGTERM
PT mc 4 mc -u
PT htop 3 htop
PT ncdu 3 ncdu /usr/share

# GUI programs on a headless X, each in its own session bus
Xvfb :9 -screen 0 1024x768x24 -nolisten tcp > /out/xvfb.log 2>&1 &
sleep 2
export DISPLAY=:9 HOME=/tmp/home LANG=C.UTF-8
mkdir -p "$HOME"
G() { n=$1 t=$2; shift 2; T "$n" "$((t + 10))" dbus-run-session -- timeout "$t" "$@"; }
G mousepad 10 mousepad /work/page.html
G galculator 10 galculator
G ristretto 12 ristretto /work/red.png
G qterminal 12 qterminal
G qalculate 12 qalculate-qt
T xdpyinfo 10 xdpyinfo -ext MIT-SHM

# sound: OSS directly, ALSA through alsa-plugins' pcm_oss and ctl_oss
printf 'pcm.!default { type oss device /dev/dsp }\nctl.!default { type oss device /dev/mixer }\n' > /etc/asound.conf
sox -n /tmp/tone.wav synth 1 sine 440 && lame -S /tmp/tone.wav /tmp/tone.mp3
T mpg123 10 mpg123 -o oss /tmp/tone.mp3
T aplay 10 aplay /tmp/tone.wav
T play 10 play -q /tmp/tone.wav
T amixer 10 amixer sset Master 50%

# Firefox ESR: a headless screenshot, then a window for 40 s
T ffheadless 180 firefox-esr --headless --screenshot /out/ff.png file:///work/page.html
G ffwindow 40 firefox-esr --new-instance file:///work/page.html
echo "ac: done"
