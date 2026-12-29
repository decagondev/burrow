#!/bin/sh
# session.sh - what make wireguard-smoke does as root on Burrow (W56-S05):
# a split tunnel, then a full one with DNS, from the files the host's peer
# wrote beside this script; each `down` must leave the addresses, routes and
# resolv.conf as they were, and so must an `up` that fails.
# Prints one line per thing proven; stops at the first that is not.
# Docs: docs/06-guides/NETWORKING.md.
HERE="$(dirname "$0")"
PATH="/opt/net/bin:$PATH"
fail() { echo "wireguard: FAIL $*"; ip addr; ip route; cat /etc/resolv.conf; wg show; exit 1; }
state() { ip addr; ip route; ip -6 route; cat /etc/resolv.conf; }
page() { curl -s -m 20 "$1" | grep -q "^through-the-tunnel to $2" || fail "no page at $1"; }
speed() { # <url> <what>: 64 MB in, 64 MB out
  down="$(curl -s -m 200 -o /dev/null -w '%{speed_download}' "$1/zeros")" || fail "the download $2"
  up="$(head -c 67108864 /dev/zero | curl -s -m 200 -o /dev/null -w '%{speed_upload}' -T - "$1/sink")" || fail "the upload $2"
  echo "wireguard: $2 $(mbit "$down") Mbit/s in, $(mbit "$up") Mbit/s out"
}
mbit() { awk "BEGIN { printf \"%d\", $1 * 8 / 1000000 }"; }

mkdir -p /etc/wireguard
cp "$HERE/split.conf" "$HERE/full.conf" /etc/wireguard/
chmod 600 /etc/wireguard/*.conf
endpoint="$(sed -n 's/^Endpoint = \(.*\):.*/\1/p' /etc/wireguard/full.conf)"
state > /tmp/before
way="$(ip route get "$endpoint")"

speed "http://10.0.2.2:$(sed -n 's/^Endpoint = .*://p' /etc/wireguard/full.conf)" "beside it"

wg-quick up split || fail "split did not come up"
ping -c 3 -W 5 10.77.0.1 | tee /tmp/ping || fail "no ping"
grep -q ' 0% packet loss' /tmp/ping || fail "the tunnel was up late"
ping -c 3 -W 5 fd77::1 | tee /tmp/ping || fail "no ping over IPv6"
grep -q 'seq=1 ttl=64 ' /tmp/ping || fail "no ping over IPv6 with its hop limit (BUG-0287)"
page http://10.77.0.1/ 10.77.0.1
page "http://[fd77::1]/" "\[fd77::1\]"
wg show split latest-handshakes | grep -q '[1-9][0-9]*$' || fail "no handshake"
wg-quick up split 2>/dev/null && fail "up twice"
echo "wireguard: a split tunnel, IPv4 and IPv6"
wg-quick down split || fail "split did not go down"
state > /tmp/after
cmp /tmp/before /tmp/after || { diff /tmp/before /tmp/after; fail "split left something"; }
echo "wireguard: down left all as it was"

wg-quick up full || fail "full did not come up"
page http://198.51.100.7/ 198.51.100.7
page http://secret.test/ secret.test
page "http://[2001:db8::7]/" "\[2001:db8::7\]"
[ "$(ip route get "$endpoint" | grep -o 'via [^ ]* dev [^ ]*')" = "$(echo "$way" | grep -o 'via [^ ]* dev [^ ]*')" ] || fail "the endpoint's route went into the tunnel"
echo "wireguard: a full tunnel with its DNS"
speed http://10.77.0.1 "in the tunnel"
wg-quick down full || fail "full did not go down"
state > /tmp/after
cmp /tmp/before /tmp/after || { diff /tmp/before /tmp/after; fail "full left something"; }

sed 's/^Address = .*/Address = 10.77.0.2\/99/' /etc/wireguard/full.conf > /etc/wireguard/bad.conf
chmod 600 /etc/wireguard/bad.conf
wg-quick up bad 2>/dev/null && fail "a bad address was taken"
state > /tmp/after
cmp /tmp/before /tmp/after || fail "a failed up left something"
wg-quick strip full | grep -q -i '^address\|^dns\|^mtu' && fail "strip kept wg-quick's keys"
echo "wireguard: a full tunnel down and a failed one left all as it was"
echo "wireguard: session done"
