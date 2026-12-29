# services.sh - services a command turns on and off (W56), sourced by
# remote-desktop and printing: one svc file each, in /etc/svc, where svc
# starts it at every boot. On an image that boots without kargs svc the
# files go to /run/svc.d and a svc of our own runs only those, not
# /etc/svc's (ssh, httpd: not asked for); it is gone at the next boot, as
# /run is. The caller has die(). Never sourced by a service itself.
# Docs: docs/06-guides/SANDBOXING.md.
OWN=/run/svc.d
CONF=/etc/svc
[ ! -d "$OWN" ] || CONF="$OWN"

supervisor() { # sees to it that some svc runs
  svc status > /dev/null 2>&1 && return
  mkdir -p "$OWN" && CONF="$OWN"
  SVC_DIR="$OWN" setsid svc daemon < /dev/null > "$OWN/log" 2>&1 & # where no syslogd takes the services' lines
  for _ in 1 2 3 4 5 6 7 8 9 10; do sleep 0.5; svc status > /dev/null 2>&1 && return; done
  die "svc did not start"
}

supervisor_off() { # ends our own svc once it has no service left
  [ "$CONF" = "$OWN" ] || return 0
  for f in "$OWN"/*.conf; do [ ! -f "$f" ] || return 0; done
  pkill -f "^svc daemon"
  rm -r "${OWN:?}"
}

until_restart() {
  [ "$CONF" = /etc/svc ] || echo "until this machine restarts: its image has no svc at boot"
}

service() { # <name>, its file on the standard input: writes and starts it
  { echo "# written by ${0##*/}; ${0##*/} off removes it"; cat; } > "$CONF/$1.conf"
  svc restart "$1" > /dev/null || die "svc did not start $1"
}

remove() { # <name>
  [ -f "$CONF/$1.conf" ] || return 0
  svc stop "$1" > /dev/null
  rm -f "${CONF:?}/${1:?}.conf"
  svc start "$1" > /dev/null 2>&1 # svc forgets a service whose file is gone
}
