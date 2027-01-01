#!/usr/bin/env bash
# realhw.sh - lends a PCI device of this PC to one QEMU and takes it back
# (W61-S02, E72.F03): Burrow's drivers for devices QEMU does not have are
# tested on the real ones with nobody there.
#
# Usage: scripts/realhw.sh sound|gpu|sound+gpu <command...>
#        scripts/realhw.sh status
#
# For Linux with VT-d or AMD-Vi on (intel_iommu=on iommu=pt), run by an
# ordinary user who may sudo, outside any container. The command runs with
# REALHW=<address> set (with both, REALHW_SOUND and REALHW_GPU, W61-S11) and
# /dev/vfio/<group> its own; whatever happens to it,
# the device goes back to the driver it had. Lends only what is named: the
# other functions in its group lose their Linux drivers for that time and
# are never given to the guest. Refuses when the device is the PC's own
# screen or is open in a program, or when another QEMU runs: a driver under
# test can take the PC down with it. Docs: docs/05-testing/REAL_HARDWARE_BENCH.md.
set -euo pipefail
SYS=/sys/bus/pci/devices

say() { echo "realhw: $*"; }
die() { echo "realhw: $*" >&2; exit 1; }
put() { echo "$1" | sudo -n tee "$2" > /dev/null; }
driver() { [ -e "$SYS/$1/driver" ] && basename "$(readlink "$SYS/$1/driver")" || true; }
group() { [ -e "$SYS/$1/iommu_group" ] && basename "$(readlink "$SYS/$1/iommu_group")" || true; }

# find CLASS: Intel's built-in function of that PCI class
find_dev() {
  for d in "$SYS"/0000:00:*; do
    if [[ "$(cat "$d/class")" == $1* ]] && [ "$(cat "$d/vendor")" = 0x8086 ]; then basename "$d"; return; fi
  done
}
address() {
  case "$1" in
    sound) find_dev 0x0403 ;;
    gpu) find_dev 0x03 ;;
    *) die "sound or gpu, not $1" ;;
  esac
}

# has_screen ADDRESS: a monitor or panel is connected to this graphics chip
has_screen() { grep -qs '^connected' "$SYS/$1"/drm/card*/card*/status; }

# holders ADDRESS: the programs that have this graphics chip open
holders() {
  local n f
  for n in "$SYS/$1"/drm/card* "$SYS/$1"/drm/renderD*; do
    f=/dev/dri/$(basename "$n"); [ -c "$f" ] || continue
    sudo -n fuser "$f" 2> /dev/null | tr -s ' ' '\n' | grep . || true
  done | sort -u | while read -r n; do echo -n " $(cat "/proc/$n/comm" 2> /dev/null)($n)"; done
}

declare -A HAD=()
lend() { # ADDRESS
  local dev=$1 f n g; g=$(group "$dev")
  for f in "$SYS/$dev/iommu_group/devices"/*; do
    n=$(basename "$f"); HAD[$n]=$(driver "$n")
    [ "$(cat "$f/class")" = 0x060400 ] && continue # a bridge keeps its driver
    [ -z "${HAD[$n]}" ] || put "$n" "$SYS/$n/driver/unbind"
  done
  sudo -n modprobe vfio-pci
  put vfio-pci "$SYS/$dev/driver_override"
  put "$dev" /sys/bus/pci/drivers_probe
  [ "$(driver "$dev")" = vfio-pci ] || die "vfio-pci did not take $dev"
  for _ in $(seq 50); do [ -e "/dev/vfio/$g" ] && break; sleep 0.1; done
  sudo -n chown "$(id -u)" "/dev/vfio/$g"
  sudo -n prlimit --pid $$ --memlock=unlimited:unlimited # the guest's memory is pinned
}

give_back() { # STATUS
  local dev status=$1 n bad=0
  set +e
  trap '' INT TERM
  for dev in "${DEVS[@]}"; do
    [ "$(driver "$dev")" = vfio-pci ] && put "$dev" "$SYS/$dev/driver/unbind"
    put "" "$SYS/$dev/driver_override"
  done
  for n in "${!HAD[@]}"; do
    [ -z "${HAD[$n]}" ] || [ -n "$(driver "$n")" ] || put "$n" "/sys/bus/pci/drivers/${HAD[$n]}/bind"
    [ "$(driver "$n")" = "${HAD[$n]}" ] || { say "$n has the driver '$(driver "$n")', had '${HAD[$n]}'"; bad=1; }
  done
  [ $bad = 0 ] && say "${DEVS[*]} back with Linux" || status=1
  exit "$status"
}

WHAT=${1:-}; [ -n "$WHAT" ] || { sed -n '6,7p' "$0"; exit 2; }
if [ "$WHAT" = status ]; then
  for w in sound gpu; do
    d=$(address $w); [ -n "$d" ] && say "$w: $d, group $(group "$d"), driver $(driver "$d")"
  done
  exit 0
fi
shift; [ $# -gt 0 ] || die "no command"
declare -a DEVS=() NAMES=()
for w in ${WHAT//+/ }; do
  DEV=$(address "$w"); [ -n "$DEV" ] || die "no Intel $w device here"
  [ -n "$(group "$DEV")" ] || die "$DEV has no IOMMU group: boot Linux with intel_iommu=on iommu=pt"
  DEVS+=("$DEV"); NAMES+=("REALHW_${w^^}=$DEV")
done
exec 9> "/tmp/realhw-$(id -u).lock"; flock -n 9 || die "already lending"
pgrep -x 'qemu-system-x86' > /dev/null && die "another QEMU runs"
GPU=$(address gpu)
if [[ " ${DEVS[*]} " == *" $GPU "* ]]; then
  has_screen "$GPU" && die "$GPU drives this PC's screen"
  H=$(holders "$GPU"); [ -z "$H" ] || die "$GPU is in use by$H: close them first"
fi
trap 'give_back $?' EXIT
for DEV in "${DEVS[@]}"; do lend "$DEV"; say "$DEV lent (group $(group "$DEV"))"; done
env REALHW="${DEVS[0]}" "${NAMES[@]}" "$@" 9>&-
