package main

// cgroup.go - the container's cgroup v2 group (spec.CgroupDir): made with
// every level's controllers enabled down to it, its files written from
// linux.resources (pids.max by start, once the process runs), a process
// placed in it, everything in it killed, and the group removed once empty. A file Burrow does not have (cpuset, swap)
// is a note, not a failure, when the config asked for no limit there.
// Never removes a group it did not make: only the container's own leaf.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"burrow/user/go/root/burrow-oci/spec"
)

const cgroupRoot = "/sys/fs/cgroup"

// optional are files Burrow's controllers lack whose limit is a guarantee
// or a refinement, not a ceiling: a note when they cannot be written.
var optional = map[string]bool{"memory.low": true, "memory.swap.max": true, "memory.high": true}

// makeCgroup makes the group for rel and writes its limits.
func makeCgroup(rel string, files []spec.File, logf func(string, ...any)) (string, error) {
	dir := filepath.Join(cgroupRoot, rel)
	ctls := spec.Controllers(files)
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	cur := cgroupRoot
	for _, p := range parts {
		enable(cur, ctls, logf)
		cur = filepath.Join(cur, p)
		if err := os.Mkdir(cur, 0o755); err != nil && !os.IsExist(err) {
			return "", fmt.Errorf("cgroup %s: %v", cur, err)
		}
	}
	files, _ = spec.HoldBack(files, "pids.max") // start writes it (commands.go)
	for _, f := range files {
		err := os.WriteFile(filepath.Join(dir, f.Name), []byte(f.Value), 0o644)
		switch {
		case err == nil:
		case optional[f.Name] || strings.HasPrefix(f.Name, "cpuset.") || os.IsNotExist(err) && f.Value == "max":
			logf("cgroup: %s not on Burrow: %s ignored", f.Name, f.Value)
		default:
			return dir, fmt.Errorf("cgroup %s=%s: %v", f.Name, f.Value, err)
		}
	}
	return dir, nil
}

// enable turns the controllers on in dir's subtree_control, each alone,
// so one Burrow lacks does not stop the others.
func enable(dir string, ctls []string, logf func(string, ...any)) {
	for _, c := range ctls {
		if err := os.WriteFile(filepath.Join(dir, "cgroup.subtree_control"), []byte("+"+c), 0o644); err != nil {
			logf("cgroup: +%s in %s: %v", c, dir, err)
		}
	}
}

// place puts pid in the group.
func place(dir string, pid int) error {
	if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return fmt.Errorf("cgroup.procs: %v", err)
	}
	return nil
}

// pids are the processes in the group.
func pids(dir string) []int {
	b, _ := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	var out []int
	for _, f := range strings.Fields(string(b)) {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// killAll kills everything in the group with sig.
func killAll(dir string, sig int) {
	if sig == 9 && os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), 0o644) == nil {
		return
	}
	for _, p := range pids(dir) {
		signalPid(p, sig)
	}
}

// removeCgroup removes the group once its processes are gone (up to 5 s).
func removeCgroup(dir string) error {
	if dir == "" || dir == cgroupRoot {
		return nil
	}
	var err error
	for i := 0; i < 100; i++ {
		if err = os.Remove(dir); err == nil || os.IsNotExist(err) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("cgroup %s: %v", dir, err)
}

// rootlessCgroup is where a rootless container with no cgroupsPath goes
// (W41-S09, as crun's cgroupfs manager): beside the caller's own group, in
// the group above it, which login delegated to the user (user.slice/
// user-<uid>.slice: theirs to make groups in, with pids and memory
// enabled, and to move their processes between). def when the caller is
// in the root group.
func rootlessCgroup(def, id string) string {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return def
	}
	for _, line := range strings.Split(string(b), "\n") {
		if own, found := strings.CutPrefix(line, "0::"); found && own != "/" && own != "" {
			return filepath.Join(filepath.Dir(own), "burrow-oci-"+id)
		}
	}
	return def
}
