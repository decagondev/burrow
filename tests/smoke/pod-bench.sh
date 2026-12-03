#!/usr/bin/env bash
# pod-bench.sh - what a container costs (W41-S10, make pod-bench, not in
# make test). The host first: build/pod-root's podman with runc (built for
# the census, tests/regression/census-pod.sh) times five runs of
# `podman run --rm alpine true`, rootless in a user namespace of its own
# with cgroups disabled (WSL delegates none to a user) on the overlay
# driver. Then <img> (go-unix.img) boots on <root.img> with PODDATA and
# tests/smoke/keys/pod-bench.keys runs user/lat outside and inside a
# container, the same five runs, 64 MiB on the overlay and on ext2, and a
# published container's page and a plain httpd's, which
# tests/smoke/pod-bench-host.py fetches through QEMU's forwards;
# tests/smoke/pod-budgets.py holds the numbers to M41's budgets.
#
# Usage: tests/smoke/pod-bench.sh <build-dir> <img> <root.img> <pod-data.img> [accel]
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" ROOT="$3" DATA="$4" ACCEL_NAME="${5:-tcg}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
export PATH="$PATH:/usr/sbin:/sbin"
. tests/smoke/ports.sh
CACHE="${POD_CACHE:-$HOME/.cache/burrow-pod}"
R=$(free_port) H=$(free_port) P1=$(free_port) P2=$(free_port)
D=$(mktemp -d /tmp/burrow-pod-bench.XXXXXX)
REG= HOST=
cleanup() { kill $REG $HOST 2>/dev/null || true; chmod -R u+w "$D" 2>/dev/null; rm -rf "$D"; }
trap cleanup EXIT
python3 tests/smoke/oci-registry.py "$R" --images "$CACHE/images" > "$W/pod-bench-registry.log" 2>&1 &
REG=$!
for _ in $(seq 50); do curl -s "http://127.0.0.1:$R/v2/" > /dev/null && break; sleep 0.1; done

# the host's five runs
[ -x "$CACHE/host/runc" ] || tests/regression/census-pod.sh "$B" > /dev/null # builds runc
P="$B/pod-root"
mkdir -p "$D/home" "$D/run" "$D/config"; chmod 0700 "$D/run"
cat > "$D/containers.conf" <<EOF
[containers]
init_path = "$P/libexec/podman/catatonit"
cgroups = "disabled"
[engine]
cgroup_manager = "cgroupfs"
conmon_path = ["$P/libexec/podman/conmon"]
events_logger = "file"
helper_binaries_dir = ["$P/libexec/podman"]
runtime = "crun"
static_dir = "$D/storage/libpod"
tmp_dir = "$D/run/libpod"
volume_path = "$D/storage/volumes"
[engine.runtimes]
crun = ["$D/crun"]
EOF
# podman runs only crun with cgroups disabled, and gives it crun's
# --cgroup-manager disabled (or =disabled): runc under crun's name, that
# flag dropped
cat > "$D/crun" <<EOF
#!/bin/sh
skip=
for a; do
  shift
  if [ -n "\$skip" ]; then skip=; continue; fi
  case "\$a" in
    --cgroup-manager) skip=1 ;;
    --cgroup-manager=*) ;;
    *) set -- "\$@" "\$a" ;;
  esac
done
exec $CACHE/host/runc "\$@"
EOF
chmod +x "$D/crun"
printf '[storage]\ndriver = "overlay"\ngraphroot = "%s"\nrunroot = "%s"\n[storage.options]\nignore_chown_errors = "true"\n' \
  "$D/storage" "$D/run/storage" > "$D/storage.conf"
cat > "$D/steps.sh" <<EOF
pm() { "$P/bin/podman" --runtime-flag root=$D/run/runc --runtime-flag rootless=true "\$@"; }
pm pull -q --signature-policy $P/etc/containers/policy.json --tls-verify=false localhost:$R/alpine >/dev/null
pm run --rm --network none --security-opt seccomp=unconfined localhost:$R/alpine true || exit 1
a=\$(date +%s.%N)
for i in 1 2 3 4 5; do pm run --rm --network none --security-opt seccomp=unconfined localhost:$R/alpine true; done
b=\$(date +%s.%N)
echo "pod host five runs \$a \$b seconds"
pm rm -af >/dev/null 2>&1
EOF
# runc was built for the census without seccomp, so the host's runs have
# seccomp unconfined (Burrow's load podman's default profile: the host is
# favoured slightly). _CONTAINERS_USERNS_CONFIGURED: podman acts as
# rootless in a user namespace it did not make (one id mapped, so no devpts
# gid=5), as its own re-exec does
_CONTAINERS_USERNS_CONFIGURED=done _CONTAINERS_ROOTLESS_UID=$(id -u) _CONTAINERS_ROOTLESS_GID=$(id -g) \
  HOME="$D/home" XDG_RUNTIME_DIR="$D/run" XDG_CONFIG_HOME="$D/config" CONTAINERS_CONF="$D/containers.conf" \
  CONTAINERS_STORAGE_CONF="$D/storage.conf" CONTAINERS_REGISTRIES_CONF="$P/etc/containers/registries.conf" \
  unshare -rm sh "$D/steps.sh" > "$W/pod-bench-host-runs.log" 2>&1 \
  || { echo "POD BENCH FAIL: podman on the host:"; tail -15 "$W/pod-bench-host-runs.log"; exit 1; }
grep '^pod host five runs' "$W/pod-bench-host-runs.log"

# Burrow
echo "host:$R" > "$D/registry"
echo "$H" > "$D/host"
printf '%s\n' "write $D/registry /etc/pod-registry" "write $D/host /etc/pod-host" \
  "write $B/user/lat /root/lat" "sif /root/lat mode 0100755" | debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/pod-bench-host.py "$H" "$P1" "$P2" 50 900 > "$W/pod-bench-host.log" 2>&1 &
HOST=$!
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=virtio -drive file=$DATA,format=raw,if=virtio,snapshot=on -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P1-:8080,hostfwd=tcp:127.0.0.1:$P2-:8090" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/pod-bench.txt 900 tests/smoke/keys/pod-bench.keys
wait $HOST
HOST=
cat "$W/pod-bench-host.log"
python3 tests/smoke/pod-budgets.py "$W/smoke-pod-bench.log" "$W/pod-bench-host-runs.log" "$W/pod-bench-host.log" "$ACCEL_NAME"
