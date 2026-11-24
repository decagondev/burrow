#!/usr/bin/env bash
# npm-packages.sh - the npm packages W31-S05 installs on Burrow, fetched once
# from registry.npmjs.org by exact version (approved 2026-11-22) into
# ~/.cache/burrow-node/npm and checked against the sha512 pinned here (the
# registry's own dist.integrity, recorded 2026-11-24). semver (a command
# for npx), debug (one dependency) and chalk (two levels of them): nine
# tarballs, the whole tree. tests/smoke/npm-registry.py serves them to
# Burrow, so no smoke needs the internet. Never fetches anything else, and
# never keeps a tarball whose hash differs.
#
# Usage: scripts/npm-packages.sh   (make npm-packages)
set -euo pipefail
DIR="${NPM_CACHE:-$HOME/.cache/burrow-node/npm}"
mkdir -p "$DIR"
while read -r name version integrity; do
  [ -n "$name" ] || continue
  tgz="$DIR/$name-$version.tgz"
  if [ ! -f "$tgz" ]; then
    curl -fsSL -o "$tgz.part" "https://registry.npmjs.org/$name/-/$name-$version.tgz"
    mv "$tgz.part" "$tgz"
  fi
  got="sha512-$(openssl dgst -sha512 -binary "$tgz" | base64 -w0)"
  if [ "$got" != "$integrity" ]; then
    rm -f "$tgz"
    echo "npm-packages: $name-$version.tgz does not match its pinned sha512" >&2
    exit 1
  fi
  echo "npm-packages: $name $version ok"
done <<'PINS'
semver 7.6.3 sha512-oVekP1cKtI+CTDvHWYFUcMtsK/00wmAEfyqKfNdARm8u1wNVhSgaX7A8d4UuIlUI5e84iEwOhs7ZPYRmzU9U6A==
debug 4.3.7 sha512-Er2nc/H7RrMXZBFCEim6TCmMk02Z8vLC2Rbi1KEBggpo0fS6l0S1nnapwmIi3yW/+GOJap1Krg4w0Hg80oCqgQ==
ms 2.1.3 sha512-6FlzubTLZG3J2a/NVCAleEhjzq5oxgHyaCU9yYXvcLsvoVaHJq/s5xXI6/XXP6tz7R9xAOtHnSO/tXtF3WRTlA==
chalk 4.1.2 sha512-oKnbhFyRIXpUuez8iBMmyEa4nbj4IOQyuhc/wy9kY7/WVPcwIO9VA668Pu8RkO7+0G76SLROeyw9CpQ061i4mA==
ansi-styles 4.3.0 sha512-zbB9rCJAT1rbjiVDb2hqKFHNYLxgtk8NURxZ3IZwD3F6NtxbXZQCnnSi1Lkx+IDohdPlFp222wVALIheZJQSEg==
supports-color 7.2.0 sha512-qpCAvRl9stuOHveKsn7HncJRvv501qIacKzQlO/+Lwxc9+0q2wLyv4Dfvt80/DPn2pqOBsJdDiogXGR9+OvwRw==
color-convert 2.0.1 sha512-RRECPsj7iu/xb5oKYcsFHSppFNnsj/52OVTRKb4zP5onXwVF3zVmmToNcOfGC+CRDpfK/U584fMg38ZHCaElKQ==
color-name 1.1.4 sha512-dOy+3AuW3a2wNbZHIuMZpTcgjGuLU/uBL/ubcZF9OXbDo8ff4O8yVp5Bf0efS8uEoYo5q4Fx7dY9OgQGXgAsQA==
has-flag 4.0.0 sha512-EykJT/Q1KjTWctppgIAgfSO0tKVuZUjhgMr17kqTumMl6Afv3EISleU7qZUzoXDFTAHTDC4NOoG/ZxU3EvlMPQ==
PINS
