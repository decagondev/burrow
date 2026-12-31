# alpine-camera-host.sh - the host's side of alpine.sh's camera part
# (W60-S07, make camera-programs-smoke), sourced by tests/smoke/alpine.sh:
# a Logitech C920 of software on QEMU's usb-redir
# (tests/smoke/usbredir/webcam.py). After the boot part_check wants
# ffmpeg's picture to be one the camera sent, byte for byte, and the
# brightness v4l2-ctl set to have reached the camera.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S07).
CAMLOG="$W/alpine-camera-webcam.log"
python3 tests/smoke/usbredir/webcam.py c920 "$D/eye" > "$CAMLOG" 2>&1 &
SERVERS="$SERVERS $!"
for _ in $(seq 50); do [ -S "$D/eye" ] && break; sleep 0.1; done
QEMU_MORE="-device qemu-xhci,id=xhci -chardev socket,id=peer,path=$D/eye -device usb-redir,chardev=peer,id=eye,bus=xhci.0,port=1"
part_check() {
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/shot.jpg $W/alpine-camera-shot.jpg" "$ROOT" > /dev/null 2>&1
  cmp -s "$W/alpine-camera-shot.jpg" tests/smoke/usbredir/bars0.jpg || cmp -s "$W/alpine-camera-shot.jpg" tests/smoke/usbredir/bars1.jpg ||
    { echo "CAMERA FAIL: ffmpeg's picture is not one the camera sent"; cat "$CAMLOG"; return 1; }
  grep -q '^webcam: brightness 12$' "$CAMLOG" || { echo "CAMERA FAIL: the brightness never came"; cat "$CAMLOG"; return 1; }
  echo "CAMERA PASS (ffmpeg's picture is the camera's, v4l2-ctl's brightness arrived)"
}
