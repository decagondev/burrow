# alpine-webapp-host.sh - the host's side of alpine.sh's webapp part
# (W60-S09, make webapp-smoke), sourced by tests/smoke/alpine.sh: the chat
# server (alpine-web-host.sh). After the boot part_check wants the line
# typed into the window to have come, and the second start to have had the
# first one's messages: the program keeps its profile, and so its sign-in.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S09).
. tests/smoke/alpine-web-host.sh
part_check() {
  web_checks kept notification back || return 1
  grep -q '^message 1 burrow: hello from burrow$' "$CHATLOG" || { echo "WEBAPP FAIL: the line typed on Burrow never came"; return 1; }
  grep -q '^check kept ok 3 messages' "$CHATLOG" || { echo "WEBAPP FAIL: the second start had not the first one's messages"; return 1; }
  # Firefox's pictures for the new tab's page load it unseen, with nothing kept
  [ "$(grep -c '^check kept' "$CHATLOG")" -eq 2 ] || { echo "WEBAPP FAIL: the page was loaded more often than it was started"; return 1; }
  echo "WEBAPP PASS (started from dmenu twice, its messages kept)"
}
