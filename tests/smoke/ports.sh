# ports.sh - sourced by the smoke scripts: free_port prints a loopback port
# for a host server or a hostfwd (E32.F01, docs/05-testing/PARALLEL_SUITE.md).
#
# Serially (no PORT_BASE) it is what the scripts did before: bind port 0, read
# the number, close. That can hand two boots running at once the same port, so
# under tests/parallel.py each job has its own block of 100 from PORT_BASE and
# free_port walks it, the count kept in $SMOKE_OUT/.port (scripts nest:
# python-net.sh runs net-smoke.sh). It must never print a port outside the
# job's block.
free_port() {
  if [ -z "${PORT_BASE:-}" ]; then
    python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'
    return
  fi
  local f="${SMOKE_OUT:?PORT_BASE needs SMOKE_OUT}/.port" n=0
  [ -f "$f" ] && n=$(cat "$f")
  echo $(( (n + 1) % 100 )) > "$f"
  echo $(( PORT_BASE + n % 100 ))
}

# nic_args <options> prints QEMU's options for one user-network card of
# NIC_MODEL (QEMU's e1000 unless set) with <options> (",hostfwd=..."):
# -nic for a PCI card, -netdev and -device for usb-net, which -nic cannot
# make (W42-S01; the xHCI it plugs into comes from QEMU_EXTRA, before it;
# W42-S05: NIC_USB_DEV adds the device's own options, ",bus=...,port=...,id=..."
# for a hub port the keys' device_del names).
nic_args() {
  if [ "${NIC_MODEL:-e1000}" = usb-net ]; then
    echo "-netdev user,id=usbnet0$1 -device usb-net,netdev=usbnet0${NIC_USB_DEV:-}"
  else
    echo "-nic user,model=${NIC_MODEL:-e1000}$1"
  fi
}
