#!/usr/bin/env bash
# dotnet.sh - the DOTNETDATA disk's tree (W48-S01): W44-S02's pinned .NET
# 10 SDK for linux-musl-x64 (make runtimes), whole, at the tree's top, so
# the disk mounted at /opt/dotnet (kernel/cmd/kernel/disks.go) is
# DOTNET_ROOT and /opt/dotnet/dotnet the muxer; beside it lib/ with what
# the runtime loads by dlopen and Burrow's roots lack: make runtimes'
# shared OpenSSL 3 (libssl.so.3, libcrypto.so.3, and its legacy provider in
# lib/ossl-modules, W48-S03), the GTK stage's ICU 79
# (libicuuc, libicui18n, libicudata; .NET's cultures, not invariant mode)
# and W30's musl libstdc++ and libgcc_s, which CoreCLR and ICU are linked
# against. The ext2 root's /etc/ld-musl-x86_64.path names /opt/dotnet/lib
# (scripts/mkroot.py), and dotnet.env the disk's variables. Burrow has no
# /usr/share/zoneinfo: IANA's tzdata 2026f (pinned, in $DOTNET_CACHE/dl)
# compiled by the host's zic into share/zoneinfo, which TZDIR names. Never
# writes outside <out> and $DOTNET_CACHE/dl; the SDK is copied, not
# changed in place.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S01).
#
# Usage: scripts/dotnet.sh <runtimes-root> <gtk-lib> <gcc-root> <out>
set -euo pipefail
R="${1:?usage: dotnet.sh <runtimes-root> <gtk-lib> <gcc-root> <out>}"
GTKLIB="${2:?usage}" GCC_ROOT="${3:?usage}" OUT="${4:?usage}"
[ -x "$R/dotnet/dotnet" ] && [ -f "$R/lib/ossl-modules/legacy.so" ] || { echo "dotnet: no $R/dotnet (make runtimes)"; exit 1; }
[ -f "$GTKLIB/libicuuc.so.79" ] || { echo "dotnet: no ICU in $GTKLIB (make gtk)"; exit 1; }
[ -f "$GCC_ROOT/lib64/libstdc++.so.6" ] || { echo "dotnet: no musl libstdc++ in $GCC_ROOT (make gcc)"; exit 1; }
rm -rf "$OUT" && mkdir -p "$OUT"
cp -a "$R/dotnet/." "$OUT/"
mkdir -p "$OUT/lib"
cp -a "$R/lib/libssl.so.3" "$R/lib/libcrypto.so.3" "$R/lib/ossl-modules" "$OUT/lib/"
for l in icuuc icui18n icudata; do
  cp -a "$GTKLIB/lib$l.so.79" "$GTKLIB/lib$l.so.79.1" "$OUT/lib/"
done
cp -L "$GCC_ROOT/lib64/libstdc++.so.6" "$GCC_ROOT/lib64/libgcc_s.so.1" "$OUT/lib/"
TZ_TAR=tzdata2026f.tar.gz
TZ_SHA512=26189803c8b3e903dcc467404e2feefb7d190cb1870249a23577ce31e9dcbf187e4704e0b45c8d1366d1c501bb5b53a2e80f8e2828b2163be15e532f6acab52d
DL="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}/dl"
mkdir -p "$DL"
if [ ! -f "$DL/$TZ_TAR" ]; then
  curl -fsSL -o "$DL/$TZ_TAR.part" "https://data.iana.org/time-zones/releases/$TZ_TAR"
  mv "$DL/$TZ_TAR.part" "$DL/$TZ_TAR"
fi
echo "$TZ_SHA512  $DL/$TZ_TAR" | sha512sum -c --quiet - || { echo "dotnet: $TZ_TAR does not match the pinned hash"; exit 1; }
tz="$(mktemp -d /tmp/burrow-tzdata.XXXXXX)"
tar -C "$tz" -xzf "$DL/$TZ_TAR"
ZIC="$(command -v zic || echo /usr/sbin/zic)"
(cd "$tz" && "$ZIC" -b fat -d "$OUT/share/zoneinfo" africa antarctica asia australasia europe \
  northamerica southamerica etcetera backward factory)
rm -rf "$tz"
# W48-S07: PowerShell 7.6, self-contained for linux-musl-x64 (it carries
# its own runtime, built on a newer SDK patch than ours), unpacked into
# powershell/ with pwsh linked at the top, which /etc/profile's PATH holds.
PWSH_VER=7.6.11
PWSH_TAR=powershell-$PWSH_VER-linux-musl-x64.tar.gz
PWSH_SHA256=7327250d33634acefd802b007a2e05f70b9cde1aace7ffa1d812b31d47dac735
if [ ! -f "$DL/$PWSH_TAR" ]; then
  curl -fsSL -o "$DL/$PWSH_TAR.part" "https://github.com/PowerShell/PowerShell/releases/download/v$PWSH_VER/$PWSH_TAR"
  mv "$DL/$PWSH_TAR.part" "$DL/$PWSH_TAR"
fi
echo "$PWSH_SHA256  $DL/$PWSH_TAR" | sha256sum -c --quiet - || { echo "dotnet: $PWSH_TAR does not match the pinned hash"; exit 1; }
mkdir -p "$OUT/powershell"
tar -C "$OUT/powershell" -xzf "$DL/$PWSH_TAR"
chmod 755 "$OUT/powershell/pwsh"
ln -sfn powershell/pwsh "$OUT/pwsh"
cat > "$OUT/dotnet.env" <<'EOF'
# dotnet.env - the DOTNETDATA disk's environment (W48-S01), one KEY=VALUE
# per line; the kernel adds it to every program the console runs when the
# disk mounts at /opt/dotnet (kernel/cmd/kernel/disks.go), and /etc/profile
# reads it at login. No PATH (as net.env): /etc/profile adds /opt/dotnet.
# No telemetry, no first-run banner, no development certificate: nothing
# reaches beyond Burrow unasked. No first-run workload check: it writes
# into the root-owned /opt/dotnet/metadata, which a user may not (W48-S02),
# and says "An issue was encountered verifying workloads". OpenSSL's legacy
# provider (DES, RC2, old PFX files) is in lib/ossl-modules (W48-S03).
# PowerShell (W48-S07) sends no telemetry and checks for no updates.
DOTNET_ROOT=/opt/dotnet
DOTNET_CLI_TELEMETRY_OPTOUT=1
DOTNET_NOLOGO=1
DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1
DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE=1
DOTNET_SKIP_WORKLOAD_INTEGRITY_CHECK=1
DOTNET_GENERATE_ASPNET_CERTIFICATE=false
TZDIR=/opt/dotnet/share/zoneinfo
POWERSHELL_TELEMETRY_OPTOUT=1
POWERSHELL_UPDATECHECK=Off
OPENSSL_MODULES=/opt/dotnet/lib/ossl-modules
EOF
# The muxer is make's target: newer than its inputs, or the disk is not
# made again (cp -a keeps the release's dates).
touch "$OUT/dotnet"
du -sh "$OUT"
