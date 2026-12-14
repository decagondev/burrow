#!/bin/sh
# run-as-host.sh - starts run-tests.sh on Burrow with the host's limit on
# open files (W48-S05). .NET raises its soft RLIMIT_NOFILE to the hard one
# at start; the host's hard limit is 1048576 (systemd's), Burrow's is
# Linux's own default of 4096, and the sockets tests that open thousands
# of sockets ran out there and nowhere else. Only root may raise a hard
# limit, so tests/smoke/keys/dotnet-tests.keys runs this through su as
# root; it raises the limit and runs the tests as burrow again. The
# arguments come from the DOTNETRUN disk this script is on.
# Never runs a test as root.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S05).
set -eu
D=$(dirname "$0")
ulimit -n 1048576
exec su burrow -c "sh $D/run-tests.sh /opt/dotnet /opt/dotnet-tests /home/burrow/dt $(cat "$D/conc") '$(cat "$D/part")' $(cat "$D/limit") > /home/burrow/dt.out 2>&1"
