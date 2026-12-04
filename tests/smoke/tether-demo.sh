#!/usr/bin/env bash
# tether-demo.sh - the M42 demo (W42-S07, make tether-demo-smoke): online
# through a phone, as QEMU can show it. <stick> (a copy of
# burrow-all-usb.img whose boot partition asks for usbnet=rndis) boots from
# usb-storage alone on q35 under OVMF with a USB keyboard, an e1000e with no
# link (set_link off before the firmware starts: the E73's port with no
# cable) and QEMU's usb-net in RNDIS mode on port 1 of a hub: the phone.
# On the host: a plain http.server (the test CA, an ssh key, the wheel
# mkwheel.py makes), tests/smoke/tls-server.py over a repository served by
# dumb HTTP (tests/devdemo, one commit on main and one on a branch "later")
# and big.bin, the npm registry of npm-serve.sh, and Burrow's own dropbear
# on the host's loopback with a test key (as dev-demo.sh does). burrow logs
# in and runs tests/smoke/keys/tether-demo.keys: the lease and the route
# through the USB card, wget and git clone over HTTPS, pip and npm installs,
# dbclient to the host; the card is pulled and plugged in again and git
# fetches "later"; the wired card's link comes back and takes the route.
# Afterwards the host's logs must show what each server gave Burrow. Needs
# nothing beyond the host: no internet.
#
# Usage: tests/smoke/tether-demo.sh <build-dir> <stick> [timeout]
# Environment: what smoke.sh takes (MACHINE, BOOT_IF, OVMF_*, MEM, QEMU,
# QEMU_EXTRA with the keyboard, the e1000e and the hub's xHCI).
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" TIMEOUT="${3:-900}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
. tests/smoke/npm-serve.sh
D="$B/dev-root" N="$B/net-root/bin"
T="$(mktemp -d "$HOME/.burrow-tether.XXXXXX")"   # dropbear refuses keys below a world-writable directory
PIDS=""
trap 'kill $PIDS ${NPM_SERVER:-} 2>/dev/null || true; rm -rf "$T"' EXIT
hostgit() { PATH="$D/bin:$PATH" GIT_EXEC_PATH="$D/libexec/git-core" GIT_TEMPLATE_DIR="$D/share/git-core/templates" \
  HOME="$T" GIT_CONFIG_NOSYSTEM=1 TZ=UTC GIT_AUTHOR_NAME="Burrow Host" GIT_AUTHOR_EMAIL="host@burrow.invalid" \
  GIT_COMMITTER_NAME="Burrow Host" GIT_COMMITTER_EMAIL="host@burrow.invalid" "$@"; }
fail() { echo "TETHER DEMO FAIL: $1"; exit 1; }

# The repository: main, and "later" one commit past it, for the fetch after the card comes back.
mkdir -p "$T/seed" "$T/www" "$T/plain" "$T/auth"
cp tests/devdemo/* "$T/seed/"
(cd "$T/seed" && hostgit git init -q -b main && hostgit git add -A &&
  GIT_AUTHOR_DATE=2026-12-03T12:00:00Z GIT_COMMITTER_DATE=2026-12-03T12:00:00Z hostgit git commit -q -m "tether: main" &&
  hostgit git checkout -q -b later && echo "fetched after the phone came back" > later.txt && hostgit git add later.txt &&
  GIT_AUTHOR_DATE=2026-12-03T12:01:00Z GIT_COMMITTER_DATE=2026-12-03T12:01:00Z hostgit git commit -q -m "tether: later") ||
  fail "the host could not make the repository"
hostgit git clone -q --bare "$T/seed" "$T/www/tether.git"
hostgit git -C "$T/www/tether.git" update-server-info
python3 -c 'import random, sys; random.seed(42); sys.stdout.buffer.write(random.randbytes(4 << 20))' > "$T/www/big.bin"

# Keys, the certificate, the wheel.
"$N/dropbearkey" -t ed25519 -f "$T/host.key" > /dev/null 2>&1
"$N/dropbearkey" -t ed25519 -f "$T/client.key" > /dev/null 2>&1
"$N/dropbearkey" -y -f "$T/client.key" | grep '^ssh-' > "$T/auth/authorized_keys"
chmod 700 "$T/auth" && chmod 600 "$T/auth/authorized_keys"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=host \
  -addext subjectAltName=DNS:host,IP:127.0.0.1 -keyout "$T/tls.key" -out "$T/tls.pem" 2>/dev/null
cp "$T/tls.pem" "$T/plain/ca.pem" && cp "$T/client.key" "$T/plain/client.key"
python3 tests/smoke/mkwheel.py "$T/plain/wheels" > /dev/null

# The servers, each on a free loopback port.
npm_serve "$B" "$W"
PORT=$(free_port) TLSPORT=$(free_port) SSHPORT=$(free_port)
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$T/plain" > "$W/tether-plain.log" 2>&1 &
PIDS="$PIDS $!"
python3 tests/smoke/tls-server.py "$TLSPORT" "$T/www" "$T/tls.pem" "$T/tls.key" > "$W/tether-tls.log" 2>&1 &
PIDS="$PIDS $!"
"$N/dropbear" -F -E -s -p "127.0.0.1:$SSHPORT" -r "$T/host.key" -D "$T/auth" -P "$T/dropbear.pid" > "$W/tether-dropbear.log" 2>&1 &
PIDS="$PIDS $!"
for p in $PORT $TLSPORT $SSHPORT; do
  for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $p))" 2>/dev/null && break; sleep 0.1; done
done

# Burrow's run: the phone is usb-net on the hub's port 1 (NIC_USB_DEV names it for device_del).
sed "s|@PORT@|$PORT|g; s|@TLSPORT@|$TLSPORT|g; s|@SSHPORT@|$SSHPORT|g; s|@SSHUSER@|$(id -un)|g; s|@NPMPORT@|$NPM_PORT|g; s|@SUM@|$(md5sum < "$T/www/big.bin" | cut -d' ' -f1)|g" \
  tests/smoke/keys/tether-demo.keys > "$W/tether-demo.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} $(NIC_MODEL=usb-net NIC_USB_DEV=",bus=netxhci.0,port=1.1,id=phone" nic_args "")" \
  SMOKE_NAME=tether-demo tests/smoke/smoke.sh "$IMG" tests/smoke/expect/tether-demo.txt "$TIMEOUT" "$W/tether-demo.keys"

# What the host's servers gave Burrow.
grep -q 'GET /big.bin HTTP/1.1" 200' "$W/tether-tls.log" || fail "the TLS server never served big.bin"
grep -q 'GET /tether.git/info/refs' "$W/tether-tls.log" || fail "the TLS server never served the repository"
grep -q 'GET /wheels/burrowhello-1.0-py3-none-any.whl HTTP/1.1" 200' "$W/tether-plain.log" || fail "the wheel was never served"
for t in semver debug chalk; do
  grep -q "GET /$t/-/$t-[0-9.]*\.tgz HTTP/1.1\" 200" "$W/npm-registry.log" || fail "the registry never served $t"
done
grep -qi 'auth succeeded\|pubkey auth succeeded' "$W/tether-dropbear.log" || fail "dropbear on the host saw no key login"
echo "TETHER DEMO PASS (through usb-net's RNDIS behind a hub with the wired card unplugged: HTTPS, git, pip, npm and ssh; the card pulled and back, git fetched; the wired card's link took the route back)"
