#!/usr/bin/env bash
# jail-demo.sh - the M39 demo (W39-S08, make jail-demo-smoke): two jails
# under svc on a fresh copy of <root>: web (busybox httpd, 64 MiB, 32
# processes, port 8090 published to its 80) and work (a shell held to a
# quarter of a CPU and 32 tasks); audit rules record the refusals of
# tests' escape attempts. The keys (tests/smoke/keys/jail-demo.keys) reach
# web from work and the root, hold work to its share and its processes,
# kill a memory hog in web alone, run user/jailescape in work, kill web's
# httpd for svc to restart; tests/smoke/jail-host.py fetches web's page
# through the published port. Then the stored audit log is read back and
# tests/smoke/jail-check.py wants it verified and every refusal's record
# to name its jail.
#
# Usage: tests/smoke/jail-demo.sh <build-dir> <img> <root.img> <auditverify> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" VERIFY="$4" TIMEOUT="${5:-420}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
export PATH="$PATH:/usr/sbin:/sbin"
. tests/smoke/ports.sh
P=$(free_port)
H=$(free_port)
D=$(mktemp -d)
trap 'rm -rf "$D"; kill $HOST 2>/dev/null || true' EXIT
echo "jail a page" > "$D/index.html"
echo "$H" > "$D/port"
cat > "$D/web.conf" <<'EOF'
# W39-S08: the demo's web jail
exec /bin/busybox httpd -f -p 80 -h /www
jail --root /jails/web --hostname web --net 10.99.0.2/24 --mem 64M --pids 32 --publish 8090:80
restart always
EOF
cat > "$D/work.conf" <<'EOF'
# W39-S08: the demo's work jail; its pid 1 is a shell that reaps what is
# orphaned to it (the fork bomb's sleeps), as an init must
exec /bin/busybox sh /etc/init.sh
jail --root /jails/work --hostname work --net 10.99.0.3/24 --cpu 25 --pids 32
restart always
EOF
cat > "$D/init.sh" <<'EOF'
# work's pid 1: ash's waits collect any child, the orphans too
while :; do sleep 2; done
EOF
cat > "$D/audit.rules" <<'EOF'
## the M39 demo (W39-S08): what a jail's root is refused
-a always,exit -F arch=b64 -S mount,unshare,settimeofday,clock_settime,reboot -F exit=-EPERM -k jail-escape
EOF
cmds="mkdir /jails
write $D/web.conf /etc/svc/web.conf
write $D/work.conf /etc/svc/work.conf
write $D/audit.rules /etc/audit/audit.rules
write $D/port /etc/jail-host-port"
for j in web work; do
  cmds="$cmds
mkdir /jails/$j
mkdir /jails/$j/bin
mkdir /jails/$j/proc
mkdir /jails/$j/tmp
mkdir /jails/$j/dev
mkdir /jails/$j/etc
write $B/busybox /jails/$j/bin/busybox
sif /jails/$j/bin/busybox mode 0100755
symlink /jails/$j/bin/sh /bin/busybox"
done
cmds="$cmds
mkdir /jails/web/www
write $D/index.html /jails/web/www/index.html
write $B/user/memtest /jails/web/bin/memtest
sif /jails/web/bin/memtest mode 0100755
write $D/init.sh /jails/work/etc/init.sh
write $B/user/jailescape /jails/work/bin/jailescape
sif /jails/work/bin/jailescape mode 0100755"
printf '%s\n' "$cmds" | debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/jail-host.py "$P" "$H" > "$W/jail-demo-host.log" 2>&1 &
HOST=$!
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P-:8090" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/jail-demo.txt "$TIMEOUT" tests/smoke/keys/jail-demo.keys
status=0
wait $HOST || status=$?
cat "$W/jail-demo-host.log"
[ $status -eq 0 ] || exit $status
e2fsck -fn "$ROOT" >/dev/null || { echo "JAIL DEMO FAIL: e2fsck rejects $ROOT"; exit 1; }
rm -rf "$W/jail-demo-log"
debugfs -R "rdump /var/log/audit $W" "$ROOT" >/dev/null 2>&1
mv "$W/audit" "$W/jail-demo-log"
python3 tests/smoke/jail-check.py "$VERIFY" "$W/jail-demo-log"
