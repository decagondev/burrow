#!/bin/sh
# alpine-camera-session.sh - make camera-programs-smoke's session (W60-S07):
# Alpine's v4l2-ctl and v4l2-compliance ask the camera what it is, ffmpeg
# copies one of its pictures to ~/shot.jpg, mpv shows it until the keys
# close it. Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S07).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
say() { echo "alpine: $*"; }
show() { tail -${2:-8} "$1" | cut -c1-200 | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g; s/^/  | /'; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add v4l-utils ffmpeg mpv font-dejavu dbus > ~/add.log 2>&1
say added $?
$A run v4l2-ctl --list-devices > ~/list.log 2>&1
grep -q 'C920' ~/list.log && grep -q '/dev/video0' ~/list.log && say v4l2-ctl lists it || show ~/list.log
$A run v4l2-ctl --list-formats-ext > ~/formats.log 2>&1
say "v4l2-ctl: $(grep -c Size: ~/formats.log) sizes, $(grep -c Interval: ~/formats.log) rates"
$A run v4l2-ctl --set-ctrl brightness=12 > ~/set.log 2>&1; show ~/set.log
say "brightness: $($A run v4l2-ctl --get-ctrl brightness 2>&1)"
$A run v4l2-compliance -d /dev/video0 -s 20 > ~/compliance.log 2>&1
grep -a -B1 -A2 -i 'fail' ~/compliance.log | grep -v '^--' | sed 's/FAIL/F-AIL/g; s/^/  | /' | cut -c1-200
say "compliance: $(grep -a '^Total' ~/compliance.log | sed 's/FAIL/F-AIL/g')"
$A run ffmpeg -loglevel error -y -f v4l2 -input_format mjpeg -video_size 640x480 -i /dev/video0 -frames:v 1 -c copy -f image2 ~/shot.jpg > ~/ffmpeg.log 2>&1 < /dev/null
[ -s ~/shot.jpg ] && say ffmpeg took a picture || show ~/ffmpeg.log
$A run mpv --vo=x11 --profile=low-latency --untimed --demuxer-lavf-o=input_format=mjpeg,video_size=640x480 av://v4l2:/dev/video0 > ~/mpv.log 2>&1 &
pid=$!
$X -w -t 300 mpv > ~/mpv.xfocus 2>&1 && say mpv up || { show ~/mpv.log; say "mpv: no window: FAIL"; kill $pid 2> /dev/null; }
wait $pid
say mpv closed
$A rm > /dev/null 2>&1
say session done
