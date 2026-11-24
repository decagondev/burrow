# npm-serve.sh - sourced by node-npm.sh and node-demo.sh (W31-S05, S06):
# npm_serve <build-dir> <work-dir> fills <work-dir>/npm-registry with the
# tarballs scripts/npm-packages.sh pinned and burrow-addon (tests/node/addon,
# packed with the build's own npm), starts tests/smoke/npm-registry.py on a
# free loopback port and waits until it listens. It sets NPM_PORT (as
# Burrow reaches it: http://host:$NPM_PORT), NPM_REG (the directory) and
# NPM_SERVER (the server's pid, for the caller's trap). npm_served <log>
# fails unless the registry served every tarball. Needs ports.sh sourced
# first. Never writes outside <work-dir>.
npm_serve() {
  local b="$1" w="$2"
  NPM_REG="$w/npm-registry"
  rm -rf "$NPM_REG" && mkdir -p "$NPM_REG"
  cp "${NPM_CACHE:-$HOME/.cache/burrow-node/npm}"/*.tgz "$NPM_REG"/
  "$b/node-root/bin/npm" pack --silent --pack-destination "$NPM_REG" tests/node/addon > /dev/null
  NPM_PORT=$(free_port)
  python3 tests/smoke/npm-registry.py "$NPM_PORT" "$NPM_REG" "http://host:$NPM_PORT" > "$w/npm-registry.log" 2>&1 &
  NPM_SERVER=$!
  for _ in $(seq 100); do
    python3 -c "import socket; socket.create_connection(('127.0.0.1', $NPM_PORT))" 2>/dev/null && return 0
    sleep 0.1
  done
  echo "npm-serve: the registry never listened on $NPM_PORT"
  return 1
}

npm_served() {
  local t
  for t in "$NPM_REG"/*.tgz; do
    grep -q "GET /[^ ]*/-/$(basename "$t") HTTP/1.1\" 200" "$1" \
      || { echo "the registry never served $(basename "$t")"; return 1; }
  done
}
