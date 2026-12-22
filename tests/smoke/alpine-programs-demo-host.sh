# alpine-programs-demo-host.sh - the host's side of the M53 demo (W53-S08),
# sourced by tests/smoke/alpine.sh with $D, $W, $ROOT and $WAV set: gives
# burrow's home a letter (tests/smoke/alpine_files.py) beside tone.wav,
# adds DEVDATA (Burrow's git) to the boot's drives, and starts
# tests/smoke/mail-sink.py on a free loopback port. After the boot
# part_check wants one mail in the sink, to Alice, whose two attachments
# are the letter's PDF and its signature byte for byte as the root holds
# them, and the clip's tone in QEMU's recording.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S08).
python3 tests/smoke/alpine_files.py office "$D"
SINK="$W/alpine-demo-sink"
rm -rf "$SINK" && mkdir "$SINK"
MAILPORT=$(free_port)
python3 tests/smoke/mail-sink.py "$MAILPORT" "$SINK" > "$W/alpine-demo-smtp.log" 2>&1 &
SERVERS="$SERVERS $!"
sed -i "s/@MAILPORT@/$MAILPORT/g" "$D/session.sh"
HOMEFILES="$HOMEFILES letter.docx tone.wav"
QEMU_MORE="${QEMU_MORE:-} -drive file=${DEV_IMG:-build/dev-data.img},format=raw,if=virtio,snapshot=on"
part_check() {
  for f in letter.pdf letter.pdf.asc; do
    PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/letters/$f $W/alpine-demo-$f" "$ROOT" > /dev/null 2>&1
  done
  python3 - "$SINK" "$W/alpine-demo-letter.pdf" "$W/alpine-demo-letter.pdf.asc" <<'EOP' || { echo "ALPINE PROGRAMS DEMO FAIL: the mail is not the signed letter"; return 1; }
import email, os, sys
sink, pdf, asc = sys.argv[1:]
mails = [f for f in os.listdir(sink) if f.endswith('.eml')]
assert mails == ['mail-1.eml'], mails
m = email.message_from_bytes(open(os.path.join(sink, 'mail-1.eml'), 'rb').read())
assert 'alice@example.org' in m['To'] and m['Subject'] == 'The letter, signed', (m['To'], m['Subject'])
parts = {p.get_filename(): p.get_payload(decode=True) for p in m.walk() if p.get_filename()}
assert sorted(parts) == ['letter.pdf', 'letter.pdf.asc'], sorted(parts)
want = open(pdf, 'rb').read()
assert want.startswith(b'%PDF') and parts['letter.pdf'] == want, 'the PDF differs'
sig = open(asc, 'rb').read()
assert b'BEGIN PGP SIGNATURE' in sig and parts['letter.pdf.asc'].split() == sig.split(), 'the signature differs'
EOP
  python3 tests/smoke/checkwav.py "$WAV" tones 1 || { echo "ALPINE PROGRAMS DEMO FAIL: mpv's tone not heard"; return 1; }
  echo "ALPINE PROGRAMS DEMO PASS (the signed letter reached the host, mpv's tone heard)"
}
