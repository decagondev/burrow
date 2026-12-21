#!/bin/sh
# census-alpine-run.sh - W52-S01: the steps of Alpine's census, run inside
# the pinned Alpine 3.25 image by tests/regression/census-alpine.sh, with
# the package cache at /mirror (read-only, the only repository), the
# packages list at /work/packages.txt, a test page and image in /work, and
# the traces written to /out. No network. Each program runs under strace
# (-f) inside a timeout; a step prints `ac: <name> exit <status>`, and the
# host checks the ones that must succeed. GUI programs draw on a headless
# X (Xvfb, untraced) inside dbus-run-session, as burrow-apk starts them
# (S04); the sound programs find no /dev/dsp here, so their calls run up
# to the open. Never writes outside the container but to /out.
# Usage (by census-alpine.sh only): sh /work/census-alpine-run.sh
# Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S01), WAVE-53-alpine-programs.md (S01).
set -u
REPOS="--no-cache --repositories-file /dev/null -X /mirror/v3.25/main -X /mirror/v3.25/community"
apk add -q $REPOS strace util-linux-misc > /out/setup.log 2>&1 || { echo "ac: setup failed"; cat /out/setup.log; exit 1; }
T() { n=$1 t=$2; shift 2; timeout -s KILL "$t" strace -f -qq -s 256 -o "/out/$n.strace" "$@" > "/out/$n.stdout" 2>&1; echo "ac: $n exit $?"; }
# in a pseudo-terminal: the program under strace inside script(1), so script's own calls are not counted
PT() { n=$1 t=$2; shift 2; TERM=xterm timeout -s KILL "$((t + 5))" script -q -c "strace -f -qq -s 256 -o /out/$n.strace timeout $t $*" /dev/null > "/out/$n.stdout" 2>&1; echo "ac: $n exit $?"; }

# apk itself: every package of the list into the image, from the mirror only
T apk 900 apk add $REPOS $(sed 's/#.*//' /work/packages.txt)

# terminal programs, stopped by timeout's SIGTERM
PT mc 4 mc -u
PT htop 3 htop
PT ncdu 3 ncdu /usr/share

# GUI programs on a headless X, each in its own session bus
Xvfb :9 -screen 0 1024x768x24 -nolisten tcp > /out/xvfb.log 2>&1 &
sleep 2
export DISPLAY=:9 HOME=/tmp/home LANG=C.UTF-8
mkdir -p "$HOME"
G() { n=$1 t=$2; shift 2; T "$n" "$((t + 10))" dbus-run-session -- timeout "$t" "$@"; }
G mousepad 10 mousepad /work/page.html
G galculator 10 galculator
G ristretto 12 ristretto /work/red.png
G qterminal 12 qterminal
G qalculate 12 qalculate-qt
T xdpyinfo 10 xdpyinfo -ext MIT-SHM

# sound: OSS directly, ALSA through alsa-plugins' pcm_oss and ctl_oss
printf 'pcm.!default { type oss device /dev/dsp }\nctl.!default { type oss device /dev/mixer }\n' > /etc/asound.conf
sox -n /tmp/tone.wav synth 1 sine 440 && lame -S /tmp/tone.wav /tmp/tone.mp3
T mpg123 10 mpg123 -o oss /tmp/tone.mp3
T aplay 10 aplay /tmp/tone.wav
T play 10 play -q /tmp/tone.wav
T amixer 10 amixer sset Master 50%

# Firefox ESR: a headless screenshot, then a window for 40 s
T ffheadless 180 firefox-esr --headless --screenshot /out/ff.png file:///work/page.html
G ffwindow 40 firefox-esr --new-instance file:///work/page.html

