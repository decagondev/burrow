# alpine-web-lib.sh - what W60's Firefox sessions share (chat, sound,
# calls), sourced from burrow's home by tests/smoke/alpine-<part>-session.sh
# (alpine-web-host.sh puts it there with the host's port in place of
# @TLSPORT@). web_setup makes the keep-id container and installs Firefox
# and the packages named, gives Firefox the host's CA and leave to show
# notifications, use the microphone and the camera and start sound by
# itself on the host's pages through policies.json, and writes the profile;
# web_open starts it on a page; web_title waits for a window whose title is
# the page's. The profile takes no thumbnails: Firefox makes them by loading
# a page again unseen, with storage of its own, and the server would count it.
# Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S01).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
S=https://10.0.2.2:@TLSPORT@
P=$HOME/.ffprof
say() { echo "alpine: $*"; }
show() { tail -${2:-8} "$1" | cut -c1-300 | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g; s/^/  | /'; }
web_setup() {
	i=0
	while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
	$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
	$A add firefox-esr font-dejavu dbus "$@" > ~/add.log 2>&1
	say added $?
	printf '{"policies": {"Certificates": {"Install": ["%s/ca.pem"]}, "Permissions": {
		"Notifications": {"Allow": ["%s"]}, "Microphone": {"Allow": ["%s"]}, "Camera": {"Allow": ["%s"]},
		"Autoplay": {"Default": "allow-audio-video"}}}}\n' "$HOME" "$S" "$S" "$S" |
		podman exec -i -u 0 alpine sh -c 'mkdir -p /usr/lib/firefox-esr/distribution && cat > /usr/lib/firefox-esr/distribution/policies.json' &&
		say policies written
	mkdir -p "$P"
	cat > "$P/user.js" <<-'END'
	user_pref("browser.aboutwelcome.enabled", false);
	user_pref("browser.startup.homepage_override.mstone", "ignore");
	user_pref("startup.homepage_welcome_url", "");
	user_pref("datareporting.policy.dataSubmissionPolicyBypassNotification", true);
	user_pref("browser.tabs.warnOnClose", false);
	user_pref("browser.warnOnQuit", false);
	user_pref("app.update.enabled", false);
	user_pref("browser.pagethumbnails.capturing_disabled", true);
	END
}
# web_open PAGE: Firefox on it, in the background; $web_pid ends with it
web_open() {
	$A run firefox-esr --profile "$P" "$S$1" > ~/ff.log 2>&1 &
	web_pid=$!
}
# web_title TITLE [seconds]: a Firefox window whose page has that title
web_title() {
	$X -w -t "${2:-300}" "$1 — Mozilla Firefox" > ~/web.xfocus 2>&1 && return 0
	show ~/web.xfocus
	show ~/ff.log
	return 1
}
