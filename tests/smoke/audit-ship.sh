#!/bin/sh
# audit-ship.sh - the audit log shipped to another machine (W37-S05, make
# audit-ship-smoke): the host runs tests/smoke/audit-collector.py (TLS
# syslog with a certificate made here, and NTP) on free loopback ports; a
# test root gets the verifier's public key, the certificate as the
# collector's CA and /etc/audit/auditshipd.conf naming "host" (10.0.2.2);
# go-audit.img boots it with the clock in 2020 (keys/audit-ship.keys:
# TLS refused, ntpd, records, a cut connection, a clean stop, a restart).
# Then audit-ship-check.py holds the collector's copy against the log on
# the disk, and e2fsck. Usage: audit-ship.sh <img> <root-test.img>
# <auditverify> <out-dir> <qemu-extra-for-disk>
# Docs: docs/04-plan/waves/WAVE-37-audit.md.
set -eu
IMG=$1 ROOT=$2 VERIFY=$(realpath "$3") OUT=$(realpath "$4") DRIVE=$5
PATH="$PATH:/usr/sbin:/sbin"
SMOKE_OUT=${SMOKE_OUT:-$OUT}
. tests/smoke/ports.sh
DISK=$OUT/audit-ship.img
W=$OUT/audit-ship-work
rm -rf "$W" && mkdir -p "$W/col"
cp "$ROOT" "$DISK"
"$VERIFY" -genkey "$W/priv" "$W/pub"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=host -addext subjectAltName=DNS:host \
	-keyout "$W/collector.key" -out "$W/collector.pem" 2>/dev/null
PORT=$(free_port) NTPPORT=$(free_port)
printf 'server=host:%s\nca=/etc/audit/collector.pem\n' "$PORT" > "$W/auditshipd.conf"
debugfs -w "$DISK" >/dev/null 2>&1 <<EOF
write $W/pub /etc/audit/verifier.pub
write $W/collector.pem /etc/audit/collector.pem
write $W/auditshipd.conf /etc/audit/auditshipd.conf
EOF
for f in verifier.pub collector.pem auditshipd.conf; do
	debugfs -w -R "sif /etc/audit/$f uid 0" "$DISK" >/dev/null 2>&1
	debugfs -w -R "sif /etc/audit/$f gid 0" "$DISK" >/dev/null 2>&1
done
debugfs -R "stat /etc/audit/auditshipd.conf" "$DISK" 2>/dev/null | grep -q "Size: " || { echo "AUDIT SHIP FAIL: debugfs did not write the test files"; exit 1; }

python3 tests/smoke/audit-collector.py "$PORT" "$W/collector.pem" "$W/collector.key" "$W/col" 40 "$NTPPORT" &
COL=$!
trap 'kill $COL 2>/dev/null || true' EXIT
for _ in $(seq 100); do grep -q listening "$W/col/collector.log" 2>/dev/null && break; sleep 0.1; done
sed "s/@NTPPORT@/$NTPPORT/g" tests/smoke/keys/audit-ship.keys > "$W/audit-ship.keys"
QEMU_EXTRA="$DRIVE -rtc base=2020-01-02T03:04:05" tests/smoke/smoke.sh "$IMG" tests/smoke/expect/audit-ship.txt 400 "$W/audit-ship.keys"
kill $COL 2>/dev/null || true
e2fsck -fn "$DISK" >/dev/null || { echo "AUDIT SHIP FAIL: e2fsck rejects $DISK"; exit 1; }
mkdir -p "$W/log"
debugfs -R "rdump /var/log/audit $W/log" "$DISK" >/dev/null 2>&1
python3 tests/smoke/audit-ship-check.py "$VERIFY" "$W/priv" "$W/col" "$W/log/audit"
