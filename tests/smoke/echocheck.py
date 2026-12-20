"""echocheck.py - sendkeys.py waits for a typed line's echo before its Enter.

Under load (make test-par: many guests on the host's CPUs) a key now and then
never reaches the guest: python-smoke typed `json.tool` and Burrow saw
`json.tol` (W32-S03's suite), and QEMU's usb-kbd queue holds only 16 events
(E32.F01). The line then runs wrong and the boot waits out its timeout. So a
`type` step followed by `key ret` waits for the line's echo in the serial log
first (see watch), and when the echo is the line with a key or two missing, clears the
line with Ctrl-U and types it again (a program that draws its own screen,
like vi, echoes nothing like the line; it gets its Enter as before). The echo is compared with escape sequences, CRs and LFs taken out
(the console wraps at 80 columns, and bash 5.3 marks the wrap with a space and
a CR, BUG-0232; Python's REPL colours its words).

Lines typed into an X window echo there, not on the serial line: a comment
with "keyslint: typed into X" before them (keyslint.py's rule) skips the
check. An editor draws its own screen, so its lines come close to their
echo without being it (vi's `hello from vi`): comments with "echocheck: off"
and "echocheck: on" around them skip the check, as Ctrl-U there would not
clear a line. SENDKEYS_ECHO=report only reports a missing echo; =off turns the
check off; SENDKEYS_DROP=<line>[,<line>..] leaves out the middle character the
first time that line is typed, to see the retyping work; SENDKEYS_GARBLE=<line>[,..] types
its second half in capitals, as a stuck Shift would (BUG-0103: a line whose start echoed and
whose rest differs is garbled: Shift, Ctrl and Alt are pressed and released before Ctrl-U). Never changes what a keys file types when the echo is there.
"""
import os
import re
import time

EXEMPT = 'keyslint: typed into X'
OFF, ON = 'echocheck: off', 'echocheck: on'   # comments around lines typed into an editor
ESCAPES = re.compile(rb'\x1b(\[[0-9;?<=>]*[ -/]*[@-~]|\][^\x07]*\x07|[()][0-9A-Za-z]|[=>78DEHMc])| \r(?![\r\n])|[\r\n]')   # ` \r` alone: bash's wrap (BUG-0232); busybox's is a real key, `\r\r\n`
ECHO_WAIT_S = 8.0    # at most this, plus KEY_S a character, for a line's echo
KEY_S = 0.15         # QEMU holds each key 100 ms, so a long line is still arriving
QUIET_S = 3.0        # the output unchanged this long: the echo is all there is
MIN_SHORT = 6        # a shorter line's near misses are too common to retype on
RETRIES = 2          # Ctrl-U and type it again at most this often, then press Enter anyway
GARBLED_PREFIX = 8   # a line's first characters echoed, the rest not the line: garbled (BUG-0103)
MODIFIERS = ('shift', 'ctrl', 'alt')   # pressed and released before typing a garbled line again


def checked_lines(lines):
    """Line numbers (1-based) of `type` steps whose next step is `key ret`
    and that go to the console, not to an X window."""
    out, pending, exempt, off = set(), None, False, False
    for no, raw in enumerate(lines, 1):
        line = raw.rstrip('\n')
        if not line.strip():
            continue
        if line.lstrip().startswith('#'):
            exempt = exempt or EXEMPT in line
            off = (off or OFF in line) and ON not in line
            continue
        if pending is not None and line.strip() == 'key ret':
            out.add(pending)
        pending = None
        if line.startswith('type '):
            pending = None if exempt or off else no
            exempt = False
    return out


def mode():
    return os.environ.get('SENDKEYS_ECHO', 'retype')


def log_size(log):
    return os.path.getsize(log) if os.path.exists(log) else 0


def short_of(want):
    """want with one or two of its characters left out."""
    ones = {want[:i] + want[i + 1:] for i in range(len(want))}
    return ones | {v[:i] + v[i + 1:] for v in ones for i in range(len(v))}


def split_by_a_line(want, lines):
    """want in lines (the output with its LFs) with one piece of other
    output ending in a LF between two of its characters: the guest took
    every key while another program printed a line (net-serve: httpd's log
    after the `k` of `kill`). Any character anywhere is not enough: a `*`
    printed earlier hid `7 * 191` typed without it."""
    for i in range(1, len(want)):
        head, rest = want[:i], want[i:]
        at = lines.find(head)
        while at >= 0:
            nl = lines.find(b'\n', at + i)
            while nl >= 0:
                if lines.startswith(rest, nl + 1):
                    return True
                nl = lines.find(b'\n', nl + 1)
            at = lines.find(head, at + 1)
    return False


