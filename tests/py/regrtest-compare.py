"""regrtest-compare.py - CPython's tests on Burrow against the host (W29-S03).

Reads the JUnit XML that `python3 -m test --junit-xml` wrote on the host and
on Burrow (the same static build, the same test list) and compares them case
by case. A case that passed on the host and failed, erred or was missing on
Burrow is a difference; each must be named in skips.txt with its reason (a
BUG id or a POSIX_COVERAGE.md gap), or the comparison fails. Cases that
fail on the host too (musl's differences from glibc) are the host's, not
Burrow's, and are only counted. A name in skips.txt that now passes is
reported, so the list only shrinks.

Usage: python3 tests/py/regrtest-compare.py <host.xml> <burrow.xml> <skips.txt>
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import sys
import xml.etree.ElementTree as ET


def results(path):
    """{case id: "pass" | "fail" | "skip"} from a JUnit XML file."""
    out = {}
    for case in ET.parse(path).getroot().iter("testcase"):
        cid = f"{case.get('classname')}.{case.get('name')}"
        cid = cid.removeprefix("None.")  # regrtest leaves the classname out
        if case.find("failure") is not None or case.find("error") is not None:
            out[cid] = "fail"
        elif case.find("skipped") is not None:
            out[cid] = "skip"
        else:
            out[cid] = "pass"
    return out


def skips(path):
    names = {}
    for line in open(path, encoding="utf-8"):
        text, _, why = line.partition("#")
        if text.strip():
            names[text.strip()] = why.strip()
    return names


def main(host_xml, burrow_xml, skips_txt):
    host, burrow, allowed = results(host_xml), results(burrow_xml), skips(skips_txt)
    passed_both = differ = named = 0
    unexplained = []
    for cid, h in sorted(host.items()):
        b = burrow.get(cid, "missing")
        if h != "pass":
            continue
        if b in ("pass", "skip"):
            passed_both += b == "pass"
            continue
        differ += 1
        if cid in allowed:
            named += 1
        else:
            unexplained.append(f"{cid} ({b} on Burrow)")
    host_fail = sum(1 for v in host.values() if v == "fail")
    print(f"regrtest: {len(host)} cases on the host ({host_fail} fail there too), {len(burrow)} on Burrow; "
          f"{passed_both} pass on both, {differ} differ ({named} named in skips.txt)")
    for cid in sorted(set(allowed) - {c for c, v in host.items() if v == "pass" and burrow.get(c) not in ("pass", "skip")}):
        print(f"regrtest: {cid} is in skips.txt but no longer differs")
    for line in unexplained:
        print(f"regrtest: DIFFERS {line}")
    if unexplained:
        print(f"REGRTEST FAIL ({len(unexplained)} cases pass on the host and not on Burrow)")
        return 1
    print("REGRTEST PASS")
    return 0


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:4]))
