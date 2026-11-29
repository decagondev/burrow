#!/usr/bin/env bash
# sandbox-demo.sh - the M38 demo (W38-S07, make sandbox-demo-smoke): a fresh
# test root gets a compromised CGI program (user/cgipwn as
# /var/www/cgi-bin/pwn), a world-readable /srv/notes.txt outside httpd's
# Landlock domain, scload and aslrtest, audit rules for the refusals that
# are not the sandbox's own records (the permission bits, a dropped
# capability), the verifier's key, and auditshipd's configuration with
# the collector's certificate. go-svc.img (kargs svc login) boots it with
# NETDATA: svc starts syslogd, httpd, dropbear and auditshipd, each in its
# sandbox. tests/smoke/sandbox-host.py fetches httpd's page and the CGI's
# and logs in as root over ssh; the console's keys
# (tests/smoke/keys/sandbox-demo.keys) run aslrtest and scload, wait for
# the host, kill httpd for svc to restart, and stop auditshipd so its
# last anchor goes out. tests/smoke/sandbox-check.py then wants every
# refusal's record, with its subject, in the collector's verified copy.
# Usage: sandbox-demo.sh <build-dir> <go-svc.img> <root-test.img> <auditverify> <out-dir> [timeout]
# Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S07).
set -euo pipefail
B=$1 IMG=$2 ROOT=$3 VERIFY=$(realpath "$4") OUT=$(realpath "$5") TIMEOUT=${6:-480}
PATH="$PATH:/usr/sbin:/sbin"
export SMOKE_OUT=${SMOKE_OUT:-$OUT}
. tests/smoke/ports.sh
DISK=$OUT/sandbox-root.img
W=$OUT/sandbox-demo-work
rm -rf "$W" && mkdir -p "$W/col" "$W/log"
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/sandbox-demo"
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/sandbox-demo"
cp "$ROOT" "$DISK"
"$VERIFY" -genkey "$W/priv" "$W/pub"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=host -addext subjectAltName=DNS:host \
	-keyout "$W/collector.key" -out "$W/collector.pem" 2>/dev/null
PORT=$(free_port) NTPPORT=$(free_port) SSHP=$(free_port) HTTPP=$(free_port)
printf 'server=host:%s\nca=/etc/audit/collector.pem\n' "$PORT" > "$W/auditshipd.conf"
cat > "$W/audit.rules" <<'EOF'
## the M38 demo (W38-S07): refusals the sandbox does not record itself
## a CGI refused by the permission bits (www is uid 80)
-a always,exit -F arch=b64 -S open,openat -F exit=-EACCES -F uid=80 -k sandbox-dac
## a capability the session's bounding set lacks (the clock's CAP_SYS_TIME)
-a always,exit -F arch=b64 -S clock_settime,settimeofday -F exit=-EPERM -k sandbox-cap
EOF
printf 'svc: notes outside httpd\x27s sandbox\n' > "$W/notes.txt"
debugfs -w "$DISK" >/dev/null 2>&1 <<EOF
write $W/pub /etc/audit/verifier.pub
write $W/collector.pem /etc/audit/collector.pem
write $W/auditshipd.conf /etc/audit/auditshipd.conf
write $W/audit.rules /etc/audit/audit.rules
mkdir /srv
write $W/notes.txt /srv/notes.txt
mkdir /var/www/cgi-bin
write $B/user/cgipwn /var/www/cgi-bin/pwn
write $B/user/scload /bin/scload
write $B/user/aslrtest /bin/aslrtest
EOF
for f in /etc/audit/verifier.pub /etc/audit/collector.pem /etc/audit/auditshipd.conf /etc/audit/audit.rules \
	/srv /srv/notes.txt /var/www/cgi-bin /var/www/cgi-bin/pwn /bin/scload /bin/aslrtest; do
	debugfs -w -R "sif $f uid 0" "$DISK" >/dev/null 2>&1
	debugfs -w -R "sif $f gid 0" "$DISK" >/dev/null 2>&1
done
for f in /srv /var/www/cgi-bin; do debugfs -w -R "sif $f mode 040755" "$DISK" >/dev/null 2>&1; done
for f in /var/www/cgi-bin/pwn /bin/scload /bin/aslrtest; do debugfs -w -R "sif $f mode 0100755" "$DISK" >/dev/null 2>&1; done
debugfs -w -R "sif /srv/notes.txt mode 0100644" "$DISK" >/dev/null 2>&1
debugfs -R "stat /var/www/cgi-bin/pwn" "$DISK" 2>/dev/null | grep -q "Size: " || { echo "SANDBOX DEMO FAIL: debugfs did not write the test files"; exit 1; }

python3 tests/smoke/audit-collector.py "$PORT" "$W/collector.pem" "$W/collector.key" "$W/col" 0 "$NTPPORT" &
COL=$!
python3 tests/smoke/sandbox-host.py "$SSHP" "$HTTPP" "$WORK" "$W/host" > "$W/host.log" 2>&1 &
HOST=$!
trap 'kill $COL $HOST 2>/dev/null || true' EXIT
for _ in $(seq 100); do grep -q listening "$W/col/collector.log" 2>/dev/null && break; sleep 0.1; done
QEMU_EXTRA="-drive file=$DISK,format=raw,if=ide,index=1,media=disk -drive file=$B/net-data.img,format=raw,if=ide,index=2,media=disk -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$SSHP-:22,hostfwd=tcp:127.0.0.1:$HTTPP-:80" \
	tests/smoke/smoke.sh "$IMG" tests/smoke/expect/sandbox-demo.txt "$TIMEOUT" tests/smoke/keys/sandbox-demo.keys
status=0
wait $HOST || status=$?
cat "$W/host.log"
kill $COL 2>/dev/null || true
[ $status -eq 0 ] || exit $status
e2fsck -fn "$DISK" >/dev/null || { echo "SANDBOX DEMO FAIL: e2fsck rejects $DISK"; exit 1; }
debugfs -R "rdump /var/log/audit $W/log" "$DISK" >/dev/null 2>&1
python3 tests/smoke/sandbox-check.py "$VERIFY" "$W/priv" "$W/col/received.log" "$W/host"
