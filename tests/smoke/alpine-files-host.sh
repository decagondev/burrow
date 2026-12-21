# alpine-files-host.sh - the host's side of alpine.sh's files part (W53-S05),
# sourced by tests/smoke/alpine.sh with $D, $W and $ROOT set. Starts, on
# free loopback ports the guest reaches as 10.0.2.2: Burrow's own dropbear
# (build/net-root, as git-smoke does) with a key made here, for rsync, and
# tests/smoke/webdav-server.py, for rclone. Gives burrow's home the client
# key and Burrow's static dbclient (rsync's transport in the container), and
# fills the ports, the user and the directories into the session. After
# the boot part_check reads the session's list of sha256 sums off the root
# and checks the host's two copies against it.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S05).
NET=${NET_ROOT:-build/net-root}
FT=$(mktemp -d "$HOME/.burrow-files.XXXXXX")   # dropbear refuses keys below a world-writable directory
mkdir -p "$FT/auth" "$FT/rsync" "$FT/dav"
"$NET/bin/dropbearkey" -t ed25519 -f "$FT/host.key" > /dev/null 2>&1
"$NET/bin/dropbearkey" -t ed25519 -f "$D/client.key" > /dev/null 2>&1
"$NET/bin/dropbearkey" -y -f "$D/client.key" | grep '^ssh-' > "$FT/auth/authorized_keys"
chmod 700 "$FT/auth" && chmod 600 "$FT/auth/authorized_keys"
cp "$NET/bin/dbclient" "$D/dbclient"
SSHPORT=$(free_port) DAVPORT=$(free_port)
"$NET/bin/dropbear" -F -E -s -p "127.0.0.1:$SSHPORT" -r "$FT/host.key" -D "$FT/auth" > "$W/files-dropbear.log" 2>&1 &
SERVERS="$SERVERS $!"
python3 tests/smoke/webdav-server.py "$DAVPORT" "$FT/dav" > "$W/files-webdav.log" 2>&1 &
SERVERS="$SERVERS $!"
trap 'rm -rf "$D" "$FT"; kill $REG $MIR $SERVERS 2>/dev/null || true' EXIT
sed -i "s|@SSHPORT@|$SSHPORT|g; s|@DAVPORT@|$DAVPORT|g; s|@USER@|$(id -un)|g; s|@DEST@|$FT/rsync|g" "$D/session.sh"
HOMEFILES="$HOMEFILES client.key dbclient"
part_check() {
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/tree.sha256 $W/files-tree.sha256" "$ROOT" > /dev/null 2>&1
  [ -s "$W/files-tree.sha256" ] || { echo "ALPINE FILES FAIL: no tree.sha256 on the root"; return 1; }
  sums=$(cd "$W" && pwd)/files-tree.sha256 # $W may be relative
  (cd "$FT/rsync" && sha256sum -c --quiet "$sums") ||
    { echo "ALPINE FILES FAIL: rsync's copy on the host differs"; return 1; }
  (cd "$FT/dav/tree" && sha256sum -c --quiet "$sums") ||
    { echo "ALPINE FILES FAIL: rclone's copy on the host differs"; return 1; }
  echo "ALPINE FILES PASS (the host's rsync and rclone copies match the tree, $(wc -l < "$sums") files)"
}
