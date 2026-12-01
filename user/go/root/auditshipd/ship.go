// ship.go - the connection (W37-S05): RFC 5424 messages (facility
// log audit, severity info; MSGID audit for a log line, anchor or gap),
// each framed by its length as RFC 5425 says, over TLS to the collector.
// Every record goes into a window first; a new connection writes the
// whole window again, since TLS cannot say what the last one delivered,
// and the window keeps the last 4 MiB. The cursor kept on the disk is
// the last line to leave the window (BUG-0135: a written line may never
// have arrived, and a stop before the next connection would skip it).
// Never sends without the collector's certificate checked.
package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"time"
)

const (
	windowBytes = 4 << 20
	priAudit    = 13*8 + 6 // facility 13 (log audit), severity 6 (info)
)

type record struct {
	msgid, msg, mac string
}

type shipper struct {
	c        config
	tls      *tls.Config
	host     string
	conn     *tls.Conn
	window   []record
	size     int
	sent     int // window records written on this connection
	backoff  time.Duration
	retryAt  time.Time
	shipped  int    // log lines queued since the start
	lastMac  string // the last line queued
	lastHash string
	sentMac  string // the last line written
	baseMac  string // the last line out of the window: what the cursor may say (BUG-0135)
}

func newShipper(c config) (*shipper, error) {
	pem, err := os.ReadFile(c.ca)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s: no certificate", c.ca)
	}
	host, _ := os.Hostname()
	return &shipper{c: c, tls: &tls.Config{RootCAs: pool, ServerName: c.name, MinVersion: tls.VersionTLS12}, host: host, backoff: time.Second}, nil
}

func (s *shipper) queue(msgid, msg string) { s.add(record{msgid: msgid, msg: msg}) }

func (s *shipper) queueLines(lines [][]byte) {
	for _, l := range lines {
		s.after(l)
		s.shipped++
		s.add(record{msgid: "audit", msg: string(l), mac: s.lastMac})
	}
}

// after makes l the last line an anchor names (the cursor's at a start).
func (s *shipper) after(l []byte) {
	h := sha256.Sum256(l)
	s.lastMac, s.lastHash = macOf(l), hex.EncodeToString(h[:])
}

func (s *shipper) add(r record) {
	s.window = append(s.window, r)
	s.size += len(r.msg)
	for s.size > windowBytes && s.sent > 0 { // only what was written may go
		s.size -= len(s.window[0].msg)
		if s.window[0].mac != "" {
			s.baseMac = s.window[0].mac
		}
		s.window = s.window[1:]
		s.sent--
	}
}

func (s *shipper) pending() int { return len(s.window) - s.sent }

// anchor records how far the log goes: the host keeps it.
func (s *shipper) anchor() {
	s.queue("anchor", fmt.Sprintf(`{"hash":%q,"lines":%d,"mac":%q,"time":%d}`,
		s.lastHash, s.shipped, s.lastMac, time.Now().UnixNano()))
}

func (s *shipper) frame(r record) []byte {
	msg := fmt.Sprintf("<%d>1 %s %s auditshipd %d %s - %s", priAudit,
		time.Now().UTC().Format("2006-01-02T15:04:05.000000Z"), s.host, os.Getpid(), r.msgid, r.msg)
	return []byte(fmt.Sprintf("%d %s", len(msg), msg))
}

// flush writes what this connection has not, connecting first if need be.
func (s *shipper) flush() {
	if s.pending() == 0 {
		return
	}
	if s.conn == nil && !s.connect() {
		return
	}
	for s.sent < len(s.window) {
		r := s.window[s.sent]
		s.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := s.conn.Write(s.frame(r)); err != nil {
			say("lost the connection: %v; %d records to send again", err, len(s.window))
			s.conn.Close()
			s.conn, s.sent = nil, 0
			return
		}
		s.sent++
		if r.mac != "" {
			s.sentMac = r.mac
		}
	}
}

func (s *shipper) connect() bool {
	if time.Now().Before(s.retryAt) {
		return false
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(d, "tcp", s.c.server, s.tls)
	if err != nil {
		say("connect %s: %v", s.c.server, err)
		s.retryAt = time.Now().Add(s.backoff)
		s.backoff = min(2*s.backoff, 10*time.Second)
		return false
	}
	say("connected to %s (%s), %d records to send", s.c.server, s.c.name, len(s.window))
	s.conn, s.sent, s.backoff = conn, 0, time.Second
	return true
}

// close ends the connection with TLS's close_notify.
func (s *shipper) close() error {
	if s.conn == nil {
		return nil
	}
	err := s.conn.Close()
	s.conn = nil
	return err
}
