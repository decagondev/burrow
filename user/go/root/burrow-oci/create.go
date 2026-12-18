package main

// create.go - `create [--bundle DIR] [--pid-file F] [--console-socket S]
// [--preserve-fds N] ID`: the runtime's side. It reads config.json, makes
// the state directory, starts the init (this program's
// -init, init.go) with the new namespaces at clone, puts it in its cgroup
// with its limits, runs the prestart and createRuntime hooks, lets the init
// build the container, and returns once the init waits on exec.sock for
// start, with the pid in --pid-file. conmon, the init's subreaper, waits
// for it after that. Any failure kills the init and removes what create
// made. Docs: WAVE-41-oci-podman.md (S05).

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"burrow/user/go/root/burrow-oci/spec"
)

type createOpts struct {
	bundle, pidFile, console string
	preserve                 int
}

func parseCreate(args []string) (createOpts, string, error) {
	var c createOpts
	fs := flag.NewFlagSet("create", flag.ContinueOnError)
	fs.StringVar(&c.bundle, "bundle", ".", "the bundle")
	fs.StringVar(&c.bundle, "b", ".", "the bundle")
	fs.StringVar(&c.pidFile, "pid-file", "", "where the init's pid goes")
	fs.StringVar(&c.console, "console-socket", "", "the socket a terminal's master is sent to")
	fs.IntVar(&c.preserve, "preserve-fds", 0, "descriptors from 3 passed on")
	fs.Bool("no-pivot", false, "ignored: the root is always pivoted")
	fs.Bool("no-new-keyring", false, "ignored: Burrow has no keyrings")
	if err := fs.Parse(args); err != nil {
		return c, "", err
	}
	if fs.NArg() != 1 {
		return c, "", fmt.Errorf("create: want one container id")
	}
	b, err := filepath.Abs(c.bundle)
	c.bundle = b
	return c, fs.Arg(0), err
}

// loadBundle reads and checks a bundle's config, its root made absolute.
func loadBundle(bundle string) (*spec.Spec, error) {
	b, err := os.ReadFile(filepath.Join(bundle, "config.json"))
	if err != nil {
		return nil, err
	}
	s, err := spec.Parse(b)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(s.Root.Path) {
		s.Root.Path = filepath.Join(bundle, s.Root.Path)
	}
	if !s.Linux.Has("mount") {
		return nil, fmt.Errorf("config.json: no mount namespace; burrow-oci builds every container in one")
	}
	return s, nil
}

func (o options) create(args []string) error {
	c, id, err := parseCreate(args)
	if err != nil {
		return err
	}
	if err := spec.CheckID(id); err != nil {
		return err
	}
	s, err := loadBundle(c.bundle)
	if err != nil {
		return err
	}
	clone, _, _, err := spec.Namespaces(s.Linux)
	if err != nil {
		return err
	}
	if _, err := spec.Steps(s.Mounts); err != nil {
		return err
	}
	files, notes, err := spec.CgroupFiles(s.Linux.Resources)
	if err != nil {
		return err
	}
	rel, err := spec.CgroupDir(s.Linux.CgroupsPath, id)
	if err != nil {
		return err
	}
	if s.Linux.CgroupsPath == "" && rootless() { // W41-S09 (cgroup.go)
		rel = rootlessCgroup(rel, id)
	}
	for _, n := range append(s.Notes(), notes...) {
		o.logf("warning", "%s: %s", id, n)
	}
	dir := o.dir(id)
	os.MkdirAll(o.root, 0o711)
	if err := os.Mkdir(dir, 0o711); err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("container %q already exists", id)
		}
		return err
	}
	st := &spec.State{OCIVersion: s.OCIVersion, ID: id, Status: spec.Creating, Bundle: c.bundle, Rootfs: s.Root.Path,
		Created: time.Now().UTC().Format(time.RFC3339Nano), Owner: "", Annotations: s.Annotations}
	st.NoProcess = s.Process == nil
	_, st.PidsMax = spec.HoldBack(files, "pids.max") // makeCgroup leaves it to start
	if h := hooksOf(s); len(h.Poststart)+len(h.Poststop) > 0 {
		st.Hooks = &spec.Hooks{Poststart: h.Poststart, Poststop: h.Poststop}
	}
	if err := o.save(st); err != nil {
		os.RemoveAll(dir)
		return err
	}
	pid, err := o.startInit(c, id, s, st, clone, rel, files)
	if err != nil {
		removeCgroup(st.Cgroup)
		os.RemoveAll(dir)
		return err
	}
	if c.pidFile != "" {
		if err := writePidFile(c.pidFile, pid); err != nil {
			return err
		}
	}
	return nil
}

// startInit starts the init, places it, runs the hooks, and waits for it
// to report the container built.
func (o options) startInit(c createOpts, id string, s *spec.Spec, st *spec.State, clone uintptr, rel string, files []spec.File) (int, error) {
	goR, goW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	readyR, readyW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	cmd := exec.Command("/proc/self/exe", "-init", c.bundle, o.dir(id), id, c.console, strconv.Itoa(c.preserve))
	cmd.Args[0] = "burrow-oci"
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	for fd := 3; fd < 3+c.preserve; fd++ {
		cmd.ExtraFiles = append(cmd.ExtraFiles, os.NewFile(uintptr(fd), "preserved"))
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, goR, readyW)
	cmd.SysProcAttr = initAttr(s, clone) // W52-S03: and a user namespace's maps (userns.go)
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start the init: %v", err)
	}
	goR.Close()
	readyW.Close()
	pid := cmd.Process.Pid
	fail := func(err error) (int, error) {
		cmd.Process.Kill()
		cmd.Wait()
		return 0, err
	}
	st.Pid, st.StartTime = pid, startTime(pid)
	cg, err := makeCgroup(rel, files, func(f string, a ...any) { o.logf("warning", f, a...) })
	st.Cgroup = cg
	if err != nil {
		return fail(err)
	}
	if err := place(cg, pid); err != nil {
		return fail(err)
	}
	if err := o.save(st); err != nil {
		return fail(err)
	}
	h := hooksOf(s)
	if err := runHooks("prestart", h.Prestart, st.Hook(spec.Created)); err != nil { // the old point: runc calls it created
		return fail(err)
	}
	if err := runHooks("createRuntime", h.CreateRuntime, st.Hook(spec.Creating)); err != nil {
		return fail(err)
	}
	goW.Write([]byte{'g'})
	goW.Close()
	msg, _ := io.ReadAll(readyR)
	readyR.Close()
	if string(msg) != "ok" {
		cmd.Wait()
		return 0, fmt.Errorf("container %s: %s", id, strings.TrimSpace(string(msg)))
	}
	st.Status = spec.Created
	if err := o.save(st); err != nil {
		return fail(err)
	}
	return pid, nil
}

func writePidFile(path string, pid int) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
