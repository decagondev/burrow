package main

// ctl.go - jail list, exec and stop (W39-S07): list reads the jails'
// cgroups (name, processes, memory), exec joins a running jail's
// namespaces and cgroup through its first process and runs a command
// there (a child, so the jail's pid namespace numbers it), stop kills
// everything in a jail's cgroup (cgroup.kill) and waits for it to empty.
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S07).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func list() int {
	ents, err := os.ReadDir(cgJails)
	if err != nil {
		fmt.Println("no jails")
		return 0
	}
	fmt.Printf("%-12s %6s %10s\n", "NAME", "PIDS", "MEMORY")
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		d := cgJails + "/" + e.Name()
		pids, _ := os.ReadFile(d + "/pids.current")
		mem, _ := os.ReadFile(d + "/memory.current")
		fmt.Printf("%-12s %6s %10s\n", e.Name(), strings.TrimSpace(string(pids)), strings.TrimSpace(string(mem)))
	}
	return 0
}

// firstPid is a process of jail name.
func firstPid(name string) (int, error) {
	b, err := os.ReadFile(cgJails + "/" + name + "/cgroup.procs")
	if err != nil {
		return 0, fmt.Errorf("no jail %s", name)
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, fmt.Errorf("jail %s has no process", name)
	}
	return strconv.Atoi(f[0])
}

func execIn(args []string) int {
	if len(args) < 3 || args[1] != "--" {
		return fail(errors.New("usage: jail exec NAME -- COMMAND..."))
	}
	name, cmd := args[0], args[2:]
	// W41-S07: a network namespace joined alone is this thread's, as
	// Linux's, so the command is forked from the thread that joined it
	runtime.LockOSThread()
	pid, err := firstPid(name)
	if err != nil {
		return fail(err)
	}
	if err := put(cgJails+"/"+name+"/cgroup.procs", "0"); err != nil {
		return fail(fmt.Errorf("cgroup: %v", err))
	}
	for _, ns := range []string{"cgroup", "ipc", "uts", "net", "pid", "mnt"} {
		fd, err := syscall.Open(fmt.Sprintf("/proc/%d/ns/%s", pid, ns), syscall.O_RDONLY, 0)
		if err != nil {
			return fail(fmt.Errorf("%s namespace: %v", ns, err))
		}
		_, _, e := syscall.RawSyscall(sysSetns, uintptr(fd), 0, 0)
		syscall.Close(fd)
		if e != 0 {
			return fail(fmt.Errorf("setns %s: %v", ns, e))
		}
	}
	for _, c := range dropped {
		syscall.RawSyscall(syscall.SYS_PRCTL, prCapbsetDrop, uintptr(c), 0)
	}
	c := exec.Command(cmd[0], cmd[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	c.Env = []string{"PATH=/bin:/sbin:/usr/bin", "HOME=/", "TERM=" + os.Getenv("TERM")}
	if err := c.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return fail(err)
	}
	return 0
}

func stop(args []string) int {
	if len(args) != 1 {
		return fail(errors.New("usage: jail stop NAME"))
	}
	d := cgJails + "/" + args[0]
	if err := put(d+"/cgroup.kill", "1"); err != nil {
		return fail(fmt.Errorf("no jail %s", args[0]))
	}
	for i := 0; i < 100; i++ {
		b, _ := os.ReadFile(d + "/cgroup.events")
		if strings.Contains(string(b), "populated 0") {
			return 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	return fail(fmt.Errorf("jail %s did not empty", args[0]))
}
