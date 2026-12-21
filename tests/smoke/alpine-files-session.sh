#!/bin/sh
# alpine-files-session.sh - the X session of alpine-programs-smoke's files
# part (W53-S05), run by burrow's ~/.xinitrc beside dwm with its output on
# /dev/tty1; it has no window, so the keys file only waits. Makes the
# keep-id container and installs the files and backup group from the
# host's mirror, then backs up ~/tree (text and random binary files in two
# directories) three ways: rsync -a over ssh to the host's dropbear (Burrow's
# own dbclient as rsync's transport, inside the container), then again after
# one file grew, which must move only that file's bytes; restic init,
# backup, snapshots and restore into a repository on the root, the restored
# tree identical (diff -r); rclone sync to the host's WebDAV server, and
# rclone serve http read back by wget. ~/tree.sha256 is left for the host
# to check its copies (tests/smoke/alpine-files-host.sh, which fills in
# the @...@ values). Never installs anything outside the container.
# Docs: WAVE-53-alpine-programs.md (S05).
A=/opt/pod/bin/burrow-apk
say() { echo "alpine: $*"; }
show() { tail -5 "$1" | sed 's/FAIL/F-AIL/g; s/PANIC/P-ANIC/g'; }
i=0
while [ ! -S /tmp/.X11-unix/X0 ] && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
$A create > ~/create.log 2>&1 && say created || { say create failed; show ~/create.log; }
$A add rsync restic rclone > ~/add.log 2>&1
say added $?

mkdir -p ~/tree/docs ~/tree/data
for n in 1 2 3; do printf 'note %d from Burrow\n' $n > ~/tree/docs/note$n.txt; done
head -c 300000 /dev/urandom > ~/tree/data/blob.bin
head -c 70000 /dev/urandom > ~/tree/data/small.bin
chmod 700 ~/dbclient && chmod 600 ~/client.key
SSH="$HOME/dbclient -y -y -q -i $HOME/client.key -p @SSHPORT@"
DEST=@USER@@10.0.2.2:@DEST@/

$A run rsync -a --stats -e "$SSH" ~/tree/ $DEST > ~/rsync1.log 2>&1 &&
	say "rsync sent $(sed -n 's/^Number of regular files transferred: //p' ~/rsync1.log) files" || show ~/rsync1.log
head -c 1234 /dev/urandom >> ~/tree/docs/note2.txt
size=$(wc -c < ~/tree/docs/note2.txt)
$A run rsync -a --stats -e "$SSH" ~/tree/ $DEST > ~/rsync2.log 2>&1 || show ~/rsync2.log
tr -d , < ~/rsync2.log > ~/rsync2.txt # rsync 3 writes 1,253
grep -q '^Number of regular files transferred: 1$' ~/rsync2.txt &&
	grep -q "^Total transferred file size: $size bytes" ~/rsync2.txt &&
	say "rsync again moved only note2.txt ($size bytes)" || { say rsync again moved more; show ~/rsync2.log; }

printf 'restic-pass\n' > ~/restic.pw
R="-r $HOME/repo --password-file $HOME/restic.pw"
$A run restic $R init > ~/restic.log 2>&1 && say restic repository made || show ~/restic.log
$A run restic $R backup ~/tree >> ~/restic.log 2>&1 && say restic backed up || show ~/restic.log
$A run restic $R snapshots >> ~/restic.log 2>&1 && grep -q '1 snapshots' ~/restic.log && say restic has 1 snapshot || show ~/restic.log
$A run restic $R restore latest --target ~/restored >> ~/restic.log 2>&1 || show ~/restic.log
diff -r ~/tree ~/restored$HOME/tree > ~/restic.diff 2>&1 && say restic restored the tree identical || show ~/restic.diff

DAV="env RCLONE_CONFIG_HOST_TYPE=webdav RCLONE_CONFIG_HOST_URL=http://10.0.2.2:@DAVPORT@ RCLONE_CONFIG_HOST_VENDOR=other"
$A run $DAV rclone sync ~/tree host:tree > ~/rclone.log 2>&1 && say rclone synced to the host || show ~/rclone.log
$A run $DAV rclone check ~/tree host:tree >> ~/rclone.log 2>&1 && say rclone check found no differences || show ~/rclone.log
$A run sh -c 'rclone serve http ~/tree --addr 127.0.0.1:18080 > ~/serve.log 2>&1 & p=$!
	i=0; until wget -qO ~/served.txt http://127.0.0.1:18080/docs/note1.txt 2> /dev/null || [ $i -ge 30 ]; do sleep 1; i=$((i + 1)); done
	kill $p'
cmp -s ~/served.txt ~/tree/docs/note1.txt && say rclone served note1.txt to wget || show ~/serve.log

(cd ~/tree && find . -type f | sort | xargs sha256sum) > ~/tree.sha256 && say sums written "$(wc -l < ~/tree.sha256)"
$A rm > /dev/null 2>&1
say session done
