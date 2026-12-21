#!/bin/sh
# alpine-demo-session.sh - the M52 demo's X session (W52-S07, make
# alpine-demo-smoke), run by burrow's ~/.xinitrc beside dwm with its output
# on /dev/tty1, while tests/smoke/keys/alpine-demo.keys waits, takes
# screendumps and types. tests/smoke/alpine.sh writes it to the root with
# the host's HTTP port in place of @PORT@. On a fresh root: the keep-id
# container from the host's registry, htop, ristretto, qterminal, mpg123
# and Firefox ESR from the host's mirror; htop in st beside Burrow's own
# btop (DEVDATA); ristretto and qterminal tiled in dwm; a tone through
# mpg123 (heard by alpine.sh after the boot); Firefox on the host's test
# page; qterminal exported and started from dmenu; and the container
# removed; once the home's files the programs wrote are removed too (a
# home keeps them on purpose), the root's used space must be back to what
# it was before the packages. Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S07),
# docs/06-guides/ALPINE.md.
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
ST=/opt/x11/bin/st
H=http://10.0.2.2:@PORT@
say() { echo "alpine: $*"; }
show() { tail -${2:-8} "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g; s/^/  | /'; }
used_mib() { sync; df -kP "$HOME" | awk 'NR == 2 { print int($3 / 1024) }'; }
# up NAME CLASS LOG: wait for CLASS's window and say "NAME up", else show why
up() {
	if $X -w -t 600 "$2" > ~/"$1".xfocus 2>&1; then say "$1 up"; else
		say "$1: no window"; show ~/"$1".xfocus; show "$3" 15; fi
}
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
u0=$(used_mib)
$A add htop ristretto qterminal mpg123 lame firefox-esr font-dejavu dbus > ~/add.log 2>&1
say added $?
u1=$(used_mib)
say packages take mib $((u1 - u0))

# a terminal program in st, beside Burrow's own btop in another st (a
# smaller font: btop wants 80 columns, and each st has half the screen)
F=monospace:pixelsize=10
$ST -f $F -n alpine-htop -e env TERM=xterm-256color $A run htop > ~/htop.log 2>&1 &
htop=$!
up htop alpine-htop ~/htop.log
$ST -f $F -n burrow-btop -e /opt/dev/bin/btop --force-utf -u 500 > ~/btop.log 2>&1 &
btop=$!
up btop burrow-btop ~/btop.log
say terminals up
wait $btop
say btop closed
wait $htop
say htop closed

# a GTK and a Qt window tiled side by side; the keys close qterminal by
# typing exit into it, then ristretto with Alt+Shift+C
C=~/.config/xfce4/xfconf/xfce-perchannel-xml
mkdir -p $C && cat > $C/ristretto.xml <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<channel name="ristretto" version="1.0">
  <property name="window" type="empty">
    <property name="thumbnails" type="empty">
      <property name="show" type="bool" value="false"/>
    </property>
  </property>
  <property name="errors" type="empty">
    <property name="missing-thumbnailer" type="bool" value="false"/>
  </property>
</channel>
EOF
$A run ristretto ~/red.png > ~/ristretto.log 2>&1 &
rist=$!
up ristretto Ristretto ~/ristretto.log
$A run qterminal > ~/qterminal.log 2>&1 &
qt=$!
up qterminal qterminal ~/qterminal.log
say tiled up
wait $qt
say qterminal closed
wait $rist
say ristretto closed

# sound: ~/tone.wav made an MP3 in the container, played through /dev/dsp
$A run lame --quiet ~/tone.wav ~/tone.mp3 && say mp3 made
$A run mpg123 -q -o oss ~/tone.mp3 > ~/mpg123.log 2>&1 && say mpg123 played || show ~/mpg123.log

# Firefox on the host's test page (no first-run pages: they want the internet)
P=$HOME/.ffprof
mkdir -p $P
cat > $P/user.js <<'EOF'
user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("startup.homepage_welcome_url", "");
user_pref("datareporting.policy.dataSubmissionPolicyBypassNotification", true);
user_pref("app.update.enabled", false);
EOF
$A run firefox-esr --profile $P $H/index.html > ~/firefox.log 2>&1 &
ff=$!
up firefox "Burrow test page — Mozilla Firefox" ~/firefox.log
wait $ff
say firefox closed

# a launcher in ~/.local/bin (first in dwm's PATH), started from dmenu
$A export qterminal > ~/export.log 2>&1 && [ -x ~/.local/bin/qterminal ] && say exported || show ~/export.log
up "qterminal from dmenu" qterminal ~/export.log
i=0
while [ ! -s ~/release.txt ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
grep -q '^3\.25' ~/release.txt && say release "$(cat ~/release.txt)"

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
# removed: the packages' space comes back (the image stays, as podman keeps
# it); the home's profile, caches and MP3 go first, as a user's own files
$A rm > ~/rm.log 2>&1 && say removed || show ~/rm.log
say home files written mib $(du -sk $P ~/.cache ~/.config ~/.local/share/mime ~/tone.mp3 2> /dev/null | awk '{ k += $1 } END { print int(k / 1024) }')
rm -rf $P ~/.cache ~/tone.mp3
u2=$(used_mib)
say after rm mib over before $((u2 - u0))
[ $((u1 - u0)) -gt 100 ] && [ $((u2 - u0)) -lt 16 ] && say space back
say session done
