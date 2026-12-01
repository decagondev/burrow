// Command auditshipd ships Burrow's stored audit log to a collector on
// another machine (W37-S05): every line of /var/log/audit/audit.log (and
// the rotated files before it), as the kernel chained it, in RFC 5424
// syslog frames over RFC 5425 TLS, checked against the collector's CA. It
// keeps its place (the mac of the last line it sent) in a cursor file on
// the root, so a restart goes on from there; after a lost connection it
// resends what it sent on the lost one (up to 4 MiB), which the collector
// drops by mac. Every minute and when it stops it sends an anchor: how
// many lines and the last one's mac and hash, so the collector holds
// what root on Burrow cannot take back. It never writes the audit log.
//
// Usage: auditshipd [-c /etc/audit/auditshipd.conf] [-anchor 60s]
//
// The configuration is key=value lines: server (host:port), ca (a PEM
// file), name (the server's name in its certificate; default the host
// of server), cursor (default /var/lib/auditshipd/cursor), dir (default
// /var/log/audit). Docs: docs/04-plan/waves/WAVE-37-audit.md.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type config struct {
	server, ca, name, cursor, dir string
}

func readConfig(path string) (config, error) {
	c := config{cursor: "/var/lib/auditshipd/cursor", dir: "/var/log/audit"}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("%s: not key=value: %q", path, line)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "server":
			c.server = v
		case "ca":
			c.ca = v
		case "name":
			c.name = v
		case "cursor":
			c.cursor = v
		case "dir":
			c.dir = v
		default:
			return c, fmt.Errorf("%s: unknown key %q", path, k)
		}
	}
	if c.server == "" || c.ca == "" {
		return c, fmt.Errorf("%s: server and ca are needed", path)
	}
	if c.name == "" {
		c.name, _, _ = net.SplitHostPort(c.server)
	}
	return c, sc.Err()
}

func say(f string, a ...any) { fmt.Fprintf(os.Stderr, "auditshipd: "+f+"\n", a...) }

func main() {
	conf := flag.String("c", "/etc/audit/auditshipd.conf", "the configuration file")
	every := flag.Duration("anchor", time.Minute, "how often to send an anchor")
	flag.Parse()
	c, err := readConfig(*conf)
	if err != nil {
		say("%v", err)
		os.Exit(2)
	}
	sh, err := newShipper(c)
	if err != nil {
		say("%v", err)
		os.Exit(2)
	}
	cursor := readCursor(c.cursor)
	sh.baseMac = cursor
	t := &tailer{dir: c.dir}
	backlog, at, found, err := t.start(cursor)
	if err != nil {
		say("%v", err)
		os.Exit(1)
	}
	if cursor != "" && !found {
		say("the cursor's line is no longer in %s: shipping from its oldest line", c.dir)
		sh.queue("gap", fmt.Sprintf(`{"cursor":%q}`, cursor))
	}
	if at != nil {
		sh.after(at)
	}
	say("%d lines to ship after the cursor, to %s", len(backlog), c.server)
	sh.queueLines(backlog)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	run(sh, t, c, *every, stop)
}

// run ships new lines every 200 ms until a signal, then sends an anchor,
// closes the connection cleanly and keeps the cursor.
func run(sh *shipper, t *tailer, c config, every time.Duration, stop chan os.Signal) {
	tick := time.NewTicker(200 * time.Millisecond)
	anchor := time.NewTicker(every)
	saved := sh.baseMac
	for {
		select {
		case <-stop:
			lines, _ := t.poll()
			sh.queueLines(lines)
			sh.anchor()
			sh.flush()
			open := sh.conn != nil
			at := sh.sentMac // a clean close after every record: past them all
			if err := sh.close(); err != nil || sh.pending() > 0 || !open {
				say("stopping with %d records not delivered: %v", sh.pending(), err)
				at = sh.baseMac // BUG-0135: the window goes again from here
			}
			writeCursor(c.cursor, at)
			say("stopped after %d lines", sh.shipped)
			os.Exit(0)
		case <-anchor.C:
			sh.anchor()
		case <-tick.C:
			lines, err := t.poll()
			if err != nil {
				say("%v", err)
			}
			sh.queueLines(lines)
		}
		sh.flush()
		if sh.baseMac != saved { // BUG-0135: never past the window a new connection sends again
			writeCursor(c.cursor, sh.baseMac)
			saved = sh.baseMac
		}
	}
}

func readCursor(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// writeCursor keeps mac by a rename, so a crash leaves the old or the new.
func writeCursor(path, mac string) {
	if mac == "" {
		return
	}
	if i := strings.LastIndexByte(path, '/'); i > 0 {
		os.MkdirAll(path[:i], 0o700)
	}
	tmp := path + ".new"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err == nil {
		_, err = f.WriteString(mac + "\n")
		if err == nil {
			err = f.Sync()
		}
		f.Close()
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		say("cursor: %v", err)
	}
}
