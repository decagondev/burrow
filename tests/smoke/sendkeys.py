#!/usr/bin/env python3
"""sendkeys.py - type into a QEMU guest's PS/2 keyboard through the monitor.

Usage: sendkeys.py <monitor-socket> <serial-log> <keys-file> [timeout-seconds] [qmp-socket]

The keys file is a small script, one step per line ('#' comments):
    wait <text>    block until <text> appears in the serial log after
                   what the previous wait matched
    type <text>    press each character (letters, digits, space, - . / , = ;)
    key <name> [n] press one QEMU key name (ret, backspace, ctrl-u, ...), n times
    screendump <f> save the screen as a PPM (checked by checkscreen.py)
    sleep <s>      pause (for a guest that shows progress only on screen)
    cursor <f>     save the card's pointer as a PPM (needs SMOKE_VNC)
    waitpixel <x> <y> <#rrggbb>
                   dump the screen until pixel (x, y) has that colour: for a
                   guest that shows progress only on screen, without a race
    keyuntil <key> <x> <y> <#rrggbb>
    keyuntil <key> text <text>
                   press the key, and again every few seconds, until pixel
                   (x, y) has that colour, or <text> appears in the serial
                   log as a wait would find it (W40-S05: a program that
                   drops a key sent while it is busy; only for a key whose
                   second press would do no harm before the first's answer)
    mouse <dx> <dy> move the PS/2 mouse (screen directions: dy > 0 is down)
    click <button>  press and release left, right or middle
    press <button>  hold that button down (mouse steps then drag); release <button> lets go
    screen <w> <h>  the guest's screen size, for abs steps
    abs <x> <y>     put the absolute pointer (QEMU's virtio tablet, through QMP's
                    input-send-event) on guest pixel (x, y): the centre of that
                    pixel's share of the tablet's 0-32767, so the guest's
                    scaling, value * size / 32768, gives (x, y) back exactly
    monitor <cmd>   one QEMU monitor command (W27-S04: device_del unplugs a
                    USB stick by its id)
A type step followed by `key ret` waits for the line's echo before the Enter
and types it again if a key was lost (W32-S03, echocheck.py).
smoke.sh runs this in the background next to QEMU; a step that times out
exits 1 and smoke.sh then fails on its missing markers. A PANIC or FAIL line
in the log ends a wait at once (W31-S06): after the kernel's dump, QEMU is
told to quit, and smoke.sh fails on that line instead of at its timeout.
"""
import json
import os
import socket
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import keyslint  # noqa: E402 (beside this file)
import echocheck  # noqa: E402 (beside this file)
import vnc  # noqa: E402 (beside this file)

FAILED_WORDS = (b'PANIC', b'FAIL')  # what smoke.sh fails a boot on


def failed_line(data):
    """The first line of data holding PANIC or FAIL, else None. Found by
    substring and widened to its line (BUG-0222): a regex of the form
    [^\\n]*(PANIC|FAIL)[^\\n]* backtracks quadratically over a
    full-screen program's long lines, 43 s a search after btop."""
    hits = [i for i in (data.find(w) for w in FAILED_WORDS) if i >= 0]
    if not hits:
        return None
    i = min(hits)
    end = data.find(b'\n', i)
    return data[data.rfind(b'\n', 0, i) + 1:len(data) if end < 0 else end].rstrip(b'\r')
