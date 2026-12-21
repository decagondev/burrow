# alpine-office-host.sh - the host's side of alpine.sh's office part
# (W53-S03), sourced by tests/smoke/alpine.sh with $D (the files for
# burrow's home) set: writes letter.docx and sheet.xlsx
# (tests/smoke/alpine_files.py) and names them in HOMEFILES. The session
# checks the conversions itself, so part_check has only the times to show.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S03).
python3 tests/smoke/alpine_files.py office "$D"
HOMEFILES="$HOMEFILES letter.docx sheet.xlsx"
part_check() {
  grep -a 'alpine: .*\( s\b\|installed in\)' "$W/smoke-alpine-office.log" | grep -av 'wait \|type ' | sed 's/^/office: /' || true
  echo "ALPINE OFFICE PASS (converted, computed and saved on Burrow)"
}
