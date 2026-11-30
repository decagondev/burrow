#!/usr/bin/env python3
"""mesa-budgets.py - OpenGL in software on Burrow (W40-S05, make mesa-bench):
the last glxgears frame rate on Burrow (llvmpipe on every CPU of the
guest, drawn into Xorg's framebuffer) against the same build's on the
host's Xvfb. Under KVM Burrow keeps at least a quarter of the host's rate
(W40-S05 measured 280 frames a second against about 700 on four CPUs);
under TCG at least 5 frames a second. Prints MESA BENCH lines.
Usage: mesa-budgets.py <host.log> <smoke-mesa-bench.log> [accel]
Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S05)."""
import re
import sys

SHARE = {'kvm': 0.25}
FLOOR_FPS = 5.0


def last_fps(path):
    m = re.findall(r'frames in [0-9.]+ seconds = +([0-9.]+) FPS', open(path, errors='replace').read())
    return float(m[-1]) if m else None


host, burrow = last_fps(sys.argv[1]), last_fps(sys.argv[2])
accel = sys.argv[3] if len(sys.argv) > 3 else 'tcg'
print('MESA BENCH      glxgears: host %s fps, Burrow %s fps (%s)' % (host, burrow, accel))
if host is None or burrow is None:
    sys.exit('MESA BENCH FAIL: a frame rate is missing')
want = max(FLOOR_FPS, host * SHARE.get(accel, 0))
ok = burrow >= want
print('MESA BENCH %s Burrow at %.0f fps, wants %.0f or more' % ('ok   ' if ok else 'MISS ', burrow, want))
sys.exit(0 if ok else 1)
