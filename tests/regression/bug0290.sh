#!/usr/bin/env bash
# bug0290.sh - newest_kernel.sh against a boot folder with a part that this
# user may not read (BUG-0290), and against none at all. As root nothing is
# unreadable, so there only the answers are checked.
set -euo pipefail
here="$(dirname "$0")"
d="$(mktemp -d)"
trap 'chmod 755 "$d/efi"; rm -rf "$d"' EXIT
mkdir "$d/efi"
touch "$d/vmlinuz-6.9" "$d/vmlinuz-6.12"
chmod 0 "$d/efi"
got="$("$here/newest_kernel.sh" "$d")"
[ "$got" = "$d/vmlinuz-6.12" ] || { echo "BUG-0290 FAIL: got '$got'"; exit 1; }
got="$("$here/newest_kernel.sh" "$d/none")"
[ -z "$got" ] || { echo "BUG-0290 FAIL: a kernel from nowhere: '$got'"; exit 1; }
echo "BUG-0290 PASS (a boot folder with a closed part gives its newest kernel)"
