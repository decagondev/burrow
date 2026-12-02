#!/usr/bin/env bash
# pod-smoke.sh - podman on Burrow (W41-S01, make pod-smoke): <root.img> (a
# copy of the test root) gets the host's registry address in
# /etc/pod-registry, tests/smoke/oci-registry.py serves the pinned test
# images (make pod-images) on a free port, and <img> (go-unix.img) boots
# with the PODDATA disk; tests/smoke/keys/pod.keys runs podman version and
# info, the helpers, and since W41-S03 pulls alpine onto the overlay
# driver, creates a container and mounts its merged tree. With POD_HOST=1
# (W41-S07's network boot) the host's web port is /etc/pod-host, a free
# host port is forwarded to the guest's 8080 and tests/smoke/pod-host.py
# serves the outside page and fetches the published one (pod-host.log).
#
# Usage: tests/smoke/pod-smoke.sh <img> <root.img> <pod-data.img> [timeout]
set -euo pipefail
IMG="$1" ROOT="$2" DATA="$3" TIMEOUT="${4:-300}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"
. tests/smoke/ports.sh
R=$(free_port)
D=$(mktemp -d)
HOST= FWD=
trap 'rm -rf "$D"; kill $REG $HOST 2>/dev/null || true' EXIT
echo "host:$R" > "$D/registry"
printf 'write %s /etc/pod-registry\n' "$D/registry" | PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" >/dev/null 2>&1
if [ "${POD_HOST:-0}" = 1 ]; then
  P=$(free_port)
  H=$(free_port)
  echo "$H" > "$D/host"
  printf 'write %s /etc/pod-host\n' "$D/host" | PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" >/dev/null 2>&1
  python3 tests/smoke/pod-host.py "$P" "$H" "$TIMEOUT" > "$W/pod-host.log" 2>&1 &
  HOST=$!
  FWD=",hostfwd=tcp:127.0.0.1:$P-:8080"
fi
python3 tests/smoke/oci-registry.py "$R" --images "$HOME/.cache/burrow-pod/images" > "$W/oci-registry.log" 2>&1 &
REG=$!
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -drive file=$DATA,format=raw,if=virtio,snapshot=on -nic user,model=${NIC_MODEL:-e1000}$FWD" \
  tests/smoke/smoke.sh "$IMG" "${POD_EXPECT:-tests/smoke/expect/pod.txt}" "$TIMEOUT" "${POD_KEYS:-tests/smoke/keys/pod.keys}"
if [ -n "$HOST" ]; then # the host's fetch must have passed too
  cat "$W/pod-host.log"
  grep -q "POD HOST PASS" "$W/pod-host.log"
fi
