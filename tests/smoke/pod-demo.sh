#!/usr/bin/env bash
# pod-demo.sh - the M41 demo (W41-S10, make pod-demo-smoke): <root.img> (a
# fresh root) gets the host's registry and web port, svc's podweb service
# (a busybox httpd container through `podman run`, published as 8082) and
# an audit rule that records every execve; <img> (go-svc.img, kargs svc
# login) boots with the PODDATA disk and tests/smoke/keys/pod-demo.keys
# runs root's containers, the service and burrow's rootless ones.
# tests/smoke/oci-registry.py serves the pinned images and
# tests/smoke/pod-demo-host.py fetches web (8080), rweb (8081) and svcweb
# (8082) through QEMU's forwards. Then the disk is checked, the stored
# audit log read back, and tests/smoke/pod-demo-check.py wants every
# container's processes recorded under its name (subj.jail).
#
# Usage: tests/smoke/pod-demo.sh <img> <root.img> <pod-data.img> <auditverify> [timeout]
set -euo pipefail
IMG="$1" ROOT="$2" DATA="$3" VERIFY="$4" TIMEOUT="${5:-1200}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"
export PATH="$PATH:/usr/sbin:/sbin"
. tests/smoke/ports.sh
R=$(free_port)
H=$(free_port)
P1=$(free_port)
P2=$(free_port)
P3=$(free_port)
D=$(mktemp -d)
REG= HOST=
trap 'rm -rf "$D"; kill $REG $HOST 2>/dev/null || true' EXIT
echo "host:$R" > "$D/registry"
echo "$H" > "$D/host"
cat > "$D/podweb.conf" <<'EOF'
# W41-S10: a container as a service (tests/smoke/pod-demo.sh)
exec /bin/busybox sh /etc/podweb.sh
restart always
EOF
cat > "$D/podweb.sh" <<'EOF'
# W41-S10: svc's podweb: podman runs svcweb in the foreground, pulling its
# image from the host's registry when it is missing; --init, so svc's
# SIGTERM (forwarded by podman) stops httpd
# svc gives a service only PATH, HOME and SVC_NAME: podman wants pod.env's
# configuration, and netavark finds nft on PATH
set -a; . /opt/pod/pod.env; set +a
PATH=/opt/pod/bin:$PATH
R=$(cat /etc/pod-registry)
exec /opt/pod/bin/podman run --rm --replace --init --name svcweb --pull missing --tls-verify=false -p 8082:8000 \
  $R/busybox:latest sh -c 'mkdir /w; echo pod demo $(hostname) > /w/index.html; exec httpd -f -p 8000 -h /w'
EOF
cat > "$D/audit.rules" <<'EOF'
## the M41 demo (W41-S10): every program run, so each container's are seen
-a always,exit -F arch=b64 -S execve -k pod-exec
EOF
printf '%s\n' "write $D/registry /etc/pod-registry" "write $D/host /etc/pod-host" \
  "write $D/podweb.conf /etc/svc/podweb.conf" "write $D/podweb.sh /etc/podweb.sh" \
  "rm /etc/audit/audit.rules" "write $D/audit.rules /etc/audit/audit.rules" | debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/oci-registry.py "$R" --images "$HOME/.cache/burrow-pod/images" > "$W/pod-demo-registry.log" 2>&1 &
REG=$!
python3 tests/smoke/pod-demo-host.py "$H" "$TIMEOUT" web="$P1" rweb="$P2" svcweb="$P3" > "$W/pod-demo-host.log" 2>&1 &
HOST=$!
FWD=",hostfwd=tcp:127.0.0.1:$P1-:8080,hostfwd=tcp:127.0.0.1:$P2-:8081,hostfwd=tcp:127.0.0.1:$P3-:8082"
# the root on virtio-blk, as the run targets have it: under nested KVM an IDE
# command costs milliseconds (BUG-0066), and unpacking an image is thousands
# of them (a pull of alpine took 171 s on IDE, 17 s on virtio-blk)
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=virtio -drive file=$DATA,format=raw,if=virtio,snapshot=on -nic user,model=${NIC_MODEL:-e1000}$FWD" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/pod-demo.txt "$TIMEOUT" tests/smoke/keys/pod-demo.keys
status=0
wait $HOST || status=$?
HOST=
cat "$W/pod-demo-host.log"
[ $status -eq 0 ] || exit $status
e2fsck -fn "$ROOT" >/dev/null || { echo "POD DEMO FAIL: e2fsck rejects $ROOT"; exit 1; }
echo "POD DEMO DISK PASS (e2fsck after root's and burrow's containers)"
rm -rf "$W/pod-demo-log" "$W/audit"
debugfs -R "rdump /var/log/audit $W" "$ROOT" >/dev/null 2>&1
mv "$W/audit" "$W/pod-demo-log"
python3 tests/smoke/pod-demo-check.py "$VERIFY" "$W/pod-demo-log"
