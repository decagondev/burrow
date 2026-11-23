#!/usr/bin/env bash
# run_all.sh - regression tests: deliberately broken inputs MUST fail loudly.
#
# Each case = (name, how to break a copy of the image, expected serial text,
# expected QEMU exit status). Every bug in docs/living/BUGS_AND_MITIGATIONS.md
# that CAN be reproduced from an image gets a case here, named after its ID.
set -euo pipefail
IMG="${1:-build/disk.img}"
QEMU="${QEMU:-qemu-system-x86_64}"
# ACCEL=kvm boots the cases under KVM with the host's CPU (QEMU's default
# accelerator, single-threaded TCG, otherwise)
if [ "${ACCEL:-tcg}" = kvm ]; then ACCEL_ARGS=(-accel kvm); CPU_DEFAULT=host
else ACCEL_ARGS=(); CPU_DEFAULT=Broadwell-noTSX-IBRS; fi
WORK="${SMOKE_OUT:-$(dirname "$IMG")}/regression"   # E32.F01: a job's own folder under tests/parallel.py
mkdir -p "$WORK"
pass=0; failn=0

boot() { # boot <img> <log> -> sets STATUS; REG_UEFI=1 boots OVMF instead of SeaBIOS (W26)
  local fw=()
  if [ -n "${REG_UEFI:-}" ]; then
    cp "$OVMF_VARS" "$2.vars"
    fw=(-drive "if=pflash,format=raw,unit=0,readonly=on,file=$OVMF_CODE" -drive "if=pflash,format=raw,unit=1,file=$2.vars")
  fi
  set +e
  timeout "${REG_TIMEOUT:-20}" "$QEMU" -machine pc -cpu "${QEMU_CPU:-$CPU_DEFAULT}" -m "${REG_MEM:-128M}" ${REG_SMP:+-smp $REG_SMP} ${ACCEL_ARGS[@]+"${ACCEL_ARGS[@]}"} \
    "${fw[@]}" -drive "file=$1,format=raw,if=ide,index=0,media=disk" \
    -device isa-debug-exit,iobase=0xf4,iosize=0x04 \
    -serial "file:$2" -display none -no-reboot
  STATUS=$?
  set -e
}

flip_byte() { # flip_byte <file> <offset>
  python3 - "$1" "$2" <<'PY'
import sys
p, off = sys.argv[1], int(sys.argv[2], 0)
b = bytearray(open(p, 'rb').read()); b[off] ^= 0xFF; open(p, 'wb').write(b)
PY
}

case_run() { # case_run <name> <expected-text> <expected-status> <mutator...>
  local name="$1" want="$2" want_status="$3"; shift 3
  local img="$WORK/$name.img" log="$WORK/$name.log"
  cp "$IMG" "$img"
  if ! "$@" "$img"; then
    echo "  FAIL  $name (mutator $1 failed)"; failn=$((failn+1)); return
  fi
  boot "$img" "$log"
  if grep -qF -- "$want" "$log" && { [ "$want_status" = any ] || [ "$STATUS" -eq "$want_status" ]; }; then
    echo "  ok    $name"; pass=$((pass+1))
  else
    echo "  FAIL  $name (status=$STATUS, wanted '$want' / $want_status)"; tail -5 "$log"; failn=$((failn+1))
  fi
}

lba_of() { # lba_of <img> <manifest-name> -> first sector of that payload
  python3 - "$1" "$2" <<'PY'
import struct, sys
b = open(sys.argv[1], 'rb').read(1024)[512:]
count = struct.unpack_from('<H', b, 10)[0]
for i in range(count):
    off = 16 + 40 * i
    if b[off:off + 16].rstrip(bytes(1)).decode() == sys.argv[2]:
        print(struct.unpack_from('<I', b, off + 16)[0]); break
else:
    sys.exit('no manifest entry ' + sys.argv[2])
PY
}

