package main

// pidslimit.go - the init's own pids.max: opened while the init is still
// root and in the host's tree (before the cgroup namespace and pivot_root),
// written with one raw write just before execve, when the Go runtime needs
// no new thread, so the container's program never runs without its limit
// (start writing it after the exec left a window a one-CPU boot could see:
// pids.max read as "max"). start still writes it too, which is harmless.
// Never writes pids.max early: the Go init's threads count as pids, and a
// thread the runtime cannot make is fatal. Docs: WAVE-41-oci-podman.md (S05).

import (
	"os"
	"strings"
	"syscall"
	"unsafe"

	"burrow/user/go/root/burrow-oci/spec"
)

// pidsLimit is the open pids.max and the value to write, or nil.
type pidsLimit struct {
	f   *os.File
	val []byte
}

var pidsMax *pidsLimit

// openPidsMax opens the init's group's pids.max when the config limits
// pids; any failure leaves it to start.
func openPidsMax(r *spec.Resources) {
	files, _, err := spec.CgroupFiles(r)
	if err != nil {
		return
	}
	_, v := spec.HoldBack(files, "pids.max")
	if v == "" {
		return
	}
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return
	}
	line := strings.TrimSpace(string(b))
	if !strings.HasPrefix(line, "0::") {
		return
	}
	f, err := os.OpenFile("/sys/fs/cgroup"+strings.TrimSuffix(line[3:], "/")+"/pids.max", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	syscall.CloseOnExec(int(f.Fd()))
	pidsMax = &pidsLimit{f, []byte(v)}
}

// writePidsMax is the last call before execve: raw, so the runtime starts
// no thread between it and the exec.
func writePidsMax() {
	if pidsMax == nil {
		return
	}
	syscall.RawSyscall(syscall.SYS_WRITE, pidsMax.f.Fd(), uintptr(unsafe.Pointer(&pidsMax.val[0])), uintptr(len(pidsMax.val)))
}
