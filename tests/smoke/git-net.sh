#!/usr/bin/env bash
# git-net.sh - git on Burrow against the host (W34-S02, make git-smoke).
# On the host, with the git of build/dev-root: tests/git/list.sh makes the
# expected lines and pub.git; three copies of pub.git are served: one over
# HTTPS (tests/smoke/tls-server.py, a certificate for "host" and 127.0.0.1
# made here) and two over ssh by Burrow's own dropbear (build/net-root) on
# the host's loopback, unprivileged, logging in only the host's user with a
# test key (-D: its own authorized_keys, kept under $HOME because dropbear
# refuses one below a world-writable directory). tests/git/remote.sh runs
# on the host against the first ssh copy; then <img> boots on QEMU's user
# network (the host is 10.0.2.2, "host" in /etc/hosts), burrow fetches the
# CA and the key from a plain http.server and runs both lists
# (tests/smoke/keys/git.keys), pushing to the second copy. Afterwards
# tests/git/compare.py wants Burrow's lines to be the host's, and the
# host's own git checks the copy Burrow pushed to: fsck, and its main is the
# commit the host's run pushed. Needs nothing beyond the host: no internet.
#
# Usage: tests/smoke/git-net.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" TIMEOUT="${3:-900}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
D="$B/dev-root" N="$B/net-root/bin"
T="$(mktemp -d "$HOME/.burrow-git-smoke.XXXXXX")"
PIDS=""
trap 'kill $PIDS 2>/dev/null || true; rm -rf "$T"' EXIT
hostgit() { PATH="$D/bin:$PATH" GIT_EXEC_PATH="$D/libexec/git-core" GIT_TEMPLATE_DIR="$D/share/git-core/templates" "$@"; }

# The expected lines of list.sh, and the repository both lists start from.
hostgit sh tests/git/list.sh "$T/seed" > "$W/git-list-host.txt" 2> "$W/git-list-host.err" ||
  { echo "GIT SMOKE FAIL: list.sh failed on the host"; cat "$W/git-list-host.err"; exit 1; }
mkdir -p "$T/www" "$T/plain" "$T/auth"
cp -R "$T/seed/pub.git" "$T/www/pub.git"
cp -R "$T/seed/pub.git" "$T/host-ssh.git"
cp -R "$T/seed/pub.git" "$T/burrow-ssh.git"

# Keys and the certificate.
"$N/dropbearkey" -t ed25519 -f "$T/host.key" > /dev/null 2>&1
"$N/dropbearkey" -t ed25519 -f "$T/client.key" > /dev/null 2>&1
"$N/dropbearkey" -y -f "$T/client.key" | grep '^ssh-' > "$T/auth/authorized_keys"
chmod 700 "$T/auth" && chmod 600 "$T/auth/authorized_keys"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=host \
  -addext subjectAltName=DNS:host,IP:127.0.0.1 -keyout "$T/tls.key" -out "$T/tls.pem" 2>/dev/null
cp "$T/tls.pem" "$T/plain/ca.pem" && cp "$T/client.key" "$T/plain/client.key"
cp tests/git/ssh-wrap.sh "$T/ssh-wrap" && chmod +x "$T/ssh-wrap"

# The servers, each on a free loopback port.
PORT=$(free_port) TLSPORT=$(free_port) SSHPORT=$(free_port)
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$T/plain" > "$W/git-plain.log" 2>&1 &
PIDS="$PIDS $!"
python3 tests/smoke/tls-server.py "$TLSPORT" "$T/www" "$T/tls.pem" "$T/tls.key" > "$W/git-tls.log" 2>&1 &
PIDS="$PIDS $!"
"$N/dropbear" -F -E -s -p "127.0.0.1:$SSHPORT" -r "$T/host.key" -D "$T/auth" -P "$T/dropbear.pid" > "$W/git-dropbear.log" 2>&1 &
PIDS="$PIDS $!"
for p in $PORT $TLSPORT $SSHPORT; do
  for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $p))" 2>/dev/null && break; sleep 0.1; done
done

# remote.sh on the host: the expected lines.
GIT_SSH="$T/ssh-wrap" GIT_TEST_KEY="$T/client.key" GIT_TEST_USER="$(id -un)" GIT_TEST_PORT="$SSHPORT" \
  GIT_DBCLIENT="$N/dbclient" GIT_SSL_CAINFO="$T/tls.pem" \
  hostgit sh tests/git/remote.sh "$T/host-remote" "https://127.0.0.1:$TLSPORT/pub.git" "127.0.0.1:$T/host-ssh.git" \
  > "$W/git-remote-host.txt" 2> "$W/git-remote-host.err" ||
  { echo "GIT SMOKE FAIL: remote.sh failed on the host"; cat "$W/git-remote-host.err"; tail -5 "$W/git-dropbear.log"; exit 1; }

# Burrow's run.
sed "s|@PORT@|$PORT|g; s|@TLSPORT@|$TLSPORT|g; s|@SSHPORT@|$SSHPORT|g; s|@SSHUSER@|$(id -un)|g; s|@SSHREPO@|$T/burrow-ssh.git|g" \
  tests/smoke/keys/git.keys > "$W/git.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/git.txt "$TIMEOUT" "$W/git.keys"
python3 tests/git/compare.py "$W/smoke-git.log" gl="$W/git-list-host.txt" gr="$W/git-remote-host.txt"

# The host's own git checks what Burrow pushed.
want=$(sed -n 's/^git: pushed main is //p' "$W/git-remote-host.txt")
got=$(git -C "$T/burrow-ssh.git" rev-parse main)
git -C "$T/burrow-ssh.git" fsck --no-progress > "$W/git-host-fsck.log" 2>&1 ||
  { echo "GIT SMOKE FAIL: the host's git fsck rejects what Burrow pushed"; cat "$W/git-host-fsck.log"; exit 1; }
[ -n "$want" ] && [ "$got" = "$want" ] ||
  { echo "GIT SMOKE FAIL: the repository Burrow pushed to has main $got, not $want"; exit 1; }
echo "GIT SMOKE PASS (list and remote lines the host's; Burrow's push is $got, fsck clean on the host)"
