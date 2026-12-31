# alpine-chat-host.sh - the host's side of alpine.sh's chat part (W60-S01,
# make chat-smoke), sourced by tests/smoke/alpine.sh: the chat server
# (alpine-web-host.sh) and a picture for the page to send. After the boot
# part_check wants every check of the page to have come back good, the
# line typed on Burrow at the server, a second connection that missed one
# message, the picture byte for byte, and at the second start the messages
# kept from the first. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md.
. tests/smoke/alpine-web-host.sh
head -c 3000000 /dev/urandom > "$D/report.bin"
HOMEFILES="$HOMEFILES report.bin"
part_check() {
  web_checks kept secure emoji wasm worker notification paste back file || return 1
  grep -q '^message 1 burrow: hello from burrow$' "$CHATLOG" || { echo "CHAT FAIL: the line typed on Burrow never came"; return 1; }
  grep -q '^join after 2 missed [01]$' "$CHATLOG" || { echo "CHAT FAIL: the page did not come back after message 2"; return 1; }
  cmp "$D/report.bin" "$CHATFILES"/file-* || { echo "CHAT FAIL: the file is another one"; return 1; }
  [ "$(grep -c '^check kept ok' "$CHATLOG")" = 2 ] && grep -q '^check kept ok 3 messages' "$CHATLOG" ||
    { echo "CHAT FAIL: the second start did not have the first one's messages"; return 1; }
  echo "CHAT PASS (a message each way, the connection cut and back, a file, a notification, the messages kept)"
}
