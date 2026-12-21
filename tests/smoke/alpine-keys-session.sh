#!/bin/sh
# alpine-keys-session.sh - the X session of alpine-programs-smoke's keys
# part (W53-S04), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1, so the keys file (tests/smoke/keys/alpine-keys.keys) only
# waits, takes screendumps and types. Makes the keep-id container once the
# X socket exists (PIT-219) and installs the passwords and keys group from
# the host's mirror. GnuPG makes a key with a passphrase in batch mode, its
# agent is stopped, and st signs ~/note.txt: gpg-agent asks through the
# curses pinentry in st, where the keys type the passphrase. With it
# cached: the signature verified, the note encrypted and decrypted, and
# pass's store made, written and read. Burrow's own git (DEVDATA) signs a
# commit through the exported gpg and verifies it. keepassxc-cli makes a
# database with one entry; KeePassXC opens it (the keys unlock it and copy
# the entry's password), and Burrow's xclip must read the password from the
# clipboard and then find it cleared. Never installs anything outside the
# container. Docs: WAVE-53-alpine-programs.md (S04).
A=/opt/pod/bin/burrow-apk
X=/opt/x11/bin/xfocus
ST=/opt/x11/bin/st
CLIP="/opt/x11/bin/xclip -selection clipboard -o"
PASSPHRASE='burrow pass'
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add gnupg pinentry pass keepassxc font-dejavu dbus > ~/add.log 2>&1
say added $?

mkdir -m 700 -p ~/.gnupg
$A run gpg --batch --pinentry-mode loopback --passphrase "$PASSPHRASE" \
	--quick-gen-key 'Burrow Test <burrow@test>' default default never > ~/genkey.log 2>&1 && say key made || show ~/genkey.log
$A run gpgconf --kill gpg-agent # nothing cached: signing must ask

# st runs the signing; the agent asks through pinentry-curses on st's tty
cat > ~/sign.sh <<'EOF'
export GPG_TTY=$(tty)
gpg --clearsign -o ~/note.asc ~/note.txt && echo signed > ~/sign.status || echo failed > ~/sign.status
EOF
rm -f ~/sign.status
$ST -f monospace:pixelsize=14 -n burrow-gpg -e $A run sh ~/sign.sh > ~/st.log 2>&1 &
$X -w -t 120 burrow-gpg > ~/st.xfocus 2>&1 && say gpg st up || { say gpg st: no window; cat ~/st.xfocus; }
i=0
while [ ! -s ~/sign.status ] && [ $i -lt 300 ]; do sleep 1; i=$((i + 1)); done
grep -q signed ~/sign.status 2> /dev/null && say note signed || say "signing: $(cat ~/sign.status 2> /dev/null)"
$A run gpg --verify ~/note.asc > ~/verify.log 2>&1
grep -q 'Good signature from "Burrow Test <burrow@test>"' ~/verify.log && say signature good || show ~/verify.log
$A run gpg --batch --yes -e -r burrow@test -o ~/note.gpg ~/note.txt > ~/encrypt.log 2>&1 && say note encrypted || show ~/encrypt.log
$A run gpg --batch -d ~/note.gpg 2> ~/decrypt.log | cmp -s - ~/note.txt && say note decrypted || show ~/decrypt.log

$A run pass init burrow@test > ~/pass.log 2>&1
echo web-s3cret | $A run pass insert -e web/site >> ~/pass.log 2>&1
[ "$($A run pass show web/site 2>> ~/pass.log)" = web-s3cret ] && say pass show read it back || show ~/pass.log

# Burrow's git, signing through the exported gpg; git writes the signature
# to check under TMPDIR, which must be in the home the container shares
$A export gpg > ~/export.log 2>&1 || show ~/export.log
mkdir -p ~/tmp ~/repo && cd ~/repo && {
	G=/opt/dev/bin/git
	$G init -q && $G config user.name 'Burrow Test' && $G config user.email burrow@test &&
		$G config gpg.program ~/.local/bin/gpg && echo signed > f && $G add f &&
		TMPDIR=~/tmp $G commit -q -S -m 'a signed commit' > ~/git.log 2>&1 && say commit signed || show ~/git.log
	TMPDIR=~/tmp $G verify-commit HEAD > ~/verify-commit.log 2>&1
	grep -q 'Good signature' ~/verify-commit.log && say git verify-commit good || show ~/verify-commit.log
	cd ~
}

printf 'dbpass\ndbpass\n' | $A run keepassxc-cli db-create -p ~/k.kdbx > ~/kpcli.log 2>&1
printf 'dbpass\nkp-s3cret\nkp-s3cret\n' | $A run keepassxc-cli add -u alice -p ~/k.kdbx web >> ~/kpcli.log 2>&1
[ "$(echo dbpass | $A run keepassxc-cli show -s -a Password ~/k.kdbx web 2>> ~/kpcli.log)" = kp-s3cret ] &&
	say database made || show ~/kpcli.log
$A run keepassxc ~/k.kdbx > ~/keepassxc.log 2>&1 &
kp=$!
if $X -w -t 300 KeePassXC > ~/keepassxc.xfocus 2>&1; then
	say keepassxc up
	i=0
	while [ "$($CLIP 2> /dev/null)" != kp-s3cret ] && [ $i -lt 300 ]; do sleep 1; i=$((i + 1)); done
	[ "$($CLIP 2> /dev/null)" = kp-s3cret ] && say clipboard holds the password || say clipboard never held it
	i=0
	while [ "$($CLIP 2> /dev/null)" = kp-s3cret ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
	[ "$($CLIP 2> /dev/null)" != kp-s3cret ] && say clipboard cleared after about $i s || say clipboard kept it
else
	say keepassxc: no window
	cat ~/keepassxc.xfocus
	show ~/keepassxc.log
	kill $kp 2> /dev/null
fi
wait $kp
say keepassxc closed

if grep -l 'BadAccess' ~/*.log; then say BadAccess seen; else say no BadAccess; fi
$A rm > /dev/null 2>&1
say session done
