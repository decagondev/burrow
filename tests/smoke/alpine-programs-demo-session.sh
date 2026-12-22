#!/bin/sh
# alpine-programs-demo-session.sh - the X session of the M53 demo (W53-S08,
# make alpine-programs-demo-smoke), run by burrow's ~/.xinitrc beside dwm
# with its output on /dev/tty1, so the keys file
# (tests/smoke/keys/alpine-programs-demo.keys) only waits, takes
# screendumps and types. One story through W53's groups in one container:
# LibreOffice Writer opens a letter, the keys add a line and save it, and
# it becomes a PDF; Thunar opens the PDF in zathura; gpg signs it, asking
# for the passphrase through pinentry in st; Burrow's own git commits both,
# signed by the same key; restic backs the letters up and brings a deleted
# one back; mpv plays a clip; neomutt mails the PDF and its signature
# through msmtp to the host's sink (alpine-programs-demo-host.sh checks
# them); and burrow-apk rm gives the packages' space back. Never installs
# anything outside the container.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S08).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
ST="/opt/x11/bin/st -f monospace:pixelsize=14"
G=/opt/dev/bin/git
L=$HOME/letters
PASSPHRASE='burrow pass'
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
now() { date +%s; }
used_mib() { sync; echo $(($(df -k / | awk 'NR==2 {print $3}') / 1024)); }
# noted WHAT LOG: the last command's outcome; a step others need stops here
noted() { [ $? = 0 ] && say "$1" || { show "$2"; say "$1: FAIL"; }; }
# opened NAME CLASS: wait for a window, or stop: the keys would wait for it
opened() {
	$X -w -t 300 "$2" > ~/"$1".xfocus 2>&1 && say "$1 up" && return
	cat ~/"$1".xfocus
	show ~/"$1".log
	say "$1: no window: FAIL"
}
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1
noted created ~/create.log
u0=$(used_mib)
t0=$(now)
$A add libreoffice-writer font-liberation font-dejavu mupdf-tools zathura zathura-pdf-mupdf thunar \
	xdg-utils shared-mime-info desktop-file-utils gnupg pinentry restic mpv ffmpeg alsa-plugins \
	neomutt msmtp dbus > ~/add.log 2>&1
say added $?
u1=$(used_mib)
say "$((u1 - u0)) MiB installed in $(($(now) - t0)) s"

# 1. the letter: Writer's own format first (saving it asks nothing)
mkdir -p "$L" ~/Documents ~/tmp
$A run soffice --headless --convert-to odt --outdir "$L" ~/letter.docx > ~/odt.log 2>&1
noted 'letter ready' ~/odt.log
XCU=~/.config/libreoffice/4/user/registrymodifications.xcu # no tip of the day
sed -i 's|</oor:items>|<item oor:path="/org.openoffice.Office.Common/Misc"><prop oor:name="ShowTipOfTheDay" oor:op="fuse"><value>false</value></prop></item></oor:items>|' $XCU
$A run soffice --writer "$L/letter.odt" > ~/writer.log 2>&1 &
pid=$!
opened writer libreoffice-writer
wait $pid
say writer closed
$A run soffice --headless --convert-to pdf --outdir "$L" "$L/letter.odt" > ~/pdf.log 2>&1
$A run mutool draw -q -F txt "$L/letter.pdf" 2> ~/pdftext.log | grep -q 'Typed in Writer for Alice'
noted 'pdf holds the typed line' ~/pdf.log

# 2. the PDF from the file manager
$A run xdg-mime default org.pwmt.zathura.desktop application/pdf > ~/xdgmime.log 2>&1
cp "$L/letter.pdf" ~/Documents/
$A run thunar ~/Documents > ~/thunar.log 2>&1 &
pid=$!
opened thunar Thunar
opened zathura org.pwmt.zathura
wait $pid
say thunar closed

