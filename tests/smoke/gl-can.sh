#!/usr/bin/env bash
# gl-can.sh - can QEMU draw for a guest with this machine's OpenGL (W61-S04)?
# It needs the virtio-vga-gl device and a /dev/dri here (CI has none). Three
# seconds of an empty machine say so: still running then is yes.
can=0
timeout 3 "$QEMU" -machine pc -vga none -device virtio-vga-gl -display egl-headless -serial none -monitor none -S 2> /dev/null || can=$?
[ "$can" -eq 124 ]
