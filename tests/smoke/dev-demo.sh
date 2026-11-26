#!/usr/bin/env bash
# dev-demo.sh - the M34 demo (W34-S07, make dev-demo-smoke): developing on
# Burrow against the host. On the host, with the git of build/dev-root,
# tests/devdemo becomes a repository with one commit (fixed author and
# date), served twice: over HTTPS by tests/smoke/tls-server.py (a test CA
# made here, for "host" and 127.0.0.1) for the clone, and as a bare copy
# over ssh by Burrow's own dropbear (build/net-root) on the host's loopback,
# unprivileged, with a test key, for the push. <img> boots on QEMU's user
# network (the host is 10.0.2.2, "host" in /etc/hosts); burrow fetches the
# CA and the key from a plain http.server and runs
# tests/smoke/keys/dev-demo.keys: the clone, a line added to README.md in
# Neovim, msg.h changed in Geany and built and run by its Make, make on the
# console, a commit, a push. Afterwards the host's own git checks the copy
# Burrow pushed to (fsck, two commits, both changes, main the commit Burrow
# printed) and the host's gcc builds the pushed tree and runs it. Needs
# nothing beyond the host: no internet.
#
# Usage: tests/smoke/dev-demo.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" TIMEOUT="${3:-900}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
D="$B/dev-root" N="$B/net-root/bin"
T="$(mktemp -d "$HOME/.burrow-dev-demo.XXXXXX")"
PIDS=""
trap 'kill $PIDS 2>/dev/null || true; rm -rf "$T"' EXIT
hostgit() { PATH="$D/bin:$PATH" GIT_EXEC_PATH="$D/libexec/git-core" GIT_TEMPLATE_DIR="$D/share/git-core/templates" \
  HOME="$T" GIT_CONFIG_NOSYSTEM=1 TZ=UTC "$@"; }
fail() { echo "DEV DEMO FAIL: $1"; exit 1; }

# The project, one commit, served over HTTPS (dumb HTTP) and over ssh.
mkdir -p "$T/seed" "$T/www" "$T/plain" "$T/auth"
cp tests/devdemo/* "$T/seed/" && printf 'hello\n' > "$T/seed/.gitignore"
(cd "$T/seed" && hostgit git init -q -b main && hostgit git add -A &&
  GIT_AUTHOR_NAME="Burrow Host" GIT_AUTHOR_EMAIL="host@burrow.invalid" GIT_AUTHOR_DATE=2026-11-26T12:00:00Z \
  GIT_COMMITTER_NAME="Burrow Host" GIT_COMMITTER_EMAIL="host@burrow.invalid" GIT_COMMITTER_DATE=2026-11-26T12:00:00Z \
  hostgit git commit -q -m "devdemo: the project as the host has it") || fail "the host could not make the repository"
hostgit git clone -q --bare "$T/seed" "$T/www/devdemo.git"
hostgit git -C "$T/www/devdemo.git" update-server-info
hostgit git clone -q --bare "$T/seed" "$T/push.git"
first=$(hostgit git -C "$T/seed" rev-parse main)

# Keys and the certificate.
"$N/dropbearkey" -t ed25519 -f "$T/host.key" > /dev/null 2>&1
"$N/dropbearkey" -t ed25519 -f "$T/client.key" > /dev/null 2>&1
"$N/dropbearkey" -y -f "$T/client.key" | grep '^ssh-' > "$T/auth/authorized_keys"
chmod 700 "$T/auth" && chmod 600 "$T/auth/authorized_keys"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=host \
  -addext subjectAltName=DNS:host,IP:127.0.0.1 -keyout "$T/tls.key" -out "$T/tls.pem" 2>/dev/null
cp "$T/tls.pem" "$T/plain/ca.pem" && cp "$T/client.key" "$T/plain/client.key" && cp tests/git/ssh-wrap.sh "$T/plain/ssh-wrap"

# The servers, each on a free loopback port.
PORT=$(free_port) TLSPORT=$(free_port) SSHPORT=$(free_port)
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$T/plain" > "$W/dev-demo-plain.log" 2>&1 &
PIDS="$PIDS $!"
python3 tests/smoke/tls-server.py "$TLSPORT" "$T/www" "$T/tls.pem" "$T/tls.key" > "$W/dev-demo-tls.log" 2>&1 &
PIDS="$PIDS $!"
"$N/dropbear" -F -E -s -p "127.0.0.1:$SSHPORT" -r "$T/host.key" -D "$T/auth" -P "$T/dropbear.pid" > "$W/dev-demo-dropbear.log" 2>&1 &
PIDS="$PIDS $!"
for p in $PORT $TLSPORT $SSHPORT; do
  for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $p))" 2>/dev/null && break; sleep 0.1; done
done

# Burrow's run.
sed "s|@PORT@|$PORT|g; s|@TLSPORT@|$TLSPORT|g; s|@SSHPORT@|$SSHPORT|g; s|@SSHUSER@|$(id -un)|g; s|@SSHREPO@|$T/push.git|g" \
  tests/smoke/keys/dev-demo.keys > "$W/dev-demo.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/dev-demo.txt "$TIMEOUT" "$W/dev-demo.keys"

# The host's own git checks what Burrow pushed, and its gcc runs it.
P="$T/push.git"
hostgit git -C "$P" fsck --no-progress > "$W/dev-demo-fsck.log" 2>&1 || { cat "$W/dev-demo-fsck.log"; fail "the host's git fsck rejects the push"; }
head=$(hostgit git -C "$P" rev-parse main)
said=$(sed -n 's/^devdemo: head is \([0-9a-f]\{40\}\).*/\1/p' "$W/smoke-dev-demo.log" | tail -1)
[ "$head" = "$said" ] || fail "the host's main is $head, Burrow said it pushed $said"
[ "$(hostgit git -C "$P" rev-list --count main)" = 2 ] || fail "main is not one commit past the host's"
[ "$(hostgit git -C "$P" rev-parse main~1)" = "$first" ] || fail "the pushed commit's parent is not the host's commit"
hostgit git -C "$P" show main:README.md | tail -1 | grep -qx 'edited in neovim on burrow' || fail "README.md has no line from Neovim"
hostgit git -C "$P" show main:msg.h | grep -qx '#define MSG "edited in geany on burrow"' || fail "msg.h has no line from Geany"
hostgit git -C "$P" log -1 --format='%an %s' main | grep -qx 'burrow devdemo: edited on burrow' || fail "the commit's author or subject"
hostgit git clone -q "$P" "$T/check" && make -s -C "$T/check" > "$W/dev-demo-host-run.txt" 2>&1 ||
  { cat "$W/dev-demo-host-run.txt"; fail "the host could not build the pushed tree"; }
grep -qx 'hello: edited in geany on burrow' "$W/dev-demo-host-run.txt" || fail "the host's build of the push does not print Geany's message"
echo "DEV DEMO PASS (Burrow cloned, edited in Neovim and Geany, built, committed and pushed $head; fsck clean, built and run on the host)"
