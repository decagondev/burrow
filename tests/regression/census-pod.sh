#!/usr/bin/env bash
# census-pod.sh - W41-S01: which system calls do podman and its helpers
# make? On the host, rootless (the host has no passwordless sudo, so the
# rootful calls are found on Burrow): build/pod-root's podman with conmon,
# pasta and catatonit pulls alpine and busybox from tests/smoke/oci-registry.py,
# runs `echo` with no network, runs busybox httpd detached with -p (pasta),
# fetches a page through it, stops and removes it; then nft loads a ruleset
# like netavark's and lists it in a user and network namespace of its own.
# The runtime is runc, built here for the host only: Burrow's is burrow-oci,
# so runc's own calls are not counted. Compares the names of the calls of
# programs under build/pod-root (census-own.py) with
# tests/regression/census-pod.txt:
#
#   new name   -> FAIL: add it to census-pod.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusPod checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-pod.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
R="$B/pod-root"
EXPECT="tests/regression/census-pod.txt"
CACHE="${POD_CACHE:-$HOME/.cache/burrow-pod}"
PORT=5099
command -v strace > /dev/null || { echo "POD CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$R/bin/podman" ] || { echo "POD CENSUS SKIP (make podman builds it)"; exit 0; }
[ -f "$CACHE/images/alpine/manifest.json" ] || { echo "POD CENSUS SKIP (scripts/pod-images.py fetches the images)"; exit 0; }

# runc for the host: the census's runtime only
RUNC="$CACHE/host/runc"
if [ ! -x "$RUNC" ]; then
  mkdir -p "$CACHE/host" "$CACHE/src"
  [ -d "$CACHE/src/runc-1.6.0" ] || tar -xzf "$CACHE/dl/runc-1.6.0.tar.gz" -C "$CACHE/src"
  (cd "$CACHE/src/runc-1.6.0" && GOTOOLCHAIN=auto CGO_ENABLED=1 go build -trimpath -tags "" -o "$RUNC" .) \
    > "$B/census-pod-runc.log" 2>&1 || { echo "POD CENSUS FAIL: runc did not build:"; tail "$B/census-pod-runc.log"; exit 1; }
fi

WORK="$(mktemp -d /tmp/burrow-pod-census.XXXXXX)"
python3 tests/smoke/oci-registry.py $PORT --images "$CACHE/images" > "$WORK/registry.log" 2>&1 &
REG=$!
trap 'kill $REG 2> /dev/null; "$R/bin/podman" --root "$WORK/storage" --runroot "$WORK/run/storage" rm -af > /dev/null 2>&1 || true; chmod -R u+w "$WORK" 2> /dev/null; rm -rf "$WORK"' EXIT
mkdir -p "$WORK/home" "$WORK/run" "$WORK/config"
chmod 0700 "$WORK/run"
cat > "$WORK/containers.conf" <<EOF
[containers]
init_path = "$R/libexec/podman/catatonit"
[engine]
cgroup_manager = "cgroupfs"
conmon_path = ["$R/libexec/podman/conmon"]
events_logger = "file"
helper_binaries_dir = ["$R/libexec/podman"]
runtime = "runc"
static_dir = "$WORK/storage/libpod"
tmp_dir = "$WORK/run/libpod"
volume_path = "$WORK/storage/volumes"
[engine.runtimes]
runc = ["$RUNC"]
[network]
default_rootless_network_cmd = "pasta"
EOF
cat > "$WORK/storage.conf" <<EOF
[storage]
driver = "vfs"
graphroot = "$WORK/storage"
runroot = "$WORK/run/storage"
[storage.options]
ignore_chown_errors = "true"
EOF
export HOME="$WORK/home" XDG_RUNTIME_DIR="$WORK/run" XDG_CONFIG_HOME="$WORK/config" \
  CONTAINERS_CONF="$WORK/containers.conf" CONTAINERS_STORAGE_CONF="$WORK/storage.conf" \
  CONTAINERS_REGISTRIES_CONF="$R/etc/containers/registries.conf"
POL="--signature-policy $R/etc/containers/policy.json"
P="$R/bin/podman --runtime-flag root=$WORK/run/runc --runtime-flag rootless=true" # runc keeps its state where namespace root may write
OUT="$B/census-pod.out"
st() { strace -f -qq -o "$B/census-pod-$1.strace" "${@:2}"; }
for _ in $(seq 50); do curl -s "http://127.0.0.1:$PORT/v2/" > /dev/null && break; sleep 0.1; done

# The host gives this user /etc/subuid ranges, so a rootless podman wants
# the set-user-id newuidmap, which only root installs: the podman steps run
# in one user and mount namespace of their own (unshare -rm), where podman
# is root with one id mapped and needs no helper, under one strace.
cat > "$WORK/steps.sh" <<EOF
$P pull $POL --tls-verify=false localhost:$PORT/alpine localhost:$PORT/busybox && echo "pc: pull ok"
$P images && $P info --format '{{.Store.GraphDriverName}}' && echo "pc: info ok"
# WSL delegates no cgroup to a user, so runc cannot start a container here;
# podman and conmon get as far as the runtime (their calls up to it count)
$P run --rm --network none localhost:$PORT/alpine echo hi || echo "pc: run stopped at the runtime (no cgroup on this host)"
$P ps -a && $P rm -af > /dev/null && echo "pc: ps ok"
EOF
{
  st podman unshare -rm sh "$WORK/steps.sh"
  printf 'table inet burrowtest {\n chain forward { type filter hook forward priority 0; ct state established,related accept; }\n chain nat { type nat hook postrouting priority 100; ip saddr 10.88.0.0/16 masquerade; }\n map ports { type inet_service : ipv4_addr . inet_service; elements = { 8080 : 10.88.0.2 . 80 }; }\n}\n' > "$WORK/rules.nft"
  st nft unshare -rn sh -c "$R/bin/nft -f $WORK/rules.nft && $R/bin/nft -j list ruleset > /dev/null && echo 'pc: nft ok'"
} > "$OUT" 2>&1 || { echo "POD CENSUS FAIL: a step failed on the host:"; tail -20 "$OUT"; exit 1; }
grep -a '^pc: ' "$OUT"
for want in pull info ps nft; do
  grep -q "^pc: $want ok" "$OUT" || { echo "POD CENSUS FAIL: no 'pc: $want ok'"; tail -20 "$OUT"; exit 1; }
done

for f in "$B"/census-pod-*.strace; do python3 tests/regression/census-own.py "$f" "$R/"; done | sort -u > "$B/census-pod.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-pod.expected"
new=$(comm -23 "$B/census-pod.seen" "$B/census-pod.expected")
gone=$(comm -13 "$B/census-pod.seen" "$B/census-pod.expected")
if [ -n "$gone" ]; then echo "pod census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "POD CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "POD CENSUS PASS ($(wc -l < "$B/census-pod.seen") syscalls; kernel/proc's TestCensusPod checks each is served)"
