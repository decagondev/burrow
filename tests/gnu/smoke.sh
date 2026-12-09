#!/bin/bash
# smoke.sh - W46-S03: gnu-smoke's run on Burrow, so the keys type a short
# line (a long typed line loses keys under load): tests/gnu/list.sh in
# burrow's home on the ext2 root, its lines to the console, then its status.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S03).
bash /mnt/list.sh ~/gnu 2>&1 | cat
echo "gnu-smoke: exit ${PIPESTATUS[0]}"