# --- cases -------------------------------------------------------------------
# Loader bytes live at LBA 34. Flip one byte in the middle of its code.
corrupt_loader()   { flip_byte "$1" $((34*512 + 3000)); }
# Manifest magic at LBA 1 offset 0: stage2 must refuse with code F.
corrupt_manifest() { flip_byte "$1" $((1*512)); }
# stage2 magic 'S2' at LBA 2 offset 2: stage1 must refuse with code M.
corrupt_stage2()   { flip_byte "$1" $((2*512 + 2)); }
# One byte inside the nucleus text: the loader must refuse it before loading.
corrupt_nucleus()  { local lba; lba=$(lba_of "$1" nucleus) || return 1; flip_byte "$1" $((lba*512 + 0x1000 + 16)); }
# Rebuild the image with a "ktest" payload naming one test (nucleus/ktest.h).
with_ktest() { # with_ktest <test-name> <img>
  local b; b="$(dirname "$IMG")"
  echo "$1" > "$WORK/ktest-$1.txt"
  "$b/mkimage" -o "$2" -stage1 "$b/stage1.bin" -stage2 "$b/stage2.bin" -payload loader="$b/loader.bin" \
    -payload nucleus="$b/nucleus.disk.elf" -payload ktest="$WORK/ktest-$1.txt" >/dev/null
}
# A ud2 with no fixup must print the trap report and fail, not hang or reboot.
unhandled_ud()     { with_ktest trap_unhandled_ud "$1"; }
# W20-S06: a trampoline that halts (smp.c writes "jmp $" over it for this test)
# must not leave a machine quietly on one CPU: the AP is reported and the test fails.
broken_trampoline() { with_ktest smp_broken_trampoline "$1"; }
# Rebuild the image with the Go kernel and a "kargs" payload (kernel/cmd/kernel/kargs.go).
with_kargs() { # with_kargs <words> <img>
  local b; b="$(dirname "$IMG")"
  [ -f "$b/kernel.elf" ] || { echo "  (no $b/kernel.elf: make go-smoke first)"; return 1; }
  echo "$1" > "$WORK/kargs-${1%%=*}.txt"
  "$b/mkimage" -o "$2" -stage1 "$b/stage1.bin" -stage2 "$b/stage2.bin" -payload loader="$b/loader.bin" \
    -payload nucleus="$b/nucleus.disk.elf" -payload kernel="$b/kernel.elf" \
    -payload kargs="$WORK/kargs-${1%%=*}.txt" >/dev/null
}
# W21-S02: a Go image whose video payload asks for a mode the BIOS lacks must
# come up on the DISPI fallback, never trust an empty framebuffer descriptor.
vbe_no_mode() {
  local b; b="$(dirname "$IMG")"
  [ -f "$b/kernel.elf" ] || { echo "  (no $b/kernel.elf: make go-smoke first)"; return 1; }
  "$b/mkimage" -o "$1" -stage1 "$b/stage1.bin" -stage2 "$b/stage2.bin" -payload loader="$b/loader.bin" \
    -payload nucleus="$b/nucleus.disk.elf" -payload kernel="$b/kernel.elf" -video 1000x700x32 >/dev/null
}
# W26-S02: the UEFI image (build/uefi.img), changed inside its boot partition
# with mtools (the partition starts at 1 MiB).
OVMF_CODE="${OVMF_CODE:-/usr/share/OVMF/OVMF_CODE_4M.fd}"
OVMF_VARS="${OVMF_VARS:-/usr/share/OVMF/OVMF_VARS_4M.fd}"
uefi_copy() { cp "$(dirname "$IMG")/uefi.img" "$1"; }
# A payload changed on the boot partition: the UEFI loader checks its CRC too.
efi_payload_crc() {
  uefi_copy "$1" || return 1
  local f="$WORK/efi-nucleus.bin"
  MTOOLS_SKIP_CHECK=1 mcopy -n -o -i "$1@@1M" ::/burrow/nucleus "$f" && flip_byte "$f" $((0x1000 + 16)) &&
    MTOOLS_SKIP_CHECK=1 mcopy -o -i "$1@@1M" "$f" ::/burrow/nucleus
}
# PIT-94: a fixed address the firmware owns stops the boot, naming it.
# burrow/efitest makes the loader claim its own first page as well.
efi_page_taken() {
  uefi_copy "$1" || return 1
  echo claim-self > "$WORK/efitest.txt"
  MTOOLS_SKIP_CHECK=1 mcopy -o -i "$1@@1M" "$WORK/efitest.txt" ::/burrow/efitest
}
# BUG-0072: the firmware keeps 0x1000-0x2fff (a ThinkCentre E73's AMI);
# burrow/efitest-bootinfo takes it first, and the boot must go on with
# boot_info elsewhere, the trampoline used after ExitBootServices and the
# nucleus staged and copied (it takes those two as well), to the nucleus's end.
efi_bootinfo_taken() {
  uefi_copy "$1" || return 1
  echo take-bootinfo > "$WORK/efitest.txt"
  MTOOLS_SKIP_CHECK=1 mcopy -o -i "$1@@1M" "$WORK/efitest.txt" ::/burrow/efitest-bootinfo
}
# A Go panic prints itself and every goroutine, then exit_group fails the run.
go_panic()         { with_kargs panic=boot "$1"; }
# PIT-07: a nil write in Go is a #PF in Go text; the report must say so.
go_nil_fault()     { with_kargs fault=nil "$1"; }

