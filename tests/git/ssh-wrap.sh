#!/bin/sh
# ssh-wrap.sh - git's GIT_SSH for remote.sh (W34-S02): dropbear's dbclient
# with the test key, user and port from the environment, so git's "simple"
# ssh variant (host and command only) reaches a server on another port.
# Never checks the server's host key (-y -y): the server is the test's own,
# on the host's loopback. Copied into place and made executable by the
# caller (the GITTESTS disk keeps no modes).
#
# Environment: GIT_TEST_KEY (dropbear key file), GIT_TEST_USER,
# GIT_TEST_PORT, GIT_DBCLIENT (default: dbclient in PATH).
exec "${GIT_DBCLIENT:-dbclient}" -y -y -q -i "$GIT_TEST_KEY" -l "$GIT_TEST_USER" -p "$GIT_TEST_PORT" "$@"
