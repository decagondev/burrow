#!/usr/bin/env bash
# smoke.sh - boot an image headless and assert ordered serial markers.
#
# Usage: tests/smoke/smoke.sh <disk.img> <expect-file> [timeout-seconds] [keys-file]
#
# With a keys file, QEMU gets a monitor socket and tests/smoke/sendkeys.py
# types the file's steps into the guest's PS/2 keyboard while it runs.
# QEMU_EXTRA adds QEMU arguments (make go-smoke attaches build/data.img);
# MACHINE picks QEMU's machine (pc; q35 for make q35-smoke, W27-S01);
# BOOT_IF=usb puts <disk.img> on a USB stick (usb-storage behind an xHCI
# controller of its own, the firmware's boot device) instead of IDE (W27-S05);
# BOOT_IF=usbhub puts that stick on port 1 of a USB hub on that controller,
# whose other ports QEMU_EXTRA may fill (bus bootxhci.0, port 1.N; W28-S05;
# no bootindex there: OVMF cannot match QEMU's boot path through a hub and
# would keep only its shell, while its own entry for the removable stick
# boots it);
# MEM is the guest's RAM (default 128M; the Go images use 512M, W14-S01).
# QEMU_DISPLAY is QEMU's display (none; egl-headless gives a virtio-vga-gl the
# host's OpenGL, W61-S04); SMOKE_VNC is a socket for QEMU's VNC server, which
# sendkeys.py then takes its screendumps from.
# SMP is the guest's CPU count (W20-S07; the Makefile exports 4 since S08,
# unset here means one), on multi-threaded TCG.
# A guest reset ends the run (-no-reboot: a crash that resets must not loop
# until the timeout) unless ALLOW_REBOOT=1, for make reboot-smoke (W28-S04),
# where QEMU boots the same disk again.
#
# PASS requires ALL of:
#   1. every non-comment line of <expect-file> appears in the serial log,
#      IN ORDER (a stage printing out of order is a bug too);
#   2. QEMU exits with status 33 = isa-debug-exit code 0x10 (success), or
#      with POWEROFF=acpi (W26-S04) there is no debug-exit device and QEMU
#      must exit 0 by itself: the guest turned the machine off through ACPI;
#   3. no line containing "PANIC" or "FAIL", and no process whose memory was
#      not given back ("free memory: ...", BUG-0282);
#   4. if <expect-file> with .screen for .txt exists, its pixel checks pass.
# The full serial log is kept in build/smoke-<name>.log for the bug tracker
# (<name> is the expect file's, or SMOKE_NAME's when one expect file serves
# two boots: W26-S05's UEFI runs of the BIOS smokes).
set -euo pipefail

IMG="$1"; EXPECT="$2"; TIMEOUT="${3:-20}"; KEYS="${4:-}"
QEMU="${QEMU:-qemu-system-x86_64}"
NAME="${SMOKE_NAME:-$(basename "$EXPECT" .txt)}"
LOG="${SMOKE_OUT:-$(dirname "$IMG")}/smoke-${NAME}.log"