echo "[regression]"
case_run REG-0001-loader-crc   "[stage2] FAIL K"            35  corrupt_loader
case_run REG-0002-manifest     "[stage2] FAIL F"            35  corrupt_manifest
case_run REG-0003-stage2-magic "[stage1] FAIL M"            35  corrupt_stage2
case_run REG-0004-nucleus-crc  "PANIC: nucleus CRC"         35  corrupt_nucleus
case_run REG-0005-unhandled-ud "[trap] #UD at"              35  unhandled_ud
# BUG-0074: with RAM above 4 GiB the frame list's top is there, and the APs'
# boot tables (loaded by 32-bit code) must still come from below it. The
# nucleus touches every frame once, so 4.5 GiB may take the host over 20 s.
REG_TIMEOUT=90 REG_MEM=4608M REG_SMP=2 case_run REG-0014-bug0074-smp-above-4g "[nucleus] smp: cpu 1 online" 33 true
REG_SMP=2 case_run REG-0008-broken-trampoline "smp: cpu with apic id 1 did not start" 35 broken_trampoline
case_run REG-0006-go-panic     "panic: kargs asked for a panic" 35  go_panic
case_run REG-0007-go-nil-fault "[trap] fault in the Go kernel"  35  go_nil_fault
case_run REG-0009-vbe-no-mode "[nucleus] framebuffer: none (dispi fallback)" any vbe_no_mode
if [ -f "$OVMF_CODE" ] && [ -f "$(dirname "$IMG")/uefi.img" ] && command -v mcopy >/dev/null; then
  REG_UEFI=1 case_run REG-0010-efi-payload-crc "[efi] PANIC: nucleus CRC mismatch" 35 efi_payload_crc
  REG_UEFI=1 case_run REG-0011-efi-page-taken "[efi] PANIC: the firmware owns" 35 efi_page_taken
  # BUG-0071: the same stop, its last lines replayed through the firmware's
  # console (OVMF copies it to the serial line this case reads).
  REG_UEFI=1 case_run REG-0012-bug0071-efi-panic-shown "Burrow's loader stopped. Its last lines:" 35 efi_page_taken
  REG_UEFI=1 case_run REG-0013-bug0072-efi-bootinfo-moved "[efi] boot_info moved to" 33 efi_bootinfo_taken
else
  echo "  skip  REG-0010..REG-0013 (no OVMF, build/uefi.img or mtools)"
fi
echo "$pass passed, $failn failed"
[ "$failn" -eq 0 ]
