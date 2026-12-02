package main

// init.go - `-init BUNDLE STATEDIR ID CONSOLE N` (create.go's child,
// already in the new namespaces): it waits for create to place it, joins
// the namespaces given by path, makes its cgroup namespace once in its
// cgroup, builds the tree (rootfs.go), takes the terminal, listens on
// exec.sock before the old root goes, runs the createContainer
// hooks, pivots, masks, sets the root read-only, the sysctls and the host
// name, reports "ok" (or the first error) to create, and once start has
// connected runs the startContainer hooks and becomes the process
// (process.go). Never reports "ok" for a container it could not build.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"burrow/user/go/root/burrow-oci/spec"
	"burrow/user/go/seccomp"
)

const sysSetns = 308

// init keeps the init's and exec's main goroutine on the leader thread
// (W41-S07): their joins are that thread's, and /proc/<pid>/ns shows the
// leader's, which runtime-tools reads between create and start.
func init() {
	if len(os.Args) > 1 && (os.Args[1] == "-init" || os.Args[1] == "-exec") {
		runtime.LockOSThread()
	}
}

func setns(path string, flag uintptr) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, _, e := syscall.RawSyscall(sysSetns, f.Fd(), flag, 0); e != 0 {
		return fmt.Errorf("setns %s: %v", path, e)
	}
	return nil
}

func initMain(args []string) int {
	if len(args) != 5 {
		fmt.Fprintln(os.Stderr, "burrow-oci -init: bad arguments")
		return 70
	}
	// W41-S07: setns joins this thread alone, as Linux's, and the program is
	// executed from it, so the whole of the init stays on one thread
	runtime.LockOSThread()
	bundle, stateDir, id, console := args[0], args[1], args[2], args[3]
	n, _ := strconv.Atoi(args[4])
	goF, ready := os.NewFile(uintptr(3+n), "go"), os.NewFile(uintptr(4+n), "ready")
	syscall.CloseOnExec(3 + n)
	syscall.CloseOnExec(4 + n)
	b := make([]byte, 1)
	if k, _ := goF.Read(b); k != 1 {
		return 70 // create gave up
	}
	goF.Close()
	s, wait, err := build(bundle, stateDir, id, console)
	if err != nil {
		ready.WriteString(err.Error())
		ready.Close()
		return 1
	}
	ready.WriteString("ok")
	ready.Close()
	conn := <-wait
	if conn.err != nil {
		fmt.Fprintln(os.Stderr, "burrow-oci: waiting for start:", conn.err)
		return 1
	}
	defer conn.c.Close()
	st := &spec.State{OCIVersion: s.OCIVersion, ID: id, Pid: hostPid, Bundle: bundle, Rootfs: s.Root.Path, Annotations: s.Annotations}
	if err := runHooks("startContainer", hooksOf(s).StartContainer, st.Hook(spec.Running)); err != nil {
		fmt.Fprintln(os.Stderr, "burrow-oci:", err)
		return 1
	}
	if s.Process == nil { // start refuses such a container; this is never reached
		return 1
	}
	err = finish(s.Process, filter) // start reads EOF when execve closes conn
	conn.c.Write([]byte(err.Error()))
	fmt.Fprintln(os.Stderr, "burrow-oci:", err)
	return 127
}

var (
	hostPid int
	filter  []seccomp.Insn
)

