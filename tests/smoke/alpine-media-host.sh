# alpine-media-host.sh - the host's side of alpine.sh's media part
# (W53-S06), sourced by tests/smoke/alpine.sh with $D, $W, $ROOT and $WAV
# set: writes photo.png and drawing.svg (tests/smoke/alpine_files.py) into
# burrow's home (tone.wav is there for every part). After the boot
# part_check copies off the root the PPM the session made of GIMP's JPEG
# and Inkscape's PNG, checks both against
# tests/smoke/expect/alpine-media-files.screen, and has checkwav.py hear
# the clip's tone pair, played by mpv through ALSA's pcm_oss, in QEMU's
# recording. Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S06).
python3 tests/smoke/alpine_files.py media "$D"
HOMEFILES="$HOMEFILES tone.wav photo.png drawing.svg"
part_check() {
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/photo-jpg.ppm $W/screen-alpine-media-jpg.ppm" "$ROOT" > /dev/null 2>&1
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/drawing.png $W/alpine-media-drawing.png" "$ROOT" > /dev/null 2>&1
  python3 tests/smoke/png2ppm.py "$W/alpine-media-drawing.png" "$W/screen-alpine-media-svg.ppm" &&
    python3 tests/smoke/checkscreen.py tests/smoke/expect/alpine-media-files.screen ||
    { echo "ALPINE MEDIA FAIL: GIMP's JPEG or Inkscape's PNG is not the picture"; return 1; }
  python3 tests/smoke/checkwav.py "$WAV" tones 1 || { echo "ALPINE MEDIA FAIL: mpv's tone not heard"; return 1; }
  echo "ALPINE MEDIA PASS (GIMP's JPEG and Inkscape's PNG match, mpv's tone heard)"
}
