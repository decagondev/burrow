#!/bin/sh
# audit-demo.sh - the M37 demo (W37-S07, make audit-demo-smoke): a fresh
# test root gets /etc/audit/audit.rules (initrd/etc/audit/pci.rules, the
# STIG's rules without their -D and -e 2, and a watch on the cardholder
# data in /srv/cardholder), the verifier's public key, the collector's
# certificate and auditshipd.conf; go-unix.img boots it twice with the
# clock in 2020 (keys/audit-demo.keys: PCI DSS 10.2.1.1-7 and the STIG's
# items, a restart, then the log shipped). tests/smoke/audit-check.py
# wants every item's record in the collector's copy, the copy verified and
# sealed, a tampered copy named at its line; then e2fsck.
# Usage: audit-demo.sh <go-unix.img> <root-test.img> <auditverify> <out-dir> <qemu-extra-for-disk>
# Docs: docs/04-plan/waves/WAVE-37-audit.md.
set -eu
IMG=$1 ROOT=$2 VERIFY=$(realpath "$3") OUT=$(realpath "$4") DRIVE=$5
PATH="$PATH:/usr/sbin:/sbin"
SMOKE_OUT=${SMOKE_OUT:-$OUT}
. tests/smoke/ports.sh
DISK=$OUT/audit-demo.img
W=$OUT/audit-demo-work
rm -rf "$W" && mkdir -p "$W/col" "$W/log"
cp "$ROOT" "$DISK"
"$VERIFY" -genkey "$W/priv" "$W/pub"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=host -addext subjectAltName=DNS:host \
	-keyout "$W/collector.key" -out "$W/collector.pem" 2>/dev/null
PORT=$(free_port) NTPPORT=$(free_port)
printf 'server=host:%s\nca=/etc/audit/collector.pem\n' "$PORT" > "$W/auditshipd.conf"
{
	cat initrd/etc/audit/pci.rules
	echo
	echo "## the STIG's rules (initrd/etc/audit/stig.rules without -D and -e 2)"
	grep -vxE -- '-D|-e 2' initrd/etc/audit/stig.rules
	echo
	echo "## 10.2.1.1 individual users' access to cardholder data"
	echo "-w /srv/cardholder -p rwa -k 10.2.1.1-cardholder"
} > "$W/audit.rules"
printf '4111111111111111\n' > "$W/pans.txt"
debugfs -w "$DISK" >/dev/null 2>&1 <<EOF
write $W/pub /etc/audit/verifier.pub
write $W/collector.pem /etc/audit/collector.pem
write $W/auditshipd.conf /etc/audit/auditshipd.conf
write $W/audit.rules /etc/audit/audit.rules
mkdir /srv
mkdir /srv/cardholder
write $W/pans.txt /srv/cardholder/pans.txt
EOF
for f in /etc/audit/verifier.pub /etc/audit/collector.pem /etc/audit/auditshipd.conf /etc/audit/audit.rules /srv /srv/cardholder /srv/cardholder/pans.txt; do
	debugfs -w -R "sif $f uid 0" "$DISK" >/dev/null 2>&1
	debugfs -w -R "sif $f gid 0" "$DISK" >/dev/null 2>&1
done
debugfs -w -R "sif /srv/cardholder mode 040755" "$DISK" >/dev/null 2>&1
debugfs -w -R "sif /srv/cardholder/pans.txt uid 1000" "$DISK" >/dev/null 2>&1 # burrow's, 0600
debugfs -w -R "sif /srv/cardholder/pans.txt mode 0100600" "$DISK" >/dev/null 2>&1
debugfs -R "stat /etc/audit/audit.rules" "$DISK" 2>/dev/null | grep -q "Size: " || { echo "AUDIT DEMO FAIL: debugfs did not write the test files"; exit 1; }

python3 tests/smoke/audit-collector.py "$PORT" "$W/collector.pem" "$W/collector.key" "$W/col" 0 "$NTPPORT" &
COL=$!
trap 'kill $COL 2>/dev/null || true' EXIT
for _ in $(seq 100); do grep -q listening "$W/col/collector.log" 2>/dev/null && break; sleep 0.1; done
sed "s/@NTPPORT@/$NTPPORT/g" tests/smoke/keys/audit-demo.keys > "$W/audit-demo.keys"
ALLOW_REBOOT=1 QEMU_EXTRA="$DRIVE -rtc base=2020-01-02T03:04:05" \
	tests/smoke/smoke.sh "$IMG" tests/smoke/expect/audit-demo.txt 600 "$W/audit-demo.keys"
kill $COL 2>/dev/null || true
e2fsck -fn "$DISK" >/dev/null || { echo "AUDIT DEMO FAIL: e2fsck rejects $DISK"; exit 1; }
debugfs -R "rdump /var/log/audit $W/log" "$DISK" >/dev/null 2>&1
python3 tests/smoke/audit-check.py "$VERIFY" "$W/priv" "$W/col/received.log" "$W/log/audit"
