package main

// sup.go - the supervisor (W38-S06): every service from /etc/svc started
// in Order, each by forking `svc -launch <name>` in a session of its own
// with its stdout and stderr on a pipe that logs.go sends to syslog. A
// service that exits is started again by its restart policy, after a
// back-off of 1 s doubling to 30 s (back to 1 s once it ran 10 s); stop
// sends SIGTERM, then SIGKILL after 5 s, and keeps it down until start.
// Never runs a service's program itself, and never as anything but root.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	backoffFirst = time.Second
	backoffMost  = 30 * time.Second
	ranLong      = 10 * time.Second
	stopGrace    = 5 * time.Second
	upWait       = 2 * time.Second // how long a service's after waits for it
)

// service is one service's state.
type service struct {
	conf     *Conf
	pid      int
	state    string // running, stopped, backoff, failed
	wanted   bool   // up unless stopped by hand or restart says no
	restarts int
	last     string // how it last ended
	backoff  time.Duration
	started  time.Time
	exited   chan struct{} // closed when the running pid has been reaped
}

// Sup holds every service.
type Sup struct {
	mu       sync.Mutex
	services map[string]*service
	self     string // svc's own program, for -launch
	order    []string
}

func NewSup(confs map[string]*Conf, order []string, self string) *Sup {
	s := &Sup{services: map[string]*service{}, self: self, order: order}
	for n, c := range confs {
		s.services[n] = &service{conf: c, state: "stopped", backoff: backoffFirst}
	}
	return s
}

// StartAll starts every service in order, each after the ones it names
// are running (or upWait has passed).
func (s *Sup) StartAll() {
	for _, n := range s.order {
		s.waitFor(s.services[n].conf.After)
		if err := s.Start(n); err != nil {
			fmt.Fprintf(os.Stderr, "svc: %s: %v\n", n, err)
		}
	}
}

func (s *Sup) waitFor(names []string) {
	deadline := time.Now().Add(upWait)
	for _, n := range names {
		for time.Now().Before(deadline) {
			s.mu.Lock()
			sv := s.services[n]
			up := sv == nil || sv.state == "running" // nil: an after that names nothing
			s.mu.Unlock()
			if up {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// Reload reads name's file again (W56-S06), so that start and restart run
// what it says now: a new file is a new service, one that is gone takes
// its stopped service with it.
func (s *Sup) Reload(name string) error {
	if name != filepath.Base(name) {
		return fmt.Errorf("no service %q", name)
	}
	b, err := os.ReadFile(filepath.Join(confDir, name+".conf"))
	s.mu.Lock()
	defer s.mu.Unlock()
	sv, known := s.services[name]
	if os.IsNotExist(err) {
		if known && sv.pid == 0 {
			delete(s.services, name)
			s.order = slices.DeleteFunc(s.order, func(n string) bool { return n == name })
		}
		return fmt.Errorf("no service %q", name)
	}
	if err != nil {
		return err
	}
	c, err := ParseConf(name, string(b))
	switch {
	case err != nil:
		return err
	case known:
		sv.conf = c
	default:
		s.services[name] = &service{conf: c, state: "stopped", backoff: backoffFirst}
		s.order = append(s.order, name)
	}
	return nil
}

// Start starts name if it is not running.
func (s *Sup) Start(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv, ok := s.services[name]
	if !ok {
		return fmt.Errorf("no service %q", name)
	}
	sv.wanted = true
	if sv.state == "running" {
		return nil
	}
	return s.spawnLocked(sv)
}

func (s *Sup) spawnLocked(sv *service) error {
	if p := sv.conf.Missing(); p != "" { // not on this root (dropbear without the NETDATA disk)
		sv.state, sv.last = "absent", "no "+p
		return nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	null, _ := os.Open(os.DevNull)
	attr := &syscall.ProcAttr{
		Dir:   "/",
		Env:   []string{"PATH=/bin:/usr/bin:/sbin:/usr/sbin", "SVC_DIR=" + confDir},
		Files: []uintptr{null.Fd(), w.Fd(), w.Fd()},
		Sys:   &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGKILL}, // dies with svc, which the kernel restarts
	}
	pid, err := syscall.ForkExec(s.self, []string{"svc", "-launch", sv.conf.Name}, attr)
	w.Close()
	null.Close()
	if err != nil {
		r.Close()
		sv.state, sv.last = "failed", err.Error()
		return err
	}
	sv.pid, sv.state, sv.started, sv.exited = pid, "running", time.Now(), make(chan struct{})
	go logLines(sv.conf.Name, r)
	go s.reap(sv, pid, sv.exited)
	return nil
}

// reap waits for pid and decides whether to start it again.
func (s *Sup) reap(sv *service, pid int, exited chan struct{}) {
	var ws syscall.WaitStatus
	for {
		_, err := syscall.Wait4(pid, &ws, 0, nil)
		if err != syscall.EINTR {
			break
		}
	}
	close(exited)
	s.mu.Lock()
	defer s.mu.Unlock()
	sv.pid, sv.last = 0, describe(ws)
	failed := !ws.Exited() || ws.ExitStatus() != 0
	again := sv.wanted && (sv.conf.Restart == "always" || sv.conf.Restart == "on-failure" && failed)
	if !again {
		sv.state = "stopped"
		if failed && sv.wanted {
			sv.state = "failed"
		}
		return
	}
	if time.Since(sv.started) >= ranLong {
		sv.backoff = backoffFirst
	}
	wait := sv.backoff
	sv.backoff = min(2*sv.backoff, backoffMost)
	sv.state = "backoff"
	fmt.Fprintf(os.Stderr, "svc: %s %s; again in %v\n", sv.conf.Name, sv.last, wait)
	time.AfterFunc(wait, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if sv.wanted && sv.state == "backoff" {
			sv.restarts++
			if err := s.spawnLocked(sv); err != nil {
				fmt.Fprintf(os.Stderr, "svc: %s: %v\n", sv.conf.Name, err)
			}
		}
	})
}

func describe(ws syscall.WaitStatus) string {
	switch {
	case ws.Exited():
		return fmt.Sprintf("exited %d", ws.ExitStatus())
	case ws.Signaled():
		return fmt.Sprintf("killed by signal %d", int(ws.Signal()))
	}
	return "ended"
}

// Stop stops name and keeps it down.
func (s *Sup) Stop(name string) error {
	s.mu.Lock()
	sv, ok := s.services[name]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("no service %q", name)
	}
	sv.wanted = false
	pid, exited := sv.pid, sv.exited
	if sv.state == "backoff" {
		sv.state = "stopped"
	}
	s.mu.Unlock()
	if pid == 0 {
		return nil
	}
	syscall.Kill(-pid, syscall.SIGTERM) // its session's group: the service and what it forked
	select {
	case <-exited:
	case <-time.After(stopGrace):
		syscall.Kill(-pid, syscall.SIGKILL)
		<-exited
	}
	return nil
}

// Status lists name, or every service, one line each.
func (s *Sup) Status(name string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := s.order
	if name != "" {
		if _, ok := s.services[name]; !ok {
			return nil, fmt.Errorf("no service %q", name)
		}
		names = []string{name}
	}
	var out []string
	for _, n := range names {
		sv := s.services[n]
		line := fmt.Sprintf("%s %s", n, sv.state)
		if sv.pid != 0 {
			line += fmt.Sprintf(" pid %d", sv.pid)
		}
		line += fmt.Sprintf(" restarts %d", sv.restarts)
		if sv.last != "" {
			line += " last " + sv.last
		}
		out = append(out, line)
	}
	return out, nil
}