# Between keys: the guest drains the 8042 per IRQ. QEMU's usb-kbd queues
# only 16 events and a loaded guest polls it late, so smoke.sh types slower
# with shorter holds there (W32-S05's suite lost 8 keys of one line):
# SENDKEYS_KEY_DELAY_S, SENDKEYS_HOLD_MS (QEMU's own hold is 100 ms).
KEY_DELAY_S = float(os.environ.get('SENDKEYS_KEY_DELAY_S', '0.02'))
HOLD_MS = os.environ.get('SENDKEYS_HOLD_MS', '')
BUTTONS = {'left': 1, 'right': 2, 'middle': 4}   # QEMU's mouse_button mask
MOUSE_STEP = 400              # pixels per axis per mouse_move: what QEMU's queue holds
MOUSE_DELAY_S = 0.15          # between mouse_move steps, for the guest to drain them
NAMES = {' ': 'spc', '-': 'minus', '.': 'dot', '/': 'slash', ',': 'comma',
         '=': 'equal', ';': 'semicolon', "'": 'apostrophe',
         '|': 'shift-backslash', '>': 'shift-dot', '<': 'shift-comma', '$': 'shift-4',
         '?': 'shift-slash', '"': 'shift-apostrophe', '_': 'shift-minus', '&': 'shift-7',
         '*': 'shift-8', '!': 'shift-1', ':': 'shift-semicolon',
         '(': 'shift-9', ')': 'shift-0', '\\': 'backslash',
         '%': 'shift-5', '#': 'shift-3', '+': 'shift-equal', '^': 'shift-6', '@': 'shift-2',
         '[': 'bracket_left', ']': 'bracket_right', '{': 'shift-bracket_left',
         '}': 'shift-bracket_right', '`': 'grave_accent', '~': 'shift-grave_accent'}


def key_name(ch):
    if ch.isascii() and (ch.islower() or ch.isdigit()):
        return ch
    if ch.isascii() and ch.isupper():
        return 'shift-' + ch.lower()
    if ch in NAMES:
        return NAMES[ch]
    raise SystemExit(f'sendkeys: no key for {ch!r}')


def connect(path, deadline):
    while time.time() < deadline:
        try:
            s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            s.connect(path)
            return s
        except OSError:
            time.sleep(0.05)
    raise SystemExit(f'sendkeys: no monitor at {path}')


class Failed(SystemExit):
    """A PANIC or FAIL line in the log: smoke.sh fails the boot whatever
    comes after, so waiting out the deadline only costs time (W31-S06: 25
    minutes after a script's FAILED line)."""


def wait_for(log, text, deadline, cursor):
    """Returns the log offset just past text, searching from cursor on, so
    a wait never matches output that an earlier wait already passed."""
    while time.time() < deadline:
        if os.path.exists(log):
            with open(log, 'rb') as f:
                data = f.read()
            i = data.find(text.encode(), cursor)
            if i >= 0:
                return i + len(text)
            bad = failed_line(data)
            if bad:
                raise Failed(f'sendkeys: {bad.decode(errors="replace").strip()!r} in {log}: '
                             f'stopping before {text!r}')
        time.sleep(0.05)
    raise SystemExit(f'sendkeys: {text!r} never appeared in {log} after offset {cursor}')


def wait_for_file(path, deadline):
    """QEMU writes the dump asynchronously: wait until its size settles."""
    last = -1
    while time.time() < deadline:
        size = os.path.getsize(path) if os.path.exists(path) else -1
        if size > 0 and size == last:
            return
        last = size
        time.sleep(0.1)
    raise SystemExit(f'sendkeys: QEMU never wrote {path}')


KEYUNTIL_RETRY_S = 4.0  # how long keyuntil waits for the screen before pressing again


def pixel(path, x, y):
    """The colour of (x, y) in a binary PPM, as '#rrggbb'."""
    with open(path, 'rb') as f:
        data = f.read()
    fields, pos = [], 0
    while len(fields) < 4:  # P6, width, height, maxval
        while data[pos:pos + 1].isspace():
            pos += 1
        end = pos
        while end < len(data) and not data[end:end + 1].isspace():
            end += 1
        if end >= len(data):  # the header itself not written yet
            return None
        fields.append(data[pos:end])
        pos = end
    width = int(fields[1])
    o = pos + 1 + (y * width + x) * 3
    if len(data) < o + 3:  # a dump QEMU was still writing (a loaded host): not yet
        return None
    return '#%02x%02x%02x' % tuple(data[o:o + 3])


