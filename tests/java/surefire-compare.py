#!/usr/bin/env python3
"""surefire-compare.py - W45-S06: Maven's test report on Burrow against the host's.

Reads two surefire XML reports (target/surefire-reports/TEST-*.xml), one
from the host's build of tests/java/demo and one read back from Burrow's
root disk, and wants the same test cases with the same outcome in each:
passed, failure, error or skipped. Times and the environment's properties
are ignored. Never writes. Docs: docs/04-plan/waves/WAVE-45-java.md (S06).
Usage: surefire-compare.py <host.xml> <burrow.xml>
"""
import sys
import xml.etree.ElementTree as ET

OUTCOMES = ("failure", "error", "skipped")


def cases(path):
    """Maps (classname, name) to an outcome for every testcase in path."""
    root = ET.parse(path).getroot()
    found = {}
    for tc in root.iter("testcase"):
        outcome = next((o for o in OUTCOMES if tc.find(o) is not None), "passed")
        found[(tc.get("classname"), tc.get("name"))] = outcome
    return found


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__.strip().splitlines()[-1])
    try:
        host, burrow = cases(sys.argv[1]), cases(sys.argv[2])
    except (OSError, ET.ParseError) as e:
        print(f"SUREFIRE COMPARE FAIL: {e}")
        return 1
    bad = 0
    for key in sorted(set(host) | set(burrow)):
        h, b = host.get(key, "missing"), burrow.get(key, "missing")
        if h != b:
            print(f"  {key[0]}.{key[1]}: host {h}, burrow {b}")
            bad += 1
    if bad or not host:
        print(f"SUREFIRE COMPARE FAIL ({bad} differ of {len(host)})")
        return 1
    print(f"SUREFIRE COMPARE PASS ({len(host)} test cases as on the host)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
