"""compare.py - Burrow's nftables lines against the host's (W41-S06).

Reads the "nft: " lines tests/net/nft.sh printed on the host's Linux (a
file) and on Burrow (the serial log) and wants them the same, in order:
the ruleset as `nft list ruleset` prints it, its JSON round trip, what each
fetch between the namespaces got, the counters, the refused batch. Prints
one "NFT COMPARE PASS/FAIL" line, and for a failure the first lines that
differ. Never changes either input.
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S06).

Usage: python3 tests/net/compare.py <host-lines> <burrow-serial-log>
"""
import re
import sys

LINE = re.compile(r"(nft: .*?)\r?$")


def lines(path):
    out = []
    with open(path, encoding="utf-8", errors="replace") as f:
        for raw in f:
            m = LINE.search(raw)
            if m and not raw.lstrip().startswith(("#", "$")) and "say " not in raw:
                out.append(m.group(1).rstrip())
    return out


def main():
    host, burrow = lines(sys.argv[1]), lines(sys.argv[2])
    if not host or host[-1] != "nft: done":
        print("NFT COMPARE FAIL: the host's run did not finish (%d lines)" % len(host))
        return 1
    if host == burrow:
        print("NFT COMPARE PASS (%d lines as the host's)" % len(host))
        return 0
    print("NFT COMPARE FAIL: Burrow's lines differ from the host's")
    for i in range(max(len(host), len(burrow))):
        h = host[i] if i < len(host) else "(none)"
        b = burrow[i] if i < len(burrow) else "(none)"
        if h != b:
            print("  line %d\n    host:   %s\n    burrow: %s" % (i + 1, h, b))
    return 1


if __name__ == "__main__":
    sys.exit(main())