# 3. signed, then committed with Burrow's git and the same key
mkdir -m 700 -p ~/.gnupg
$A run gpg --batch --pinentry-mode loopback --passphrase "$PASSPHRASE" \
	--quick-gen-key 'Burrow Test <burrow@example.org>' default default never > ~/genkey.log 2>&1
noted 'key made' ~/genkey.log
$A run gpgconf --kill gpg-agent # nothing cached: signing must ask
cat > ~/sign.sh <<'EOS'
export GPG_TTY=$(tty)
gpg --armor --detach-sign ~/letters/letter.pdf
EOS
$ST -n burrow-gpg -e $A run sh ~/sign.sh > ~/gpg.log 2>&1 &
pid=$!
opened gpg burrow-gpg
wait $pid
$A run gpg --verify "$L/letter.pdf.asc" "$L/letter.pdf" > ~/verify.log 2>&1
noted 'signature good' ~/verify.log
$A export gpg > ~/export.log 2>&1 || show ~/export.log
cd "$L" && $G init -q && $G config user.name 'Burrow Test' && $G config user.email burrow@example.org &&
	$G config gpg.program ~/.local/bin/gpg && $G add . && TMPDIR=~/tmp $G commit -q -S -m 'The letter, signed' > ~/git.log 2>&1
noted 'commit signed' ~/git.log
TMPDIR=~/tmp $G verify-commit HEAD > ~/verify-commit.log 2>&1
noted 'commit verified' ~/verify-commit.log
cd ~

# 4. backed up, one file lost and brought back
printf 'restic-pass\n' > ~/restic.pw
R="-r $HOME/repo --password-file $HOME/restic.pw"
$A run restic $R init > ~/restic.log 2>&1 && $A run restic $R backup "$L" >> ~/restic.log 2>&1
noted 'letters backed up' ~/restic.log
cp "$L/letter.pdf" ~/tmp/kept.pdf && rm "$L/letter.pdf"
$A run restic $R restore latest --target / --include "$L/letter.pdf" >> ~/restic.log 2>&1
cmp "$L/letter.pdf" ~/tmp/kept.pdf >> ~/restic.log 2>&1
noted 'the lost pdf restored' ~/restic.log

# 5. a clip
$A run ffmpeg -loglevel error -f lavfi -i color=c=0x2060d0:s=640x480:r=25:d=6 -i ~/tone.wav \
	-c:v mpeg4 -q:v 2 -c:a pcm_s16le ~/clip.mkv > ~/ffmpeg.log 2>&1
noted 'clip made' ~/ffmpeg.log
# mpv keeps 85 ms of sound at the card unless told; a busy CPU takes longer (BUG-0271)
$A run mpv --vo=x11 --ao=alsa --alsa-buffer-time=1000000 --keep-open=yes ~/clip.mkv > ~/mpv.log 2>&1 &
pid=$!
opened mpv mpv
wait $pid
say mpv closed

# 6. mailed
printf 'account default\nhost 10.0.2.2\nport @MAILPORT@\nfrom burrow@example.org\ntls off\nauth off\n' > ~/.msmtprc
chmod 600 ~/.msmtprc
printf 'set real_name="Burrow" from="burrow@example.org" use_from=yes hostname=example.org record="" sendmail="msmtp"\n' > ~/.neomuttrc
echo 'The letter and its signature, from Burrow.' > ~/body.txt
$A run neomutt -s 'The letter, signed' -a "$L/letter.pdf" "$L/letter.pdf.asc" -- alice@example.org < ~/body.txt > ~/neomutt.log 2>&1
noted 'letter mailed' ~/neomutt.log

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
# 7. removed: the packages' space comes back; the home's caches go first, as
# a user's own files (the image stays, as podman keeps it)
$A rm > ~/rm.log 2>&1
noted removed ~/rm.log
rm -rf ~/.cache ~/.config ~/clip.mkv ~/repo
u2=$(used_mib)
say "after rm $((u2 - u0)) MiB more than before"
[ $((u1 - u0)) -gt 400 ] && [ $((u2 - u0)) -lt 16 ] && say space back
say session done
