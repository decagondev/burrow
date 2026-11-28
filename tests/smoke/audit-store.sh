#!/bin/sh
# audit-store.sh - the stored audit log end to end (W37-S04, make
# audit-smoke): a test root disk gets a verifier key pair's public half
# (/etc/audit/verifier.pub), the private half for Burrow's own check, and
# auditverify; go-audit.img (kargs login audit=halt audit_size=32768)
# boots it twice. After the first boot (keys/audit-1.keys) the host
# copies the log out with debugfs, auditverify passes it, the flag change
# and the rotation are in it, and three tampered copies (a record edited,
# one removed, two swapped) are each refused at the right line
# (audit-tamper.py). The second boot (keys/audit-2.keys) fills the disk
# and must halt with the reason. e2fsck after each boot.
# Usage: audit-store.sh <img> <root-test.img> <auditverify> <out-dir> <qemu-extra-for-disk>
# Docs: docs/04-plan/waves/WAVE-37-audit.md.
set -eu
IMG=$1 ROOT=$2 VERIFY=$(realpath "$3") OUT=$(realpath "$4") DRIVE=$5
SBIN="/usr/sbin:/sbin"
PATH="$PATH:$SBIN"
DISK=$OUT/audit-test.img
W=$OUT/audit-work
rm -rf "$W" && mkdir -p "$W"
cp "$ROOT" "$DISK"
"$VERIFY" -genkey "$W/priv" "$W/pub"
debugfs -w "$DISK" >/dev/null 2>&1 <<EOF
write $W/pub /etc/audit/verifier.pub
sif /etc/audit/verifier.pub uid 0
sif /etc/audit/verifier.pub gid 0
write $W/priv /root/audit.key
sif /root/audit.key uid 0
sif /root/audit.key gid 0
sif /root/audit.key mode 0100600
write $VERIFY /bin/auditverify
sif /bin/auditverify uid 0
sif /bin/auditverify gid 0
sif /bin/auditverify mode 0100755
EOF
debugfs -R "stat /bin/auditverify" "$DISK" 2>/dev/null | grep -q "Size: " || { echo "AUDIT STORE FAIL: debugfs did not write the test files"; exit 1; }

QEMU_EXTRA="$DRIVE" tests/smoke/smoke.sh "$IMG" tests/smoke/expect/audit-1.txt 240 tests/smoke/keys/audit-1.keys
e2fsck -fn "$DISK" >/dev/null || { echo "AUDIT DISK FAIL: e2fsck rejects $DISK after the first boot"; exit 1; }

mkdir -p "$W/log"
debugfs -R "rdump /var/log/audit $W/log" "$DISK" >/dev/null 2>&1
files=$(ls "$W/log/audit")
n=$(echo "$files" | wc -l)
[ "$n" -ge 3 ] || { echo "AUDIT ROTATE FAIL: $n files in /var/log/audit, want 3 or more"; exit 1; }
echo "AUDIT ROTATE PASS ($n files: $(echo $files))"
debugfs -R "stat /var/log/audit/audit.log" "$DISK" 2>/dev/null | grep -q "Flags: 0x20" \
	|| { echo "AUDIT FLAG FAIL: audit.log is not append-only on the disk"; exit 1; }
out=$(cd "$W/log/audit" && "$VERIFY" -key "$W/priv" audit.log*) || { echo "AUDIT VERIFY FAIL: $out"; exit 1; }
echo "AUDIT VERIFY PASS (host: $out)"
cat "$W"/log/audit/audit.log* > "$W/all.txt"
for want in '"op":"attr"' '"flags_before":"0x20"' '"key":["run"]' '"cmd":"0x4321fedc"' '"op":"log-start"'; do
	grep -qF "$want" "$W/all.txt" || { echo "AUDIT RECORDS FAIL: no $want in the log"; exit 1; }
done
echo "AUDIT RECORDS PASS (the flag change, the execve rule's key, the power-off, log-starts)"
python3 tests/smoke/audit-tamper.py "$VERIFY" "$W/priv" "$W/log/audit"

# The host fills all but 2 MiB of the root first (/prefill), so the
# second boot's dd writes only the rest over IDE before ENOSPC: filling
# 64 MiB from inside took past the timeout under the parallel suite.
# Not zeros: debugfs writes a block of zeros as a hole (no space used).
bs=$(dumpe2fs -h "$DISK" 2>/dev/null | sed -n 's/^Block size: *//p')
free=$(dumpe2fs -h "$DISK" 2>/dev/null | sed -n 's/^Free blocks: *//p')
fill=$(( free * bs - 2048 * 1024 ))
[ "$fill" -gt 0 ] && head -c "$fill" /dev/zero | tr "\0" x > "$W/prefill" && debugfs -w -R "write $W/prefill /prefill" "$DISK" >/dev/null 2>&1
rm -f "$W/prefill"

QEMU_EXTRA="$DRIVE" tests/smoke/smoke.sh "$IMG" tests/smoke/expect/audit-2.txt 300 tests/smoke/keys/audit-2.keys
e2fsck -fn "$DISK" >/dev/null || { echo "AUDIT DISK FAIL: e2fsck rejects $DISK after the halt"; exit 1; }
echo "AUDIT HALT PASS (a full root under audit=halt turned the machine off with the reason; e2fsck clean)"
rm -rf "$W/log" && mkdir -p "$W/log"
debugfs -R "rdump /var/log/audit $W/log" "$DISK" >/dev/null 2>&1
out=$(cd "$W/log/audit" && "$VERIFY" -key "$W/priv" audit.log*) || { echo "AUDIT VERIFY FAIL after the halt: $out"; exit 1; }
echo "AUDIT VERIFY PASS (after the halt: $out)"
