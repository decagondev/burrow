package spec

// state.go - a container's state: what `state` prints (the runtime
// spec's state document, which podman reads back) and what burrow-oci
// keeps beside it in <root>/<id>/state.json (runc keeps its own there
// too): the init's start time, so a reused pid is never taken for the
// container, and the cgroup. Pure. Docs: WAVE-41-oci-podman.md (S05).

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The statuses of the runtime spec.
const (
	Creating = "creating"
	Created  = "created"
	Running  = "running"
	Stopped  = "stopped"
)

// State is the stored state.
type State struct {
	OCIVersion  string            `json:"ociVersion"`
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	Pid         int               `json:"pid"`
	Bundle      string            `json:"bundle"`
	Rootfs      string            `json:"rootfs"`
	Created     string            `json:"created"`
	Owner       string            `json:"owner"`
	Annotations map[string]string `json:"annotations,omitempty"`
	StartTime   uint64            `json:"burrowStartTime"` // field 22 of /proc/<pid>/stat
	Cgroup      string            `json:"burrowCgroup"`    // under /sys/fs/cgroup
	// the poststart and poststop hooks as create read them: a config.json
	// changed after create must not change the container
	Hooks *Hooks `json:"burrowHooks,omitempty"`
	// the config had no process: the container is made, start refuses
	NoProcess bool `json:"burrowNoProcess,omitempty"`
	// pids.max, written by start once the process runs: the init is a Go
	// program whose threads would count against a small limit
	PidsMax string `json:"burrowPidsMax,omitempty"`
}

// Public is what `state` prints: the spec's document.
func (s *State) Public(status string) ([]byte, error) {
	pub := struct {
		OCIVersion  string            `json:"ociVersion"`
		ID          string            `json:"id"`
		Status      string            `json:"status"`
		Pid         int               `json:"pid,omitempty"`
		Bundle      string            `json:"bundle"`
		Rootfs      string            `json:"rootfs"`
		Created     string            `json:"created"`
		Owner       string            `json:"owner"`
		Annotations map[string]string `json:"annotations,omitempty"`
	}{s.OCIVersion, s.ID, status, s.Pid, s.Bundle, s.Rootfs, s.Created, s.Owner, s.Annotations}
	if status == Stopped {
		pub.Pid = 0
	}
	return json.MarshalIndent(pub, "", "  ")
}

// Hook is the state a hook reads on stdin (the spec's document).
func (s *State) Hook(status string) []byte {
	b, _ := s.Public(status)
	return b
}

// Status decides the status from what is seen now: whether the init
// with the stored start time lives (and is not a zombie), and whether it
// still waits on its exec.fifo for start.
func Status(stored string, alive, waiting bool) string {
	switch {
	case stored == Creating && alive:
		return Creating
	case !alive:
		return Stopped
	case waiting:
		return Created
	}
	return Running
}

// ProcStat reads a /proc/<pid>/stat line: its state letter and start time
// (field 22, after the command in parentheses, which may hold anything).
func ProcStat(line string) (state byte, start uint64, err error) {
	i := strings.LastIndexByte(line, ')')
	if i < 0 {
		return 0, 0, fmt.Errorf("stat: no command")
	}
	f := strings.Fields(line[i+1:])
	if len(f) < 20 {
		return 0, 0, fmt.Errorf("stat: %d fields after the command", len(f))
	}
	start, err = strconv.ParseUint(f[19], 10, 64)
	return f[0][0], start, err
}

var idPattern = regexp.MustCompile(`^[\w+.-]+$`)

// CheckID refuses an id that could leave the state directory.
func CheckID(id string) error {
	if !idPattern.MatchString(id) || id == "." || id == ".." {
		return fmt.Errorf("invalid container id %q", id)
	}
	return nil
}