PROMPT_MAX = 16      # what a shell prints after a program's last line: `$ `, `burrow> `


def typed_ahead(want, lines):
    """want's first characters echoed while the program before it still
    ran, then that program's last line and the next prompt, then the rest
    of want, the last thing printed: go-smoke's `c` + `hi\\n$ ` + `d /etc;
    pwd; ls` (W32-S05's suite retyped it, and Ctrl-U's 16 erases then ate
    the prompt's space)."""
    for i in range(1, len(want)):
        head, rest = want[:i], want[i:]
        if not lines.endswith(rest):
            continue
        nl = lines.rfind(b'\n', 0, len(lines) - len(rest))
        if nl >= 0 and len(lines) - len(rest) - nl - 1 <= PROMPT_MAX and head in lines[:nl]:
            return True
    return False


def garbled(want, got):
    """want's start is the last echo in got but what follows is not want:
    a modifier's release was lost and the rest of the line came out shifted
    (BUG-0103: `http://10.0.2.2)!))?BIG`). Only for lines long enough that
    their start cannot be a coincidence."""
    if len(want) < 2 * GARBLED_PREFIX:
        return False
    i = got.rfind(want[:GARBLED_PREFIX])
    return i >= 0 and got[i:] != want and len(got) - i >= len(want) // 2


def tail(log, mark, lfs=False):
    if not os.path.exists(log):
        return b''
    with open(log, 'rb') as f:
        f.seek(mark)
        data = ESCAPES.sub(lambda m: m.group() if lfs and m.group() == b'\n' else b'', f.read())
        return data.rstrip(b' ')


def watch(log, text, mark):
    """'seen' once text's echo is in the log after byte offset mark; else,
    when the output has stopped growing for QUIET_S (QEMU may still be
    sending the keys when type_line returns), 'short' when it ends with
    the line a key or two short (the echo is the last thing printed before
    the Enter; a match anywhere took Qt's `added "second"` for one), and
    'none' for a line that echoes nowhere (a password, an X window)."""
    want = ESCAPES.sub(b'', text.encode()).rstrip(b' ')
    shorts = short_of(want) if len(want) >= MIN_SHORT else set()
    last, changed = None, time.time()
    end = changed + ECHO_WAIT_S + KEY_S * len(want)
    while True:
        got = tail(log, mark)
        if want in got:
            return 'seen'
        now = time.time()
        if got != last:
            last, changed = got, now
        if now - changed >= QUIET_S or now >= end:
            lines = tail(log, mark, lfs=True)
            if split_by_a_line(want, lines) or typed_ahead(want, lines):
                return 'seen'
            if any(got.endswith(v) for v in shorts):
                return 'short'
            return 'garbled' if garbled(want, got) else 'none'
        time.sleep(0.2)


def type_checked(log, text, no, type_line, press, say):
    """Types text (type_line does it) and waits for its echo; when the echo
    is the line with a key or two lost, Ctrl-U and type it again."""
    for attempt in range(RETRIES + 1):
        mark = log_size(log)
        if attempt == 0 and str(no) in os.environ.get('SENDKEYS_DROP', '').split(','):   # the test: lose a key
            type_line(text[:len(text) // 2] + text[len(text) // 2 + 1:])
        elif attempt == 0 and str(no) in os.environ.get('SENDKEYS_GARBLE', '').split(','):   # a stuck Shift
            type_line(text[:len(text) // 2] + text[len(text) // 2:].upper())
        else:
            type_line(text)
        if mode() == 'off':
            return
        got = watch(log, text, mark)
        if got == 'seen':
            return
        if mode() == 'report' or got == 'none':
            say(f'sendkeys: line {no}: no echo of {text!r}, nor of it short of a key: pressing Enter'
                if mode() != 'report' else f'sendkeys: line {no}: no echo of {text!r} (report only)')
            return
        if attempt < RETRIES:
            if got == 'garbled':   # BUG-0103: a modifier may still be down
                say(f'sendkeys: line {no}: {text!r} echoed garbled: modifiers up, Ctrl-U and typing it again')
                for m in MODIFIERS:
                    press(m)
            else:
                say(f'sendkeys: line {no}: {text!r} echoed with a key lost: Ctrl-U and typing it again')
            press('ctrl-u')
            time.sleep(0.5)
    say(f'sendkeys: line {no}: still a key short of {text!r}: pressing Enter anyway')
