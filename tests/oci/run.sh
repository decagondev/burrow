#!/bin/sh
# run.sh - the runtime spec's validation programs on Burrow (W41-S05, make
# oci-smoke): each <name>.t from scripts/oci-tests.sh run as root against
# RUNTIME (burrow-oci by default) from the directory holding runtimetest
# and the rootfs tarball, its TAP lines printed with "oci: <name>: " in
# front (the diagnostics too) and its exit status after, for
# tests/oci/compare.py. A program
# that outlives its time is killed and named. Never stops at a failure.
# Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).
#
# Usage: tests/oci/run.sh <dir> [name...]
D="$1"; shift
export RUNTIME="${RUNTIME:-burrow-oci}"
cd "$D" || exit 1
names="$*"
[ -n "$names" ] || names=$(ls *.t | sed 's/\.t$//')
for n in $names; do
	timeout 120 "./$n.t" > /tmp/oci-$n.out 2>&1
	rc=$?
	sed "s/^/oci: $n: /" /tmp/oci-$n.out # every line: the TAP diagnostics say why a case failed
	echo "oci: $n: exit $rc"
	rm -f /tmp/oci-$n.out
done
echo "oci: all done"
