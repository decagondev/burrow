package main

// state.go - a container's directory under --root: state.json (spec.State)
// and exec.sock, on which a created container's init waits for start.
// The status is decided each time from what lives now (spec.Status): the
// init with the stored start time, and whether exec.sock is still there.
// Never trusts a pid alone: a pid that came back for another program has
// another start time. Docs: WAVE-41-oci-podman.md (S05).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"burrow/user/go/root/burrow-oci/spec"
)

const (
	stateFile = "state.json"
	fifoName  = "exec.sock" // runc's exec.fifo, a socket here (init.go's waitStart)
)

func (o options) dir(id string) string { return filepath.Join(o.root, id) }

// load reads a container's stored state.
func (o options) load(id string) (*spec.State, error) {
	if err := spec.CheckID(id); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(o.dir(id), stateFile))
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("container %q does not exist", id)
	}
	if err != nil {
		return nil, err
	}
	var s spec.State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %v", id, err)
	}
	return &s, nil
}

// save writes the state through a temporary file and a rename.
func (o options) save(s *spec.State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := filepath.Join(o.dir(s.ID), stateFile+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(o.dir(s.ID), stateFile))
}

// status is the container's status now.
func (o options) status(s *spec.State) string {
	_, err := os.Stat(filepath.Join(o.dir(s.ID), fifoName))
	return spec.Status(s.Status, alive(s.Pid, s.StartTime), err == nil)
}

// alive says whether pid is still the process that started at start and
// has not exited (a zombie has).
func alive(pid int, start uint64) bool {
	if pid <= 0 {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	st, began, err := spec.ProcStat(string(b))
	if err != nil || st == 'Z' || st == 'X' {
		return false
	}
	return start == 0 || began == start
}

// startTime is a live pid's start time, for the state.
func startTime(pid int) uint64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	_, began, _ := spec.ProcStat(string(b))
	return began
}

// signal sends sig to the container's init, if it is still the one.
func signal(s *spec.State, sig int) error {
	if !alive(s.Pid, s.StartTime) {
		return fmt.Errorf("container %q is not running", s.ID)
	}
	return syscall.Kill(s.Pid, syscall.Signal(sig))
}
