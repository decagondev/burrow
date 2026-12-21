# alpine-keys-host.sh - the host's side of alpine.sh's keys part (W53-S04),
# sourced by tests/smoke/alpine.sh with $D set: a note to sign, and
# DEVDATA (Burrow's git, which signs a commit through Alpine's gpg) added
# to the boot's drives. The session checks everything itself.
# Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S04).
printf 'a note from Burrow, to sign\n' > "$D/note.txt"
HOMEFILES="$HOMEFILES note.txt"
QEMU_MORE="${QEMU_MORE:-} -drive file=${DEV_IMG:-build/dev-data.img},format=raw,if=virtio,snapshot=on"
part_check() {
  echo "ALPINE KEYS PASS (gpg, pass, git's signature and KeePassXC's clipboard on Burrow)"
}
