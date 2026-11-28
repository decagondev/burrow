package main

// logs.go - a service's stdout and stderr to syslogd (W38-S06): each line
// a LOG_DAEMON message tagged with the service's name over /dev/log. Until
// syslogd answers (it may be a service itself, not up yet), lines go to
// svc's own stderr with the name in front, and /dev/log is tried again at
// most every 2 s. Never blocks a service: a line that cannot be sent is
// written to stderr instead.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"bufio"
	"fmt"
	"io"
	"log/syslog"
	"os"
	"time"
)

const redial = 2 * time.Second

func logLines(name string, r io.ReadCloser) {
	defer r.Close()
	var w *syslog.Writer
	var tried time.Time
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64*1024)
	for sc.Scan() {
		line := sc.Text()
		if w == nil && time.Since(tried) >= redial {
			tried = time.Now()
			w, _ = syslog.Dial("", "", syslog.LOG_DAEMON|syslog.LOG_INFO, name)
		}
		if w != nil {
			if err := w.Info(line); err == nil {
				continue
			}
			w.Close()
			w = nil
		}
		fmt.Fprintf(os.Stderr, "%s: %s\n", name, line)
	}
	if w != nil {
		w.Close()
	}
}
