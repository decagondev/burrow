#!/usr/bin/env bash
# newest_kernel.sh - prints the newest vmlinuz-* of a boot folder, for the
# interop checks that try Linux's own driver in a VM. Prints nothing when
# there is none, and never fails: on GitHub's machines part of /boot is
# root's alone, and find's complaint ended the caller silently (BUG-0290).
#
# Usage: tests/regression/newest_kernel.sh [boot-dir]
find "${1:-/boot}" -name 'vmlinuz-*' 2>/dev/null | sort -V | tail -n 1
exit 0
