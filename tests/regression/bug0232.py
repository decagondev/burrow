#!/usr/bin/env python3
"""bug0232.py - BUG-0232's test: bash 5.3 wraps a typed line longer than the
console's 80 columns by echoing a space and a CR after the last column
(`echo apk: i \rn''side`). echocheck took out the CR but kept the space, so
a long line typed whole never matched its echo: it was retyped as garbled,
and one with a key really lost was not seen to be a key short. Here a
wrapped echo must count as the line, and the same echo with its first key
missing as a key short. busybox's sh wraps with `\r\r\n` after the key
in the last column, and when that key is a space it is the line's own:
that echo must count too. Prints BUG-0232 PASS or FAIL. Docs:
docs/living/BUGS_AND_MITIGATIONS.md.
"""
import os
import sys
import tempfile

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'smoke'))
import echocheck  # noqa: E402

LINE = "$A run sh -c 'stat -f -c %T /dev/shm; echo s > /dev/shm/apk-s'; echo apk: in''side"
PROMPT = b'\x1b[?2004h-bash-5.3$ '


def echo_of(typed):
    """typed as bash echoes it on an 80-column console after the prompt."""
    cut = 80 - len(b'-bash-5.3$ ')
    return PROMPT + typed[:cut].encode() + b' \r' + typed[cut:].encode()


BB_LINE = "echo " + "w" * 72 + " pod: rem''oved"     # a space in column 80
BB_PROMPT = b'# '


def bb_echo_of(typed):
    """typed as busybox's sh echoes it, wrapped where a space lands in column 80."""
    cut = 80 - len(BB_PROMPT)
    return BB_PROMPT + typed[:cut].encode() + b'\r\r\n' + typed[cut:].encode()


def main():
    echocheck.QUIET_S = 0.5
    assert BB_LINE[80 - len(BB_PROMPT) - 1] == ' '
    cases = [(echo_of(LINE), 'seen', LINE), (echo_of(LINE[1:]), 'short', LINE),
             (bb_echo_of(BB_LINE), 'seen', BB_LINE)]
    with tempfile.TemporaryDirectory() as d:
        log = os.path.join(d, 'serial.log')
        for data, want, line in cases:
            with open(log, 'wb') as f:
                f.write(data)
            got = echocheck.watch(log, line, 0)
            if got != want:
                print(f'BUG-0232 FAIL: the echo {data!r} was {got!r}, not {want!r}')
                sys.exit(1)
    print("BUG-0232 PASS (a line bash or busybox wrapped at 80 columns is its echo; one a key short is retyped)")


if __name__ == '__main__':
    main()
