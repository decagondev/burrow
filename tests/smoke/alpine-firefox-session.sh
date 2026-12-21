#!/bin/sh
# alpine-firefox-session.sh - make alpine-smoke's second boot (W52-S06):
# Firefox ESR from the Alpine container in dwm, run by burrow's ~/.xinitrc
# beside dwm with its output on /dev/tty1, while
# tests/smoke/keys/alpine-firefox.keys waits, takes screendumps and types.
# tests/smoke/alpine.sh writes it to the root with the host's ports in
# place of @PORT@ (HTTP) and @TLSPORT@ (HTTPS, a certificate for 10.0.2.2
# whose CA is ~/ca.pem). Makes the keep-id container, installs Firefox
# from the host's mirror (burrow-apk writes its W^X setting, which is
# checked here, not set by the profile), gives Firefox the CA through
# policies.json, then: a headless screenshot of the host's script page
# (~/ff.png, its pixels checked by alpine.sh after the boot); a window on
# the HTTPS page, found by its title; a second tab the keys open on the
# long page; and Firefox started again on the kept profile, which must
# restore that tab. Prints the start times and memory it sees, and pasta's
# errors (its log in the home). Never
# installs anything outside the container. Docs: WAVE-52-alpine-containers.md (S06).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
H=http://10.0.2.2:@PORT@
S=https://10.0.2.2:@TLSPORT@
P=$HOME/.ffprof
say() { echo "alpine: $*"; }
show() { tail -${2:-8} "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g; s/^/  | /'; }
secs() { echo $(( $(date +%s) - $1 )); }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
# pasta (the container's network) logs to the home, not to a syslog Burrow
# lacks: its errors are shown at the end (BUG-0247 was found so)
printf '[network]\npasta_options = ["--log-file", "%s/pasta.log"]\n' "$HOME" > ~/pasta.conf
export CONTAINERS_CONF_OVERRIDE=$HOME/pasta.conf
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
t0=$(date +%s)
$A add firefox-esr font-dejavu dbus > ~/add.log 2>&1
say firefox added $?
say firefox added in $(secs $t0) s
$A run sh -c 'grep -q content_process_write_protect_code /usr/lib/firefox-esr/defaults/pref/burrow-wx.js' && say wx setting in place
# the CA through Firefox's policies (Firefox keeps its own certificate store)
printf '{"policies": {"Certificates": {"Install": ["%s/ca.pem"]}}}\n' "$HOME" |
	podman exec -i -u 0 alpine sh -c 'mkdir -p /usr/lib/firefox-esr/distribution && cat > /usr/lib/firefox-esr/distribution/policies.json' &&
	say ca policy written
# the profile: no first-run pages (they want the internet), no prompt on
# closing two tabs, and the last session restored at the next start
mkdir -p $P
cat > $P/user.js <<'EOF'
user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("startup.homepage_welcome_url", "");
user_pref("datareporting.policy.dataSubmissionPolicyBypassNotification", true);
user_pref("browser.tabs.warnOnClose", false);
user_pref("browser.warnOnQuit", false);
user_pref("browser.startup.page", 3);
user_pref("browser.sessionstore.resume_from_crash", true);
user_pref("app.update.enabled", false);
EOF

# headless: the script page (its script turns the page from red to blue)
t0=$(date +%s)
$A run timeout 600 firefox-esr --profile $P --headless --screenshot ~/ff.png $H/script.html > ~/ffh.log 2>&1
rc=$?
[ -s ~/ff.png ] && say headless shot rc $rc || { say headless: no png rc $rc; show ~/ffh.log; }
say headless took $(secs $t0) s

# a window on the HTTPS page: its title, not an error page's, means the
# certificate was trusted
t0=$(date +%s)
# Firefox's own log of the load, shown if the page does not come up
$A run env MOZ_LOG=timestamp,nsHttp:3,pipnss:3,nsSocketTransport:3 MOZ_LOG_FILE=$HOME/ffw.moz \
	firefox-esr --profile $P $S/secure.html > ~/ffw.log 2>&1 &
pid=$!
if $X -w -t 600 "Served over TLS — Mozilla Firefox" > ~/ffw.xfocus 2>&1; then
	say secure page up
	say window up in $(secs $t0) s
else
	say secure page: no window
	show ~/ffw.xfocus
	show ~/ffw.log
	grep -h "E/\|cond=8\|rror" ~/ffw.moz* 2> /dev/null | tail -20 | cut -c1-200 | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g; s/^/  | moz /'
fi
# the keys open a second tab on the long page
$X -w -t 600 "A long page — Mozilla Firefox" > ~/fft.xfocus 2>&1 && say second tab up || show ~/fft.xfocus
# the content sandbox: each content process under seccomp (W38) and in a
# user namespace of its own, inside the container's
$A run sh -c 'mu=$(readlink /proc/$(pgrep -o firefox-esr)/ns/user); n=0 s=0 u=0
	for p in $(pgrep -f -- -contentproc); do n=$((n + 1))
		grep -q "^Seccomp:[[:space:]]*2" /proc/$p/status && s=$((s + 1))
		[ "$(readlink /proc/$p/ns/user)" != "$mu" ] && u=$((u + 1)); done
	echo $n $s $u' > ~/ffsandbox.txt 2>&1
set -- $(cat ~/ffsandbox.txt) 0 0 0
say content processes $1 under seccomp $2 in own user namespace $3
[ "$1" -gt 0 ] && [ "$2" = "$1" ] && [ "$3" = "$1" ] && say content sandboxed
# memory: the container's processes' RSS (shared pages counted in each),
# the container's cgroup peak if it has one, and the machine's use
$A run sh -c 'ps -o rss,args | awk "NR > 1 { k += \$1; n++ } END { print n, k }"' > ~/ffmem.txt 2>&1
say container processes and rss kib $(cat ~/ffmem.txt)
say cgroup peak bytes $($A run sh -c 'cat /sys/fs/cgroup/memory.peak 2>/dev/null || echo none')
awk '/^MemTotal:/ { t = $2 } /^MemAvailable:/ { a = $2 } END { print "alpine: memory used mib", int((t - a) / 1024) }' /proc/meminfo
wait $pid
say firefox closed $?

# again on the kept profile: the long page's tab comes back
t0=$(date +%s)
$A run firefox-esr --profile $P > ~/ffw2.log 2>&1 &
pid=$!
if $X -w -t 600 "A long page — Mozilla Firefox" > ~/ffw2.xfocus 2>&1; then
	say session restored
	say window again in $(secs $t0) s
else
	say restore: no window
	show ~/ffw2.xfocus
	show ~/ffw2.log
fi
wait $pid
say firefox closed again $?
[ -f $P/places.sqlite ] && say profile kept
if grep -l 'BadAccess' ~/ff*.log; then say BadAccess seen; else say no BadAccess; fi
grep -i 'error' ~/pasta.log | tail -5 | sed 's/^/alpine: pasta said: /'
pgrep pasta > /dev/null || pgrep passt > /dev/null && say pasta alive
$A rm > /dev/null 2>&1
say session done
