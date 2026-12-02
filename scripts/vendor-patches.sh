#!/bin/sh
# vendor-patches.sh - apply Burrow's changes to the kernel's vendored modules
# (kernel/vendor-patches/*.patch) again after `go mod vendor`, which writes
# the modules as published. Each patch says in its files' comments what it
# changes and why ("Burrow (W41-S07, kernel/vendor-patches)"); one already
# applied is left alone. Never touches anything but kernel/vendor.
# Docs: kernel/vendor-patches/README.md, docs/04-plan/waves/WAVE-41-oci-podman.md (S07).
set -eu
cd "$(dirname "$0")/.."
for p in kernel/vendor-patches/*.patch; do
	if git apply --reverse --check "$p" 2>/dev/null; then
		echo "vendor-patches: $p is applied"
	else
		git apply "$p"
		echo "vendor-patches: applied $p"
	fi
done
