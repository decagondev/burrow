#!/bin/sh
# nft.sh - nftables between network namespaces (W41-S06), run the same way
# on the host's Linux (in `unshare -rn`) and on Burrow (in `unshare -n`),
# with the same static nft and busybox, so tests/net/compare.py can want
# Burrow's "nft:" lines to be the host's. This shell's namespace is A, the
# router; B (a client) and C (a web server) are namespaces held by a sleep,
# each joined to A by a veth pair. rules.nft is loaded and listed back,
# round-tripped through `nft -j`; then B's fetches test the verdict map,
# DNAT and masquerade (C's CGI names the address it saw), A's fetch from C
# and C's from A test conntrack's established state, the DNAT rule's
# counter is read, and bad.nft must leave nothing behind. Never touches a
# namespace it did not make.
# Usage: nft.sh BUSYBOX NFT TESTDIR WORKDIR (as root in a new namespace)
# Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S06).
BB=$1 NFT=$2 T=$3 W=$4
say() { echo "nft: $*"; }
fetch="$BB timeout 5 $BB wget -q -O -"

mkdir -p "$W/www/cgi-bin"
echo hello > "$W/www/index.html"
printf '#!/bin/sh\necho "Content-Type: text/plain"\necho\necho "from $REMOTE_ADDR"\n' > "$W/www/cgi-bin/ip"
chmod 755 "$W/www/cgi-bin/ip"

$BB unshare -n $BB sleep 600 & B=$!
$BB unshare -n $BB sleep 600 & C=$!
$BB sleep 1
inB() { $BB nsenter -t $B -n "$@"; }
inC() { $BB nsenter -t $C -n "$@"; }
$BB ip link set lo up
# busybox ip names no peer: the kernel calls them veth0 and veth1, as
# Linux (both made before either moves, or the second would be veth0 again)
$BB ip link add a0 type veth && $BB ip link add a1 type veth
$BB ip link set veth0 netns $B && $BB ip link set veth1 netns $C
$BB ip addr add 10.1.0.1/24 dev a0 && $BB ip link set a0 up
$BB ip addr add 10.2.0.1/24 dev a1 && $BB ip link set a1 up
inB $BB ip link set lo up && inB $BB ip addr add 10.1.0.2/24 dev veth0 && inB $BB ip link set veth0 up
inB $BB ip route add default via 10.1.0.1
inC $BB ip link set lo up && inC $BB ip addr add 10.2.0.2/24 dev veth1 && inC $BB ip link set veth1 up
inC $BB ip route add default via 10.2.0.1
echo 1 > /proc/sys/net/ipv4/ip_forward
say "ip_forward $(cat /proc/sys/net/ipv4/ip_forward)"

# nsenter itself, not the inC function: a function runs in a subshell, and
# killing that would leave httpd running (one was left after every run)
$BB nsenter -t $C -n $BB httpd -f -p 0.0.0.0:80 -h "$W/www" & S1=$!
$BB httpd -f -p 10.1.0.1:8081 -h "$W/www" & S2=$!
$BB httpd -f -p 10.1.0.1:8082 -h "$W/www" & S3=$!
$BB sleep 1

$NFT -f "$T/rules.nft" && say "loaded"
$NFT list ruleset > "$W/list1"
sed 's/^/nft: list: /' "$W/list1"
$NFT -j list ruleset > "$W/rules.json" && $NFT flush ruleset && $NFT -j -f "$W/rules.json" \
	&& $NFT list ruleset > "$W/list2" && cmp -s "$W/list1" "$W/list2" && say "json round trip unchanged"

say "dnat and masquerade: $(inB $fetch http://10.1.0.1:8080/cgi-bin/ip)"
say "vmap 8081: $(inB $fetch http://10.1.0.1:8081/)"
fetch_8082=$(inB $fetch http://10.1.0.1:8082/) || say "vmap 8082: dropped"
say "A to C, established back: $($fetch http://10.2.0.2/)"
inC $fetch http://10.2.0.1:8081/ > /dev/null || say "C to A: dropped"
say "dnat counter: $($NFT list chain ip t pre | $BB grep -o 'packets [0-9]*')"
# how many SYNs C sent before giving up is TCP's timing, not nftables'
n=$($NFT list chain ip t input | $BB grep -o 'packets [0-9]*' | $BB tail -1 | $BB cut -d' ' -f2)
[ "${n:-0}" -gt 0 ] && say "drop counter: counted"

$NFT -f "$T/bad.nft" 2>/dev/null && say "bad batch loaded"
$NFT list table ip bad > /dev/null 2>&1 || say "bad batch: nothing applied"
$NFT list tables | sed 's/^/nft: tables: /'

kill $S1 $S2 $S3 $B $C 2>/dev/null
wait 2>/dev/null
say "done"
