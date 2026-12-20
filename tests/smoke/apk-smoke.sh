#!/usr/bin/env bash
# apk-smoke.sh - burrow-apk on Burrow (W52-S03, make apk-smoke): <root.img>
# (a fresh root) gets /etc/burrow-apk.conf naming the host's registry
# (tests/smoke/oci-registry.py, the pinned alpine325) and the host's Alpine
# mirror (tests/smoke/apk-mirror.py over ~/.cache/burrow-apk), and <img>
# (go-unix.img) boots with PODDATA; tests/smoke/keys/apk.keys logs burrow
# in and makes a keep-id container, installs mc, htop and ncdu, runs id,
# htop on the console and a file into the home, exports htop, shares a
# /dev/shm name with the host, removes ncdu and then the container. After
# the boot: every package the mirror served was fetched once, and e2fsck
# accepts the root. Never reaches the internet.
# Usage: tests/smoke/apk-smoke.sh <img> <root.img> <pod-data.img> [timeout]
# Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S03).
set -euo pipefail
IMG="$1" ROOT="$2" DATA="$3" TIMEOUT="${4:-900}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"
. tests/smoke/ports.sh
R=$(free_port)
M=$(free_port)
D=$(mktemp -d)
trap 'rm -rf "$D"; kill $REG $MIR 2>/dev/null || true' EXIT
DIGEST=$(grep "'alpine325'" scripts/pod-images.py | grep -o 'sha256:[0-9a-f]*') || {
  echo "APK SMOKE FAIL: no alpine325 in scripts/pod-images.py"; exit 1; }
cat > "$D/burrow-apk.conf" <<EOF
IMAGE=host:$R/alpine325@$DIGEST
REPOS="http://10.0.2.2:$M/v3.25/main http://10.0.2.2:$M/v3.25/community"
PULL_FLAGS=--tls-verify=false
EOF
echo "host:$R" > "$D/registry"
# BUG-0237: htop's header the same height on any number of CPUs (six rows
# on the left, as four CPUs' default), so apk.screen's pixels hold on one
# CPU too; the keys copy it to ~/.config/htop before htop runs
cat > "$D/htoprc" <<EOF
config_reader_min_version=3
screen_tabs=1
header_layout=two_50_50
column_meters_0=CPU Blank Blank Blank Memory Swap
column_meter_modes_0=1 2 2 2 1 1
column_meters_1=Tasks LoadAverage Uptime
column_meter_modes_1=2 2 2
EOF
printf 'write %s /etc/burrow-apk.conf\nsif /etc/burrow-apk.conf mode 0100644\nwrite %s /etc/pod-registry\nwrite %s /etc/apk-smoke-htoprc\nsif /etc/apk-smoke-htoprc mode 0100644\n' \
  "$D/burrow-apk.conf" "$D/registry" "$D/htoprc" | PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/oci-registry.py "$R" --images "$HOME/.cache/burrow-pod/images" > "$W/oci-registry.log" 2>&1 &
REG=$!
python3 tests/smoke/apk-mirror.py "$M" > "$W/apk-mirror.log" 2>&1 &
MIR=$!
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -drive file=$DATA,format=raw,if=virtio,snapshot=on -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/apk.txt "$TIMEOUT" tests/smoke/keys/apk.keys
# each package once: apk's cache and the retries it never needed
dups=$(grep -o 'GET [^ ]*\.apk 200' "$W/apk-mirror.log" | sort | uniq -d)
n=$(grep -c 'GET [^ ]*\.apk 200' "$W/apk-mirror.log" || true)
for p in mc htop ncdu; do
  [ "$(grep -c "GET /v3.25/[a-z]*/x86_64/$p-[0-9][^ ]*\.apk 200" "$W/apk-mirror.log")" = 1 ] || {
    echo "APK MIRROR FAIL: $p not fetched exactly once"; exit 1; }
done
if [ -n "$dups" ]; then
  echo "APK MIRROR FAIL: fetched twice: $dups"; exit 1
fi
echo "APK MIRROR PASS ($n packages, each once)"
PATH="$PATH:/usr/sbin:/sbin" e2fsck -fn "$ROOT" >/dev/null || { echo "APK DISK FAIL: e2fsck rejects $ROOT"; exit 1; }
echo "APK DISK PASS (e2fsck after the container was removed)"
