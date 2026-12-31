package main

// exec.go - `exec [--process F | ID ARGS...] [--detach] [--pid-file F]
// [--console-socket S] [--tty] [--cwd D] [--env K=V].. [--user U[:G]]
// [--cap C].. [--no-new-privs] [--preserve-fds N] ID`: a new process in a
// running container. The runtime joins the init's namespaces but the
// mount one (pid's reaches only children), starts this program's -exec
// with the process on a pipe, puts it in the container's cgroup, and the
// child joins the mount namespace and becomes the process (process.go)
// under the container's seccomp profile. With --detach the runtime
// returns once the program runs (conmon, its subreaper, waits for it);
// without, it waits and exits with the program's status. Burrow's
// namespaces belong to a process, not a thread, so a Go program may join
// them. Never enters a container that has stopped.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"burrow/user/go/root/burrow-oci/spec"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

type execOpts struct {
	process, pidFile, console, cwd, user string
	detach, tty, nnp                     bool
	env, caps                            multi
	preserve                             int
}

func parseExec(args []string) (execOpts, []string, error) {
	var e execOpts
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	fs.StringVar(&e.process, "process", "", "process.json")
	fs.StringVar(&e.process, "p", "", "process.json")
	fs.BoolVar(&e.detach, "detach", false, "return once it runs")
	fs.BoolVar(&e.detach, "d", false, "return once it runs")
	fs.StringVar(&e.pidFile, "pid-file", "", "where its pid goes")
	fs.StringVar(&e.console, "console-socket", "", "the terminal master's socket")
	fs.BoolVar(&e.tty, "tty", false, "a terminal")
	fs.BoolVar(&e.tty, "t", false, "a terminal")
	fs.StringVar(&e.cwd, "cwd", "", "working directory")
	fs.Var(&e.env, "env", "K=V")
	fs.Var(&e.env, "e", "K=V")
	fs.StringVar(&e.user, "user", "", "UID[:GID]")
	fs.StringVar(&e.user, "u", "", "UID[:GID]")
	fs.Var(&e.caps, "cap", "an added capability")
	fs.BoolVar(&e.nnp, "no-new-privs", false, "no_new_privs")
	fs.IntVar(&e.preserve, "preserve-fds", 0, "descriptors from 3 passed on")
	fs.String("process-label", "", "ignored: no SELinux")
	fs.String("apparmor", "", "ignored: no AppArmor")
	if err := fs.Parse(args); err != nil {
		return e, nil, err
	}
	if fs.NArg() < 1 || e.process == "" && fs.NArg() < 2 {
		return e, nil, fmt.Errorf("exec: want an id and a command, or --process")
	}
	return e, fs.Args(), nil
}

// execProcess is the process to run: process.json, or the container's
// own with the command line's changes.
func execProcess(e execOpts, cfg *spec.Spec, args []string) (*spec.Process, error) {
	if e.process != "" {
		b, err := os.ReadFile(e.process)
		if err != nil {
			return nil, err
		}
		return spec.ParseProcess(b)
	}
	if cfg.Process == nil {
		return nil, fmt.Errorf("the config has no process: give --process")
	}
	p := *cfg.Process
	p.Args, p.Terminal, p.NoNewPrivileges = args, e.tty, p.NoNewPrivileges || e.nnp
	p.Env = append(append([]string{}, p.Env...), e.env...)
	if e.cwd != "" {
		p.Cwd = e.cwd
	}
	if e.user != "" {
		u, g, _ := strings.Cut(e.user, ":")
		uid, err1 := strconv.ParseUint(u, 10, 32)
		gid, err2 := strconv.ParseUint(g, 10, 32)
		if err1 != nil || g != "" && err2 != nil {
			return nil, fmt.Errorf("--user %q: want UID[:GID]", e.user)
		}
		p.User = spec.User{UID: uint32(uid), GID: uint32(gid)}
	}
	if len(e.caps) > 0 && p.Capabilities != nil {
		c := *p.Capabilities
		c.Bounding = append(append([]string{}, c.Bounding...), e.caps...)
		c.Effective = append(append([]string{}, c.Effective...), e.caps...)
		c.Permitted = append(append([]string{}, c.Permitted...), e.caps...)
		p.Capabilities = &c
	}
	return &p, spec.CheckProcess(&p)
}