DUMP_WAIT_S = 3  # time for the kernel's dump to reach the log
ABS_RANGE = 32768  # QEMU's absolute axes run 0..32767
ABS_DELAY_S = 0.1  # between abs steps, for the guest to take each one


def abs_value(p, size):
    return min(ABS_RANGE - 1, (2 * p + 1) * ABS_RANGE // (2 * size))


class QMP:
    """QEMU's machine protocol: one JSON command, then its answer."""

    def __init__(self, path, deadline):
        self.s = connect(path, deadline)
        self.f = self.s.makefile('r')
        self.f.readline()  # the greeting
        self.call('qmp_capabilities')

    def call(self, name, args=None):
        msg = {'execute': name}
        if args is not None:
            msg['arguments'] = args
        self.s.sendall((json.dumps(msg) + '\n').encode())
        while True:
            reply = json.loads(self.f.readline())
            if 'error' in reply:
                raise SystemExit(f'sendkeys: QMP {name}: {reply["error"]}')
            if 'return' in reply:
                return reply['return']


def main():
    mon, log, keys = sys.argv[1:4]
    with open(keys) as f:   # BUG-0033: a wait its own typed line's echo satisfies runs early
        for no, want, typed_no in keyslint.problems(f.readlines()):
            raise SystemExit(f'sendkeys: {keys}:{no}: wait {want!r} is in the line typed at line {typed_no} '
                             '(its echo would satisfy it: split the marker, see keyslint.py)')
    deadline = time.time() + float(sys.argv[4] if len(sys.argv) > 4 else 30)
    s = connect(mon, deadline)
    qmp_path = sys.argv[5] if len(sys.argv) > 5 else None
    qmp, screen = None, None

    def dump(path):
        if os.path.exists(path):
            os.remove(path)
        if os.environ.get('QEMU_DISPLAY') == 'egl-headless':  # a screen only VNC can read (W61-S04)
            vnc.shot(os.environ['SMOKE_VNC'], path)
            return
        s.sendall(f'screendump {path}\n'.encode())
        wait_for_file(path, deadline)

    def press(name):
        s.sendall(f'sendkey {name} {HOLD_MS}'.rstrip().encode() + b'\n')
        time.sleep(KEY_DELAY_S)

    def type_line(text):
        for ch in text:
            press(key_name(ch))

    def say(msg):
        print(msg, file=sys.stderr, flush=True)

    with open(keys) as f:
        checked = echocheck.checked_lines(f.readlines())
    try:
        cursor = 0
        with open(keys) as f:
            for no, raw in enumerate(f, 1):
                line = raw.rstrip('\n')
                if not line.strip() or line.lstrip().startswith('#'):
                    continue
                op, _, arg = line.partition(' ')
                if op == 'wait':
                    cursor = wait_for(log, arg, deadline, cursor)
                elif op == 'type' and no in checked:   # W32-S03: Enter only once the line is in
                    echocheck.type_checked(log, arg, no, type_line, press, say)
                elif op == 'type':
                    type_line(arg)
                elif op == 'key':
                    name, _, times = arg.partition(' ')
                    for _ in range(int(times or 1)):
                        press(name)
                elif op == 'mouse':
                    # QEMU's PS/2 queue holds a few packets of at most 127 each;
                    # motion that does not fit waits until the next input event and
                    # merges with it. So a long move goes in steps the queue takes,
                    # each given time to drain (W15-S04: -2000 then +530 arrived
                    # as one net move).
                    dx, dy = (int(v) for v in arg.split())
                    while dx or dy:
                        sx = max(-MOUSE_STEP, min(MOUSE_STEP, dx))
                        sy = max(-MOUSE_STEP, min(MOUSE_STEP, dy))
                        s.sendall(f'mouse_move {sx} {sy}\n'.encode())
                        dx, dy = dx - sx, dy - sy
                        time.sleep(MOUSE_DELAY_S)
                elif op == 'click':
                    for state in (BUTTONS[arg], 0):
                        s.sendall(f'mouse_button {state}\n'.encode())
                        time.sleep(0.1)
                elif op in ('press', 'release'):   # hold a button across mouse steps (a drag)
                    state = BUTTONS[arg] if op == 'press' else 0
                    s.sendall(f'mouse_button {state}\n'.encode())
                    time.sleep(0.1)
                elif op == 'screen':
                    screen = tuple(int(v) for v in arg.split())
                elif op == 'abs':
                    if screen is None or qmp_path is None:
                        raise SystemExit('sendkeys: abs needs a screen step and a QMP socket')
                    if qmp is None:
                        qmp = QMP(qmp_path, deadline)
                    x, y = (int(v) for v in arg.split())
                    qmp.call('input-send-event', {'events': [
                        {'type': 'abs', 'data': {'axis': 'x', 'value': abs_value(x, screen[0])}},
                        {'type': 'abs', 'data': {'axis': 'y', 'value': abs_value(y, screen[1])}}]})
                    time.sleep(ABS_DELAY_S)
                elif op == 'monitor':
                    s.sendall(f'{arg}\n'.encode())
                    time.sleep(0.5)
                elif op == 'sleep':
                    time.sleep(float(arg))
                elif op in ('screendump', 'cursor'):
                    # E32.F01: build/x.ppm lands in the job's own folder under
                    # tests/parallel.py (checkscreen.py reads it there)
                    out = os.environ.get('SMOKE_OUT')
                    if out and arg.startswith('build/'):
                        arg = os.path.join(out, arg[len('build/'):])
                    if op == 'cursor':  # the card's own pointer (W61-S05)
                        say(f"sendkeys: a pointer of {vnc.cursor(os.environ['SMOKE_VNC'], arg)} pixels")
                        continue
                    dump(os.path.abspath(arg))
                elif op == 'waitpixel':
                    x, y, want = arg.split()
                    probe = os.path.abspath(log + '.probe.ppm')
                    while True:
                        dump(probe)
                        if pixel(probe, int(x), int(y)) == want.lower():
                            break
                        if time.time() > deadline:
                            raise SystemExit(f'sendkeys: pixel ({x},{y}) never became {want}')
                        time.sleep(0.2)
                elif op == 'keyuntil':
                    name, rest = arg.split(None, 1)
                    probe = os.path.abspath(log + '.probe.ppm')
                    next_press = 0.0
                    while True:
                        if time.time() >= next_press:
                            press(name)  # again if the guest never answered (a key lost)
                            next_press = time.time() + KEYUNTIL_RETRY_S
                        if rest.startswith('text '):  # text in the serial log, after the last wait
                            with open(log, 'rb') as f:
                                i = f.read().find(rest[5:].encode(), cursor)
                            if i >= 0:
                                cursor = i + len(rest) - 5
                                break
                        else:
                            x, y, want = rest.split()
                            dump(probe)
                            if pixel(probe, int(x), int(y)) == want.lower():
                                break
                        if time.time() > deadline:
                            raise SystemExit(f'sendkeys: {name} never brought {rest}')
                        time.sleep(0.2)
                else:
                    raise SystemExit(f'sendkeys: unknown step {line!r}')
        s.close()
    except SystemExit as e:
        # W20-S01: before giving up, ask the kernel what everyone is doing
        # (SysRq prints every process and thread to the serial log)
        # and keep the screen, where typing into X shows (BUG-0332)
        s.sendall(f'screendump {os.path.abspath(log)}.last.ppm\n'.encode())
        s.sendall(b'sendkey alt-sysrq\n')  # plain sysrq is PrintScreen's sequence; Alt+SysRq is 0x54
        time.sleep(DUMP_WAIT_S)
        if isinstance(e, Failed):
            s.sendall(b'quit\n')  # W31-S06: smoke.sh then reports the line at once
        raise


if __name__ == '__main__':
    main()
