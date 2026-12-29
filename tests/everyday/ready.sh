# ready.sh - the M56 demo's first minute (W56-S09), run by burrow, whose
# keyboard is German already: root's password once, then root brings up the
# WireGuard tunnel, turns on printing and the remote desktop, and mounts
# the stick as burrow's. @PORT@ and @PASSWORD@ are filled in by
# tests/smoke/everyday-demo.sh. Docs: WAVE-56-everyday-pieces.md (S09).
mkdir -p stick
exec su -c 'sh /home/burrow/root.sh'
