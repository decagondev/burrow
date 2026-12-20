#!/bin/sh
# alpine-session.sh - make alpine-smoke's X session (W52-S03..S05), run by
# burrow's ~/.xinitrc beside dwm with its output on /dev/tty1, so the keys
# file only waits, takes screendumps and types into each window
# (tests/smoke/keys/alpine.keys). Makes the keep-id container once the X
# socket exists (so its bind is real, PIT-219), installs the GTK and Qt
# programs from the host's mirror, then opens each in turn and waits for
# the keys file to close it: ristretto on ~/red.png (glycin's bwrap
# sandbox), mousepad on ~/note.txt, galculator, qterminal, qalculate-qt.
# Each prints "alpine: <name> up" once xfocus finds its window and
# "alpine: <name> closed" when it ends; then the checks of what they did.
# Written to the root by tests/smoke/alpine.sh. Never installs anything
# outside the container. Docs: WAVE-52-alpine-containers.md (S04).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
say() { echo "alpine: $*"; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; cat ~/create.log; }
$A add ristretto mousepad galculator qterminal qalculate-qt font-dejavu dbus xdpyinfo > ~/add.log 2>&1
say added $?
tail -2 ~/add.log
$A run sh -c '[ -S /tmp/.X11-unix/X0 ] && echo alpine: x socket inside'
$A run xdpyinfo -ext MIT-SHM 2>&1 | grep -m1 'MIT-SHM' && say mit-shm queried
# a container started again after a stop: rootless podman mounts its overlay
# again over a work dir it must own (BUG-0226)
podman stop -t 0 alpine > ~/stop.log 2>&1 && $A run sh -c : && say restarted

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
		tail -15 ~/"$name".log
		kill $pid 2> /dev/null
	fi
	wait $pid
	say "$name closed"
}
# ristretto without its thumbnail bar, so without its dialog that no
# thumbnailer (Tumbler) runs, which would take dwm's focus and Alt+Shift+C
C=~/.config/xfce4/xfconf/xfce-perchannel-xml
mkdir -p $C && cat > $C/ristretto.xml <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<channel name="ristretto" version="1.0">
  <property name="window" type="empty">
    <property name="thumbnails" type="empty">
      <property name="show" type="bool" value="false"/>
    </property>
  </property>
  <property name="errors" type="empty">
    <property name="missing-thumbnailer" type="bool" value="false"/>
  </property>
</channel>
EOF
window ristretto Ristretto ~/red.png # its instance is org.xfce.ristretto
window mousepad Org.xfce.mousepad ~/note.txt
window galculator galculator
window qterminal qterminal
window qalculate-qt qalculate-qt

# sound (S05): ~/tone.wav (440 Hz, then 880 Hz) through OSS (mpg123) and
# ALSA's pcm_oss (aplay, sox's play; burrow-apk's /etc/asound.conf), each
# heard by checkwav.py in QEMU's recording; amixer through ctl_oss. Then
# /dev/dsp's one opener (PIT-216): while play holds it on a 300 Hz note,
# mpg123 and aplay must fail and say so, and nothing may hang.
# a program's own error is shown with FAIL and PANIC spelled apart, so the
# smoke stops at a missing marker, not at sox's "play FAIL ..." line
show() { tail -3 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
$A add mpg123 sox alsa-plugins alsa-utils lame > ~/sound-add.log 2>&1
say sound added $?
$A run lame --quiet ~/tone.wav ~/tone.mp3 && say mp3 made
$A run mpg123 -q -o oss ~/tone.mp3 > ~/mpg123.log 2>&1 && say mpg123 played || show ~/mpg123.log
sleep 1
$A run aplay -q ~/tone.wav > ~/aplay.log 2>&1 && say aplay played || show ~/aplay.log
sleep 1
$A run sh -c 'AUDIODRIVER=alsa play -q ~/tone.wav' > ~/play.log 2>&1 && say play played || show ~/play.log
sleep 1
$A run amixer -q sset PCM 40% > ~/amixer.log 2>&1
$A run amixer sget PCM >> ~/amixer.log 2>&1
grep -q '\[40%\]' ~/amixer.log && say amixer set pcm 40 || show ~/amixer.log
# the holder plays until ~/hold.stop appears, not for a fixed time: on one
# CPU each program's start in the container takes seconds
rm -f ~/hold.stop
$A run sh -c 'AUDIODRIVER=alsa play -q -n synth 120 sine 300 & p=$!
	while [ ! -e ~/hold.stop ] && kill -0 $p; do sleep 0.2; done; kill $p; wait $p; :' > ~/hold.log 2>&1 &
hold=$!
sleep 3
# (without -q: mpg123 names the device only then; musl's EBUSY is
# "Resource busy", glibc's "Device or resource busy")
$A run mpg123 -o oss ~/tone.mp3 > ~/busy-mpg123.log 2>&1 && say mpg123 played while held || {
	grep -q "Can't open default sound device" ~/busy-mpg123.log && say mpg123 refused: no device || show ~/busy-mpg123.log; }
$A run aplay -q ~/tone.wav > ~/busy-aplay.log 2>&1 && say aplay played while held || {
	grep -q 'Resource busy' ~/busy-aplay.log && say aplay refused: busy || show ~/busy-aplay.log; }
touch ~/hold.stop
wait $hold && say holder done || show ~/hold.log

grep -q 'changed in alpine' ~/note.txt && say note saved
grep -q '^3\.25' ~/release.txt && say release "$(cat ~/release.txt)"
if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
$A rm > /dev/null 2>&1
say session done
