package main

// ctl.go - svc's control socket, /run/svc.sock (W38-S06): a client sends
// one line, "status [name]", "start name", "stop name" or "restart name"
// (start and restart read the service's file again, sup.go),
// and reads the answer until svc closes the connection; the last line is
// "ok" or "error: ...". Only root, or a process whose effective set holds
// CAP_SYS_ADMIN, may ask (SO_PEERCRED's pid, its /proc status). Never
// acts on a request it could not check.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const capSysAdmin = 21

var ctlPath = envOr("SVC_SOCK", "/run/svc.sock")

// Serve answers clients on ctlPath until the listener fails.
func (s *Sup) Serve() error {
	os.MkdirAll(filepath.Dir(ctlPath), 0o755)
	os.Remove(ctlPath)
	l, err := net.Listen("unix", ctlPath)
	if err != nil {
		return err
	}
	os.Chmod(ctlPath, 0o666) // anyone may connect; allowed() decides
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go s.answer(c.(*net.UnixConn))
	}
}

func (s *Sup) answer(c *net.UnixConn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	if err := allowed(c); err != nil {
		fmt.Fprintf(c, "error: %v\n", err)
		return
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil && line == "" {
		return
	}
	out, err := s.do(strings.Fields(line))
	for _, l := range out {
		fmt.Fprintln(c, l)
	}
	if err != nil {
		fmt.Fprintf(c, "error: %v\n", err)
		return
	}
	fmt.Fprintln(c, "ok")
}

func (s *Sup) do(f []string) ([]string, error) {
	if len(f) == 0 {
		return nil, fmt.Errorf("empty request")
	}
	name := ""
	if len(f) > 1 {
		name = f[1]
	}
	if f[0] != "status" && name == "" {
		return nil, fmt.Errorf("%s wants a service", f[0])
	}
	switch f[0] {
	case "status":
		return s.Status(name)
	case "start":
		if err := s.Reload(name); err != nil {
			return nil, err
		}
		return s.start(name)
	case "stop":
		return nil, s.Stop(name)
	case "restart":
		if err := s.Reload(name); err != nil {
			return nil, err
		}
		if err := s.Stop(name); err != nil {
			return nil, err
		}
		return s.start(name)
	}
	return nil, fmt.Errorf("unknown request %q", f[0])
}

// start is Start for a client, which is told if the service stays out
// because its program or a needs file is not there (BUG-0310).
func (s *Sup) start(name string) ([]string, error) {
	if err := s.Start(name); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sv := s.services[name]; sv != nil && sv.state == "absent" {
		return []string{fmt.Sprintf("%s absent: %s", name, sv.last)}, nil
	}
	return nil, nil
}

// allowed checks the peer: root, or CAP_SYS_ADMIN in its effective set.
func allowed(c *net.UnixConn) error {
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var cred *syscall.Ucred
	var cerr error
	raw.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if cerr != nil {
		return cerr
	}
	if cred.Uid == 0 {
		return nil
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", cred.Pid))
	if err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(l, "CapEff:"); ok {
				m, err := strconv.ParseUint(strings.TrimSpace(v), 16, 64)
				if err == nil && m&(1<<capSysAdmin) != 0 {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("permission denied: root or CAP_SYS_ADMIN only")
}

// client sends one request and copies the answer; its status is 1 if the
// answer ends in an error.
func client(args []string) int {
	c, err := net.Dial("unix", ctlPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "svc: %v (is svc running?)\n", err)
		return 1
	}
	defer c.Close()
	fmt.Fprintln(c, strings.Join(args, " "))
	b, _ := io.ReadAll(c)
	os.Stdout.Write(b)
	if strings.HasSuffix(string(b), "ok\n") {
		return 0
	}
	return 1
}