# W53: each group's programs doing their test's work (census-alpine-work.py
# wrote the files in /work). Headless where the program has a batch mode.
mkdir -p /out/w53 && W=/out/w53 && cd /tmp
# documents and pictures (S02)
G zathura 10 zathura /work/doc.pdf
T mutool 30 mutool draw -o $W/page.png /work/doc.pdf 1
G nsxiv 8 nsxiv -t /work/red.png
T feh 15 feh --bg-fill /work/red.png
G thunar 12 thunar /work
T xdgmime 10 xdg-mime query filetype /work/doc.pdf
# office (S03): HTML and CSV in, .docx and .xlsx out, then PDF and CSV back
T sodocx 180 soffice --headless --convert-to docx --outdir $W /work/letter.html
T soxlsx 120 soffice --headless --convert-to xlsx --outdir $W /work/sheet.csv
T sopdf 120 soffice --headless --convert-to pdf --outdir $W $W/letter.docx
G writer 40 soffice --writer $W/letter.docx
G calc 40 soffice --calc $W/sheet.xlsx
T ssconvert 60 ssconvert $W/sheet.xlsx $W/sheet2.csv
G gnumeric 20 gnumeric $W/sheet.xlsx
# passwords and keys (S04)
export GNUPGHOME=/tmp/gnupg PASSWORD_STORE_DIR=/tmp/pass && mkdir -m 700 -p $GNUPGHOME
T gpggen 60 gpg --batch --pinentry-mode loopback --passphrase '' --quick-gen-key 'Burrow Census <census@burrow>' default default never
T gpgsign 30 gpg --batch --yes --clearsign -o $W/signed.asc /work/mail.txt
T gpgverify 30 gpg --verify $W/signed.asc
T pass 30 sh -c 'pass init census@burrow && echo s3cret | pass insert -e web/site && pass show web/site'
printf 'pw\npw\n' > /tmp/pw2
T kpcli 30 sh -c 'keepassxc-cli db-create -p /tmp/t.kdbx < /tmp/pw2'
G keepassxc 15 keepassxc /tmp/t.kdbx
T xclip 10 sh -c 'echo clip | xclip -selection clipboard -i -loops 1 & sleep 1; xclip -selection clipboard -o'
# files and backup (S05): local copies (the census has no network)
T rsync 30 rsync -a --stats /etc/ /tmp/rs/
T ssh 10 ssh -o BatchMode=yes -o ConnectTimeout=2 127.0.0.1 true
export RESTIC_PASSWORD=census
T resticinit 30 restic init -r /tmp/repo
T resticbackup 60 restic backup -r /tmp/repo /etc
T resticrestore 60 restic restore latest -r /tmp/repo --target /tmp/restored
T rclone 30 rclone sync /etc /tmp/rc
T rcloneserve 15 timeout 5 rclone serve http /tmp/rc --addr 127.0.0.1:8099
# video, sound and drawing (S06): a clip with bars and a tone
ffmpeg -loglevel error -f lavfi -i testsrc=duration=2:size=320x240:rate=25 -f lavfi -i sine=frequency=440:duration=2 \
  -c:v libvpx -c:a libvorbis -shortest /tmp/clip.webm
G mpv 15 mpv --ao=alsa --vo=x11 --really-quiet /tmp/clip.webm
T inkscape 90 inkscape /work/drawing.svg --export-filename=$W/drawing.png
G inkscapewin 40 inkscape /work/drawing.svg
G gimp 60 gimp --no-splash /work/red.png
# mail, news and a calendar (S07)
PT neomutt 5 neomutt -n -F /dev/null -f /work/Maildir
T msmtp 10 sh -c 'msmtp --host=127.0.0.1 --port=2525 --from=burrow@example.org -t < /work/mail.txt'
G thunderbird 40 thunderbird --no-remote --profile /tmp/tb
T newsboat 20 newsboat -u /work/urls -c /tmp/news.db -x reload print-unread
T calimport 10 calcurse -D /tmp/cal -i /work/event.ics
T calquery 10 calcurse -D /tmp/cal -Q --from 12/24/2026 --days 1
echo "ac: done"
