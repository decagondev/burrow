# alpine-web-host.sh - the host's side W60's Firefox parts share, sourced
# by tests/smoke/alpine-<part>-host.sh with $D, $W and $HOMEFILES set: a CA
# and a certificate for 10.0.2.2 signed by it (Firefox takes no CA
# certificate as a server's), tests/smoke/chat-server.py over HTTPS on a
# free loopback port, its lines in $CHATLOG and the files pages send in
# $CHATFILES, and the CA and tests/smoke/alpine-web-lib.sh in burrow's home.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S01).
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=Burrow test CA" \
  -keyout "$D/ca.key" -out "$D/ca.pem" 2> /dev/null
openssl req -newkey rsa:2048 -nodes -subj /CN=10.0.2.2 -keyout "$D/tls.key" -out "$D/tls.csr" 2> /dev/null
printf 'subjectAltName=IP:10.0.2.2\nbasicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\n' > "$D/tls.ext"
openssl x509 -req -in "$D/tls.csr" -CA "$D/ca.pem" -CAkey "$D/ca.key" -CAcreateserial -days 1 \
  -extfile "$D/tls.ext" -out "$D/tls.pem" 2> /dev/null
TP=$(free_port)
CHATLOG="$W/alpine-$PART-server.log"
CHATFILES="$D/chatfiles"
mkdir "$CHATFILES"
python3 tests/smoke/chat-server.py "$TP" "$CHATFILES" "$D/tls.pem" "$D/tls.key" ${CHAT_FLAGS:-} > "$CHATLOG" 2> "$W/alpine-$PART-http.log" &
SERVERS="$SERVERS $!"
sed "s/@TLSPORT@/$TP/g" tests/smoke/alpine-web-lib.sh > "$D/web-lib.sh"
HOMEFILES="$HOMEFILES web-lib.sh ca.pem"
# web_checks NAME...: each check of the page came, and as ok
web_checks() {
  local bad=0 c
  for c in "$@"; do
    grep -q "^check $c ok" "$CHATLOG" || { echo "CHAT FAIL: $c: $(grep "^check $c " "$CHATLOG" || echo never came)"; bad=1; }
  done
  ! grep "^check .* not-ok" "$CHATLOG" || bad=1
  return $bad
}
