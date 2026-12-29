# alpine-print-host.sh - the host's side of alpine.sh's print part (W56-S08,
# make print-programs-smoke), sourced by tests/smoke/alpine.sh with $D (the
# files for burrow's home) set: runs the printer (print-programs.py), adds
# the EMUDATA, GTKDATA and QTDATA disks, writes the documents, and after
# the boot checks the pages the printer kept.
# Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S08).
PP=$(free_port) PI=$(free_port)
python3 tests/smoke/print-programs.py serve build "$PP" "$PI" "$D/printer" > "$W/print-programs-host.log" 2>&1 &
SERVERS=$!
sleep 1; kill -0 $SERVERS || { cat "$W/print-programs-host.log"; echo "PRINT PROGRAMS FAIL: no printer"; exit 1; }
for i in emu gtk qt; do QEMU_MORE="${QEMU_MORE:-} -drive file=build/$i-data.img,format=raw,if=virtio,snapshot=on"; done
sed "s/@PORT@/$PP/g" "$KEYS" > "$W/alpine-print.keys"
KEYS="$W/alpine-print.keys"
python3 tests/smoke/alpine_files.py office "$D"
python3 tests/smoke/alpine_files.py docs "$D"
python3 - "$D" <<'P'
import sys
for name, short in (("blocks.txt", 10), ("ratio.txt", 5)):
    open(sys.argv[1] + "/" + name, "w", encoding="utf8").write("\u2588" * 20 + "\n\n\n" + "\u2588" * short + "\n")
P
HOMEFILES="$HOMEFILES letter.docx doc.pdf blocks.txt ratio.txt"
part_check() { python3 tests/smoke/print-programs.py check "$D/printer" "$W/print-programs-"; }
