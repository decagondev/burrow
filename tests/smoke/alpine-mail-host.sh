# alpine-mail-host.sh - the host's side of alpine.sh's mail part (W53-S07),
# sourced by tests/smoke/alpine.sh with $D, $W and $ROOT set: writes the
# mails, Thunderbird's mbox, the feed and the appointment
# (tests/smoke/alpine_files.py), gives burrow's home all but the feed, and
# starts, on free loopback ports the guest reaches as 10.0.2.2, an HTTP
# server for the feed and tests/smoke/mail-sink.py, whose mails go to
# $W/alpine-mail-sink. After the boot part_check wants exactly one mail
# there: neomutt's reply to Alice, with its subject, its threading header,
# the line the session's editor wrote and Alice's line quoted.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S07).
python3 tests/smoke/alpine_files.py mail "$D"
mkdir "$D/www" && cp "$D/feed.xml" "$D/www/"
SINK="$W/alpine-mail-sink"
rm -rf "$SINK" && mkdir "$SINK"
MAILPORT=$(free_port) HP=$(free_port)
python3 tests/smoke/mail-sink.py "$MAILPORT" "$SINK" > "$W/alpine-mail-smtp.log" 2>&1 &
SERVERS="$SERVERS $!"
python3 -m http.server "$HP" --bind 127.0.0.1 --directory "$D/www" > "$W/alpine-www.log" 2>&1 &
SERVERS="$SERVERS $!"
sed -i "s/@MAILPORT@/$MAILPORT/g; s/@PORT@/$HP/g" "$D/session.sh"
HOMEFILES="$HOMEFILES mail1.eml mail2.eml mail3.eml inbox.mbox event.ics"
part_check() {
  n=$(ls "$SINK" | grep -c '\.eml$' || true)
  [ "$n" = 1 ] || { echo "ALPINE MAIL FAIL: the host's sink holds $n mails, want 1"; return 1; }
  for want in 'Subject: Re: Lunch on Thursday' 'To: Alice <alice@example.org>' 'In-Reply-To: <1@example.org>' \
    'Thursday is fine, from Burrow.' '> Shall we have lunch on Thursday?'; do
    grep -qF -- "$want" "$SINK/mail-1.eml" || { echo "ALPINE MAIL FAIL: the reply lacks: $want"; return 1; }
  done
  [ "$(cat "$SINK/mail-1.env")" = "$(printf 'from burrow@example.org\nto alice@example.org')" ] ||
    { echo "ALPINE MAIL FAIL: the envelope is: $(cat "$SINK/mail-1.env")"; return 1; }
  echo "ALPINE MAIL PASS (neomutt's reply reached the host through msmtp)"
}
