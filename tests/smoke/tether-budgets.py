#!/usr/bin/env python3
"""tether-budgets.py - check make tether-bench's numbers (W42-S07).

Usage: tether-budgets.py <serial log> <tether-sink.py log>

Reads gofetch's "10485760 bytes in M ms (X MB/s)" after each "bench: wired"
and "bench: usb" line of Burrow's serial log, and tether-sink.py's two
upload lines in the same order, prints the four rates and the USB card's
share of the wired card's, and fails (exit 1) when one is missing or under
its budget for ACCEL. The budgets sit at about half of what was measured
when they were set, on four CPUs: under KVM the e1000e 18-22 MB/s down
and 6.5 up, usb-net in RNDIS mode 7.2 and 7.0 (1.4 and 1.3 before the
xHCI kept 8 transfers queued each way, readahead.go and writebehind.go);
under TCG 4 and 0.57, 2.5 and 0.51. Docs:
docs/04-plan/waves/WAVE-42-usb-tethering.md (S07).
"""
import os
import re
import sys

# least MB/s: (wired down, wired up, usb down, usb up)
BUDGETS = {
    "kvm": (8.0, 3.0, 3.5, 3.5),
    "tcg": (2.0, 0.25, 1.2, 0.25),
}


def main():
    serial = open(sys.argv[1], errors="replace").read()
    sink = open(sys.argv[2], errors="replace").read()
    down = {}
    for card in ("wired", "usb"):
        m = re.search(r"bench: %s.*?gofetch: 200 OK, 10485760 bytes in \d+ ms \(([0-9.]+) MB/s\)" % card, serial, re.S)
        down[card] = float(m.group(1)) if m else None
    ups = [float(x) for x in re.findall(r"tether-sink: 10485760 bytes in \d+ ms \(([0-9.]+) MB/s\)", sink)]
    up = {"wired": ups[0] if len(ups) > 0 else None, "usb": ups[1] if len(ups) > 1 else None}
    least = BUDGETS["kvm" if os.environ.get("ACCEL") == "kvm" else "tcg"]
    failed = False
    for (name, value), budget in zip([("wired download", down["wired"]), ("wired upload", up["wired"]),
                                      ("usb download", down["usb"]), ("usb upload", up["usb"])], least):
        ok = value is not None and value >= budget
        failed |= not ok
        shown = "missing" if value is None else "%g MB/s" % value
        print("TETHER BENCH %s %s %s (budget at least %g MB/s)" % ("ok   " if ok else "UNDER", name, shown, budget))
    for what, d in (("download", down), ("upload", up)):
        if d["wired"] and d["usb"]:
            print("TETHER BENCH usb-net's %s is %.0f%% of the e1000e's" % (what, 100 * d["usb"] / d["wired"]))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
