package proc_test

// pidfdinfo_test.go - W53-S02: a pidfd's /proc/self/fdinfo carries Pid
// (and NSpid) as Linux 6.9 writes them, -1 once the process has exited;
// dbus-daemon reads its peers' pids there after pidfd_open, and logged
// pid=-1 for each one on Burrow without it.

import (
	"strconv"
	"strings"
	"testing"

	"burrow/kernel/procfs"
)

func TestPidfdFdinfoShowsThePid(t *testing.T) {
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	p, child := r.spawn(), r.spawn()
	fd := r.call(p, 434, uint64(child.PID), 0) // pidfd_open
	if fd < 0 {
		t.Fatalf("pidfd_open = %d", fd)
	}
	info := "/proc/self/fdinfo/" + strconv.Itoa(int(fd))
	pid := strconv.Itoa(child.PID)
	if got := r.cat(p, info); !strings.Contains(got, "\nPid:\t"+pid+"\nNSpid:\t"+pid+"\n") {
		t.Errorf("a live process's pidfd fdinfo =\n%s", got)
	}
	r.call(p, 424, uint64(fd), 9, 0, 0) // pidfd_send_signal(SIGKILL)
	wait(t, child)
	if got := r.cat(p, info); !strings.HasSuffix(got, "\nPid:\t-1\n") {
		t.Errorf("an exited process's pidfd fdinfo =\n%s", got)
	}
	if got := r.cat(p, "/proc/self/fdinfo/0"); strings.Contains(got, "Pid:") {
		t.Errorf("a file's fdinfo has a Pid:\n%s", got)
	}
}
