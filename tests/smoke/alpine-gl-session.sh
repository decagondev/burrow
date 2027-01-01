#!/bin/sh
# alpine-gl-session.sh - make browser-gl-smoke's session (W61-S10): Firefox
# from Alpine in dwm on the host's gl.html, run by burrow's ~/.xinitrc with
# its output on /dev/tty1. First as it comes, drawing with the graphics
# card through the container's /dev/dri; then told to draw with the CPU.
# With ~/headless (make real-browser-smoke) both are without a window.
# Says which of its processes hold the card open. Never installs anything
# outside the container. Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S10).
. ~/web-lib.sh
web_setup
echo 'user_pref("webgl.sanitize-unmasked-renderer", false);' >> "$P/user.js"
# what the container sees of the card
$A run ls -lL /dev/dri/ | sed 's/^/  | /'
held() { # how many processes of the container hold a render node
	$A run sh -c 'n=0; for p in /proc/[0-9]*; do ls -l $p/fd 2> /dev/null | grep -q "dri/renderD" && n=$((n + 1)); done; echo $n'
}
if [ -f ~/headless ]; then # make real-browser-smoke: the chip has no screen here
	echo 'user_pref("dom.allow_scripts_to_close_windows", true);' >> "$P/user.js"
	$A run timeout 300 firefox-esr --profile "$P" --headless "$S/gl.html?card&close" > ~/ff.log 2>&1 &
	sleep 15
	say "programs with the card open: $(held)"
	wait $!
	say headless closed $?
	show ~/ff.log 4
	$A run env LIBGL_ALWAYS_SOFTWARE=1 timeout 300 firefox-esr --profile "$P" --headless "$S/gl.html?cpu&close" > ~/ff.log 2>&1
	say headless closed again $?
	$A rm > /dev/null 2>&1
	say session done
	exit 0
fi
web_open "/gl.html?card"
web_title "gl done" 600 && say gl done || say gl: no page: FAIL
say "programs with the card open: $(held)"
say the card drew
wait $web_pid
say firefox closed $?
$A run env LIBGL_ALWAYS_SOFTWARE=1 firefox-esr --profile "$P" "$S/gl.html?cpu" > ~/ff.log 2>&1 &
web_pid=$!
web_title "gl done" 600 && say gl done again || say gl: no second page: FAIL
wait $web_pid
say firefox closed again $?
$A rm > /dev/null 2>&1
say session done