func (o options) exec(args []string) (int, error) {
	e, rest, err := parseExec(args)
	if err != nil {
		return 1, err
	}
	s, err := o.load(rest[0])
	if err != nil {
		return 1, err
	}
	if st := o.status(s); st != spec.Running && st != spec.Created {
		return 1, fmt.Errorf("cannot exec in a container that is %s", st)
	}
	cfg, err := loadBundle(s.Bundle)
	if err != nil {
		return 1, err
	}
	p, err := execProcess(e, cfg, rest[1:])
	if err != nil {
		return 1, err
	}
	for _, kind := range []string{"ipc", "uts", "network", "cgroup", "pid"} {
		if cfg.Linux.Has(kind) {
			if err := setns(fmt.Sprintf("/proc/%d/ns/%s", s.Pid, spec.NSFile[kind]), 0); err != nil {
				return 1, err
			}
		}
	}
	return o.runExec(e, s, p, cfg.Linux.Has("user"), keepGroups(cfg))
}

// runExec starts -exec, places it, hands it the process and waits for
// its execve (the ready pipe closes empty) or its error.
func (o options) runExec(e execOpts, s *spec.State, p *spec.Process, user, keep bool) (int, error) {
	goR, goW, _ := os.Pipe()
	readyR, readyW, _ := os.Pipe()
	cmd, err := execCommand(s, e, user, keep)
	if err != nil {
		return 1, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	for fd := 3; fd < 3+e.preserve; fd++ {
		cmd.ExtraFiles = append(cmd.ExtraFiles, os.NewFile(uintptr(fd), "preserved"))
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, goR, readyW)
	if err := cmd.Start(); err != nil {
		return 1, err
	}
	goR.Close()
	readyW.Close()
	if err := place(s.Cgroup, cmd.Process.Pid); err != nil {
		cmd.Process.Kill()
		return 1, err
	}
	json.NewEncoder(goW).Encode(p)
	goW.Close()
	msg, _ := io.ReadAll(readyR)
	if len(msg) > 0 {
		cmd.Wait()
		return 1, fmt.Errorf("exec in %s: %s", s.ID, msg)
	}
	if e.pidFile != "" {
		if err := writePidFile(e.pidFile, cmd.Process.Pid); err != nil {
			return 1, err
		}
	}
	if e.detach {
		return 0, nil
	}
	if err := cmd.Wait(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				return 128 + int(ws.Signal()), nil
			}
			return ee.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}

// execMain is `-exec INITPID BUNDLE CONSOLE N`, the child.
func execMain(args []string) int {
	if len(args) != 4 {
		return 70
	}
	n, _ := strconv.Atoi(args[3])
	goF, ready := os.NewFile(uintptr(3+n), "go"), os.NewFile(uintptr(4+n), "ready")
	syscall.CloseOnExec(3 + n)
	syscall.CloseOnExec(4 + n)
	report := func(err error) int {
		ready.WriteString(err.Error())
		return 1
	}
	var p spec.Process
	if err := json.NewDecoder(goF).Decode(&p); err != nil {
		return report(fmt.Errorf("the process: %v", err))
	}
	cfg, err := loadBundle(args[1])
	if err != nil {
		return report(err)
	}
	caps, _ := spec.ProcessCaps(p.Capabilities)
	prog, err := compileSeccomp(cfg.Linux.Seccomp, caps)
	if err != nil {
		return report(fmt.Errorf("seccomp: %v", err))
	}
	if p.Terminal {
		slave, err := openConsole(args[2], p.ConsoleSize)
		if err == nil {
			err = takeConsole(slave)
		}
		if err != nil {
			return report(err)
		}
	}
	if err := setns("/proc/"+args[0]+"/ns/mnt", 0); err != nil {
		return report(err)
	}
	return report(finish(&p, prog, keepGroups(cfg)))
}
