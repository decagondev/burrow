package main

// commands.go - the runtime spec's operations on a made container:
// start (connect to exec.sock, so the init goes on, then the poststart
// hooks), state (the spec's document), kill (a signal to the init, or with
// --all to everything in its cgroup), delete (with --force a live
// container is killed first; the poststop hooks, the cgroup and the state
// go), and list. Never acts on an id that is not under --root.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"text/tabwriter"
	"time"

	"burrow/user/go/root/burrow-oci/spec"
)

func oneID(name string, fs *flag.FlagSet, args []string, extra int) ([]string, error) {
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() < 1 || fs.NArg() > 1+extra {
		return nil, fmt.Errorf("%s: want a container id", name)
	}
	return fs.Args(), nil
}

func (o options) start(args []string) error {
	a, err := oneID("start", flag.NewFlagSet("start", flag.ContinueOnError), args, 0)
	if err != nil {
		return err
	}
	s, err := o.load(a[0])
	if err != nil {
		return err
	}
	if st := o.status(s); st != spec.Created {
		return fmt.Errorf("cannot start a container that is %s", st)
	}
	if s.NoProcess {
		return fmt.Errorf("cannot start %s: its config has no process", s.ID)
	}
	sock := filepath.Join(o.dir(s.ID), fifoName)
	c, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return fmt.Errorf("start %s: %v", s.ID, err)
	}
	c.SetReadDeadline(time.Now().Add(60 * time.Second))
	b, err := io.ReadAll(c) // "0", then EOF when the init's execve closes it
	c.Close()
	if len(b) == 0 || b[0] != '0' {
		return fmt.Errorf("start %s: the init did not answer (%v)", s.ID, err)
	}
	if len(b) > 1 { // the process could not be run: the container stops, start succeeded (runc's way)
		o.logf("warning", "start %s: %s", s.ID, b[1:])
	}
	if s.PidsMax != "" { // held back: the Go init's own threads count as pids
		if err := os.WriteFile(filepath.Join(s.Cgroup, "pids.max"), []byte(s.PidsMax), 0o644); err != nil {
			return fmt.Errorf("start %s: pids.max: %v", s.ID, err)
		}
	}
	os.Remove(sock)
	s.Status = spec.Running
	if err := o.save(s); err != nil {
		return err
	}
	if s.Hooks != nil {
		if err := runHooks("poststart", s.Hooks.Poststart, s.Hook(spec.Running)); err != nil {
			o.logf("warning", "%v", err)
		}
	}
	return nil
}

func (o options) state(args []string) error {
	a, err := oneID("state", flag.NewFlagSet("state", flag.ContinueOnError), args, 0)
	if err != nil {
		return err
	}
	s, err := o.load(a[0])
	if err != nil {
		return err
	}
	b, err := s.Public(o.status(s))
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func (o options) kill(args []string) error {
	fs := flag.NewFlagSet("kill", flag.ContinueOnError)
	all := fs.Bool("all", false, "signal every process in the container")
	fs.BoolVar(all, "a", false, "signal every process in the container")
	a, err := oneID("kill", fs, args, 1)
	if err != nil {
		return err
	}
	sig := 15
	if len(a) == 2 {
		if sig, err = spec.Signal(a[1]); err != nil {
			return err
		}
	}
	s, err := o.load(a[0])
	if err != nil {
		return err
	}
	if o.status(s) == spec.Stopped {
		return fmt.Errorf("container %q is not running", s.ID)
	}
	if *all {
		killAll(s.Cgroup, sig)
		return nil
	}
	return signal(s, sig)
}

func signalPid(pid, sig int) { syscall.Kill(pid, syscall.Signal(sig)) }

func (o options) delete(args []string) error {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	force := fs.Bool("force", false, "kill a live container first")
	fs.BoolVar(force, "f", false, "kill a live container first")
	a, err := oneID("delete", fs, args, 0)
	if err != nil {
		return err
	}
	s, err := o.load(a[0])
	if err != nil {
		if *force && os.IsNotExist(errUnwrapNotExist(o, a[0])) {
			if spec.CheckID(a[0]) == nil {
				os.RemoveAll(o.dir(a[0])) // what a create that died left, if anything
			}
			return nil
		}
		return err
	}
	if st := o.status(s); st != spec.Stopped {
		if !*force && st != spec.Created {
			return fmt.Errorf("cannot delete container %q that is %s (use --force)", s.ID, st)
		}
		killAll(s.Cgroup, 9)
		signal(s, 9)
		for i := 0; i < 100 && alive(s.Pid, s.StartTime); i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if s.Hooks != nil {
		if err := runHooks("poststop", s.Hooks.Poststop, s.Hook(spec.Stopped)); err != nil {
			o.logf("warning", "%v", err)
		}
	}
	if err := removeCgroup(s.Cgroup); err != nil {
		o.logf("warning", "%v", err)
	}
	return os.RemoveAll(o.dir(s.ID))
}

// errUnwrapNotExist says whether the id's state is simply absent.
func errUnwrapNotExist(o options, id string) error {
	_, err := os.Stat(filepath.Join(o.dir(id), stateFile))
	return err
}

func (o options) list(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	format := fs.String("format", "table", "table or json")
	fs.StringVar(format, "f", "table", "table or json")
	quiet := fs.Bool("quiet", false, "ids only")
	fs.BoolVar(quiet, "q", false, "ids only")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ents, _ := os.ReadDir(o.root)
	var states []json.RawMessage
	w := tabwriter.NewWriter(os.Stdout, 12, 1, 3, ' ', 0)
	if !*quiet && *format == "table" {
		fmt.Fprintln(w, "ID\tPID\tSTATUS\tBUNDLE\tCREATED\tOWNER")
	}
	for _, e := range ents {
		s, err := o.load(e.Name())
		if err != nil {
			continue
		}
		st := o.status(s)
		switch {
		case *quiet:
			fmt.Println(s.ID)
		case *format == "json":
			b, _ := s.Public(st)
			states = append(states, b)
		default:
			pid := s.Pid
			if st == spec.Stopped {
				pid = 0
			}
			fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\t%s\n", s.ID, pid, st, s.Bundle, s.Created, "root")
		}
	}
	if *format == "json" && !*quiet {
		b, _ := json.Marshal(states)
		fmt.Println(string(b))
	}
	return w.Flush()
}
