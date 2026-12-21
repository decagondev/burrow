# alpine-docs-host.sh - the host's side of alpine.sh's docs part (W53-S02),
# sourced by tests/smoke/alpine.sh with $D (the files for burrow's home),
# $W (the smoke's output) and $ROOT set: writes doc.pdf, wall.png and four
# pictures (tests/smoke/alpine_files.py) and names them in HOMEFILES; after
# the boot part_check copies mutool's page.png off the root and checks it
# against tests/smoke/expect/alpine-docs-page.screen.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S02).
python3 tests/smoke/alpine_files.py docs "$D"
HOMEFILES="$HOMEFILES doc.pdf wall.png pic1.png pic2.png pic3.png pic4.png"
part_check() {
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/page.png $W/alpine-docs-page.png" "$ROOT" > /dev/null 2>&1
  python3 tests/smoke/png2ppm.py "$W/alpine-docs-page.png" "$W/screen-alpine-docs-page.ppm" &&
    python3 tests/smoke/checkscreen.py tests/smoke/expect/alpine-docs-page.screen ||
    { echo "ALPINE DOCS FAIL: mutool's page is not page 1 of doc.pdf"; return 1; }
  echo "ALPINE DOCS PASS (mutool's page 1 matches)"
}
