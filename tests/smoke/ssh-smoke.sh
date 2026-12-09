#!/usr/bin/env bash
# ssh-smoke.sh - the host logs in to Burrow over ssh (W24-S02, make
# ssh-smoke): boots <img> (go-unix.img: login on the console) on <root>
# (an ext2 root disk, as hdb) with the NETDATA disk as hdc and a free host
# port forwarded to port 22. The console's keys file logs root in, starts
# dropbear and waits for /tmp/ssh-done; meanwhile tests/smoke/ssh.py logs in
# from the host (password, key, a refusal) and leaves that file. The work
# directory for the host's keys is on a Linux file system: OpenSSH refuses a
# private key /mnt/c shows as everyone's.
#
# Usage: tests/smoke/ssh-smoke.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-300}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/ssh-smoke"
# E32.F01: one per job, on Linux's file system (a key under /mnt/c is 0777 and ssh ignores it)
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/ssh-smoke"
P=$(free_port)
MODE="${SSH_MODE:-smoke}"   # bench: make ssh-bench (ssh.py times logins and scp)
EXPECT=tests/smoke/expect/ssh.txt
[ "$MODE" = bench ] && EXPECT=tests/smoke/expect/ssh-bench.txt
python3 tests/smoke/ssh.py "$P" "$WORK" "$MODE" > "$W/ssh-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST 2>/dev/null || true' EXIT
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -drive file=$B/net-data.img,format=raw,if=ide,index=2,media=disk -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P-:22" \
  tests/smoke/smoke.sh "$IMG" "$EXPECT" "$TIMEOUT" tests/smoke/keys/ssh.keys
status=0
wait $HOST || status=$?
cat "$W/ssh-host.log"
exit $status