# E32.F01: under tests/parallel.py (SMOKE_OUT, a folder of the job's own) a
# disk outside that folder is shared with boots running beside this one, so
# it is attached snapshot=on: the guest's writes go to a temporary overlay and
# the file is never opened for writing (QEMU's lock would refuse a second
# writer). Disks the job writes and checks are its own copies in SMOKE_OUT.
OUT_ABS=""; [ -n "${SMOKE_OUT:-}" ] && { mkdir -p "$SMOKE_OUT"; OUT_ABS="$(realpath "$SMOKE_OUT")"; }
shared() {   # prints ,snapshot=on for a shared file
  [ -n "$OUT_ABS" ] || return 0
  case "$(realpath -m "$1")" in "$OUT_ABS"/*) ;; *) printf ',snapshot=on' ;; esac
}
EXTRA=()
[ -n "${SMOKE_VNC:-}" ] && EXTRA=(-vnc "unix:$SMOKE_VNC")
prev=""
for word in ${QEMU_EXTRA:-}; do
  if [ "$prev" = -drive ] && [[ "$word" =~ (^|,)file=([^,]+) ]] && [[ "$word" != *readonly=on* ]]; then
    word="$word$(shared "${BASH_REMATCH[2]}")"
  fi
  EXTRA+=("$word"); prev="$word"
done

MONITOR=()
rm -f "$LOG"
if [ -n "$KEYS" ]; then
  # a keys file sendkeys refuses would leave QEMU waiting out its timeout
  # (W31-S05: 30 minutes at a login), so it is refused before the boot
  python3 "$(dirname "$0")/keyslint.py" "$KEYS" || { echo "SMOKE FAIL [$NAME]: $KEYS refused by keyslint.py"; exit 1; }
  MON="$(mktemp -u "${TMPDIR:-/tmp}/burrow-qemu-${NAME}.XXXXXX")"   # not on DrvFs: no sockets there
  QMP="$MON.qmp"   # QMP too, for absolute pointer events (W22-S05)
  trap 'rm -f "$MON" "$QMP"' EXIT
  MONITOR=(-monitor "unix:$MON,server,nowait" -qmp "unix:$QMP,server,nowait")
  # QEMU's usb-kbd holds 16 events: type slower with shorter holds there
  # (sendkeys.py; W32-S05's suite lost 8 keys of a line on a loaded host)
  case " ${QEMU_EXTRA:-} " in *usb-kbd*)
    export SENDKEYS_KEY_DELAY_S="${SENDKEYS_KEY_DELAY_S:-0.1}" SENDKEYS_HOLD_MS="${SENDKEYS_HOLD_MS:-50}" ;;
  esac
  # sendkeys gives up a little before QEMU is killed, so the kernel's dump
  # (SysRq, W20-S01) of a hang still reaches the log
  python3 "$(dirname "$0")/sendkeys.py" "$MON" "$LOG" "$KEYS" "$((TIMEOUT > 12 ? TIMEOUT - 6 : TIMEOUT))" "$QMP" &
  SENDKEYS=$!
fi

# W26: with OVMF_CODE and OVMF_VARS set, UEFI firmware (OVMF) boots the image
# instead of SeaBIOS; each boot gets a fresh copy of the variable store.
FIRMWARE=()
if [ -n "${OVMF_CODE:-}" ]; then
  cp "$OVMF_VARS" "$LOG.vars"
  FIRMWARE=(-drive "if=pflash,format=raw,unit=0,readonly=on,file=$OVMF_CODE"
            -drive "if=pflash,format=raw,unit=1,file=$LOG.vars")
fi

# POWEROFF=acpi: no debug-exit device, so success is ACPI S5 turning QEMU off.
DEBUG_EXIT=(-device isa-debug-exit,iobase=0xf4,iosize=0x04); WANT_STATUS=33
if [ "${POWEROFF:-}" = acpi ]; then DEBUG_EXIT=(); WANT_STATUS=0; fi

SNAP="$(shared "$IMG")"
BOOT=(-drive "file=$IMG,format=raw,if=ide,index=0,media=disk$SNAP")
if [ "${BOOT_IF:-ide}" = usb ]; then
  BOOT=(-device qemu-xhci,id=bootxhci -drive "file=$IMG,format=raw,if=none,id=bootstick$SNAP"
        -device usb-storage,bus=bootxhci.0,drive=bootstick,bootindex=0)
elif [ "${BOOT_IF:-ide}" = usbhub ]; then
  BOOT=(-device qemu-xhci,id=bootxhci -device usb-hub,bus=bootxhci.0,port=1 -drive "file=$IMG,format=raw,if=none,id=bootstick$SNAP"
        -device usb-storage,bus=bootxhci.0,port=1.1,drive=bootstick)   # no bootindex: OVMF matches no hub path
fi

# ACCEL=kvm boots under KVM with the host's CPU (the Makefile exports it;
# tcg, the default, is the reference)
if [ "${ACCEL:-tcg}" = kvm ]; then ACCEL_ARGS=(-accel kvm); CPU_DEFAULT=host
else ACCEL_ARGS=(-accel tcg,thread=multi); CPU_DEFAULT=Broadwell-noTSX-IBRS; fi
NO_REBOOT=(-no-reboot)
[ "${ALLOW_REBOOT:-0}" = 1 ] && NO_REBOOT=()
set +e
timeout "$TIMEOUT" "$QEMU" -machine "${MACHINE:-pc}" -cpu "${QEMU_CPU:-$CPU_DEFAULT}" -m "${MEM:-128M}" -smp "${SMP:-1}" "${ACCEL_ARGS[@]}" \
  "${FIRMWARE[@]}" "${BOOT[@]}" \
  "${DEBUG_EXIT[@]}" \
  "${MONITOR[@]}" "${EXTRA[@]}" -serial "file:$LOG" -display "${QEMU_DISPLAY:-none}" "${NO_REBOOT[@]}"
STATUS=$?
# QEMU is gone, so nothing sendkeys still waits for can come (W29-S03: a
# panic left it polling the log until its own deadline, hours for a long run)
[ -n "$KEYS" ] && { kill "$SENDKEYS" 2>/dev/null; wait; }
set -e

fail() { echo "SMOKE FAIL [$NAME]: $*"; echo "---- serial log ($LOG) ----"; cat "$LOG"; exit 1; }

[ "$STATUS" -eq 124 ] && fail "timed out after ${TIMEOUT}s"
# W32-S03: a character the console erased (backspace, space, backspace: what
# sendkeys's Ctrl-U leaves when it types a line again) is gone, as on screen
tr -d '\r' < "$LOG" | LC_ALL=C perl -pe '1 while s/[^\x08\n]\x08 \x08//' > "$LOG.clean"

if grep -aqE 'PANIC|FAIL' "$LOG.clean"; then fail "panic/fail line found"; fi
if grep -aqE '\[proc\] ERROR: .*free memory: ' "$LOG.clean"; then fail "a process's memory was lost (BUG-0282)"; fi

line_no=0
while IFS= read -r want || [ -n "$want" ]; do
  [[ -z "$want" || "$want" == \#* ]] && continue
  # W57-S07: ROOT_FS=ext4 makes the root and the homes ext4
  for label in BURROWROOT BURROWHOME; do
    want="${want/ext2 volume \"$label\"/${ROOT_FS:-ext2} volume \"$label\"}"
  done
  found=$(tail -n +"$((line_no + 1))" "$LOG.clean" | grep -anF -m1 -- "$want" | cut -d: -f1 || true)
  [ -z "$found" ] && fail "missing (or out of order): '$want'"
  line_no=$((line_no + found))
done < "$EXPECT"

[ "$STATUS" -eq "$WANT_STATUS" ] || fail "QEMU exit status $STATUS, want $WANT_STATUS (33: debug-exit 0x10; 0: ACPI power-off)"
# Screen checks: pixels of the keys file's screendumps (tests/smoke/checkscreen.py).
SCREEN="${EXPECT%.txt}.screen"
if [ -f "$SCREEN" ]; then
  python3 "$(dirname "$0")/checkscreen.py" "$SCREEN" || fail "screen does not match $SCREEN"
fi
echo "SMOKE PASS [$NAME] ($(grep -c . "$LOG.clean") log lines)"