// build is everything between create's go and the report.
func build(bundle, stateDir, id, console string) (*spec.Spec, <-chan started, error) {
	s, err := loadBundle(bundle)
	if err != nil {
		return nil, nil, err
	}
	_, newCg, joins, _ := spec.Namespaces(s.Linux)
	steps, _ := spec.Steps(s.Mounts)
	for _, j := range joins {
		if err := setns(j.Path, j.Flag); err != nil {
			return nil, nil, err
		}
	}
	openPidsMax(s.Linux.Resources) // pidslimit.go: before the cgroup namespace hides the path
	if newCg {
		if err := syscall.Unshare(spec.CloneNewCgroup); err != nil {
			return nil, nil, fmt.Errorf("unshare the cgroup namespace: %v", err)
		}
	}
	if link, err := os.Readlink("/proc/self"); err == nil {
		hostPid, _ = strconv.Atoi(link)
	}
	rootfs := s.Root.Path
	if err := prepareRoot(rootfs, s.Linux.RootfsPropagation); err != nil {
		return nil, nil, err
	}
	if err := mountAll(rootfs, steps); err != nil {
		return nil, nil, err
	}
	if err := devices(rootfs, steps, s.Linux.Devices); err != nil {
		return nil, nil, err
	}
	if s.Process != nil && s.Process.Terminal {
		slave, err := openConsole(console, s.Process.ConsoleSize)
		if err != nil {
			return nil, nil, err
		}
		if err := takeConsole(slave); err != nil {
			return nil, nil, err
		}
	}
	wait, err := waitStart(filepath.Join(stateDir, fifoName))
	if err != nil {
		return nil, nil, err
	}
	st := &spec.State{OCIVersion: s.OCIVersion, ID: id, Pid: hostPid, Bundle: bundle, Rootfs: rootfs, Annotations: s.Annotations}
	if err := runHooks("createContainer", hooksOf(s).CreateContainer, st.Hook(spec.Created)); err != nil {
		return nil, nil, err
	}
	if err := pivot(rootfs); err != nil {
		return nil, nil, err
	}
	if p := s.Linux.RootfsPropagation; p != "" { // runc: the root mount is new after pivot_root
		flag, _ := spec.RootPropagation(p)
		if err := mount("", "/", "", flag, ""); err != nil {
			return nil, nil, err
		}
	}
	if err := finishTree(s); err != nil {
		return nil, nil, err
	}
	var caps spec.Caps
	if s.Process != nil {
		caps, _ = spec.ProcessCaps(s.Process.Capabilities)
	}
	if filter, err = compileSeccomp(s.Linux.Seccomp, caps); err != nil {
		return nil, nil, fmt.Errorf("seccomp: %v", err)
	}
	return s, wait, nil
}

// finishTree is what comes after pivot_root.
func finishTree(s *spec.Spec) error {
	if err := maskAndProtect(s.Linux.MaskedPaths, s.Linux.ReadonlyPaths); err != nil {
		return err
	}
	if s.Root.Readonly {
		if err := mount("", "/", "", spec.MsRemount|spec.MsBind|spec.MsRdonly, ""); err != nil {
			return err
		}
	}
	for k, v := range s.Linux.Sysctl {
		p := "/proc/sys/" + strings.ReplaceAll(k, ".", "/")
		if err := os.WriteFile(p, []byte(v), 0o644); err != nil {
			return fmt.Errorf("sysctl %s: %v", k, err)
		}
	}
	if s.Hostname != "" {
		if err := syscall.Sethostname([]byte(s.Hostname)); err != nil {
			return fmt.Errorf("sethostname: %v", err)
		}
	}
	if s.Domainname != "" {
		if err := syscall.Setdomainname([]byte(s.Domainname)); err != nil {
			return fmt.Errorf("setdomainname: %v", err)
		}
	}
	return nil
}

// waitStart listens on exec.sock before the old root goes (the listening
// socket outlives pivot_root; a fifo's blocking open would have to win a
// race with it), and once start connects writes "0" to it and closes.
// started is start's connection, held open until the process runs: its
// end (close on exec) tells start the container's program is running.
type started struct {
	c   net.Conn
	err error
}

func waitStart(path string) (<-chan started, error) {
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("%s: %v", fifoName, err)
	}
	l.SetUnlinkOnClose(false) // start removes it: after pivot_root the path is not ours
	ch := make(chan started, 1)
	go func() {
		c, err := l.Accept()
		if err == nil {
			_, err = c.Write([]byte("0"))
		}
		l.Close()
		ch <- started{c, err}
	}()
	return ch, nil
}
