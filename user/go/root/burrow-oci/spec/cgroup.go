package spec

// cgroup.go - linux.resources as cgroup v2 files, converted as runc's
// fs2 driver converts them (cpu shares to a weight, swap to the part
// above memory, -1 to "max"), and linux.cgroupsPath as a directory under
// /sys/fs/cgroup. Pure. Never writes the v1 names: Burrow has only the
// unified hierarchy. Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Resources is linux.resources, the parts cgroup v2 has.
type Resources struct {
	Memory  *Memory           `json:"memory"`
	CPU     *CPU              `json:"cpu"`
	Pids    *Pids             `json:"pids"`
	Devices []DeviceRule      `json:"devices"`
	Unified map[string]string `json:"unified"`
	BlockIO *struct{}         `json:"blockIO"`
	Hugepg  []struct{}        `json:"hugepageLimits"`
}

// Memory is resources.memory.
type Memory struct {
	Limit       *int64 `json:"limit"`
	Reservation *int64 `json:"reservation"`
	Swap        *int64 `json:"swap"`
}

// CPU is resources.cpu.
type CPU struct {
	Shares *uint64 `json:"shares"`
	Quota  *int64  `json:"quota"`
	Period *uint64 `json:"period"`
	Cpus   string  `json:"cpus"`
	Mems   string  `json:"mems"`
}

// Pids is resources.pids.
type Pids struct {
	Limit *int64 `json:"limit"`
}

// DeviceRule is one device cgroup rule.
type DeviceRule struct {
	Allow  bool   `json:"allow"`
	Type   string `json:"type"`
	Access string `json:"access"`
}

// File is one cgroup file and the value written to it.
type File struct{ Name, Value string }

// CgroupDir is the container's cgroup under the cgroup2 mount.
func CgroupDir(cgroupsPath, id string) (string, error) {
	switch {
	case cgroupsPath == "":
		return path.Join("/burrow-oci", id), nil
	case strings.Count(cgroupsPath, ":") == 2 && !strings.HasPrefix(cgroupsPath, "/"):
		return "", fmt.Errorf("cgroupsPath %q: systemd's form; Burrow has no systemd (cgroup_manager = \"cgroupfs\")", cgroupsPath)
	}
	return path.Clean("/" + cgroupsPath), nil
}

// CgroupFiles are the files r sets, in a fixed order, and the notes for
// what is not enforced.
func CgroupFiles(r *Resources) (files []File, notes []string, err error) {
	if r == nil {
		return nil, nil, nil
	}
	add := func(n, v string) { files = append(files, File{n, v}) }
	if m := r.Memory; m != nil {
		if m.Limit != nil {
			add("memory.max", max(*m.Limit))
		}
		if m.Reservation != nil {
			add("memory.low", max(*m.Reservation))
		}
		if m.Swap != nil {
			v, err := swapMax(m.Limit, *m.Swap)
			if err != nil {
				return nil, nil, err
			}
			if v != "" {
				add("memory.swap.max", v)
			}
		}
	}
	if c := r.CPU; c != nil {
		if c.Shares != nil && *c.Shares != 0 {
			add("cpu.weight", strconv.FormatUint(weight(*c.Shares), 10))
		}
		if c.Quota != nil || c.Period != nil {
			add("cpu.max", cpuMax(c.Quota, c.Period))
		}
		if c.Cpus != "" {
			add("cpuset.cpus", c.Cpus)
		}
		if c.Mems != "" {
			add("cpuset.mems", c.Mems)
		}
	}
	if p := r.Pids; p != nil && p.Limit != nil {
		add("pids.max", max(*p.Limit))
	}
	keys := make([]string, 0, len(r.Unified))
	for k := range r.Unified {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.Contains(k, "/") {
			return nil, nil, fmt.Errorf("unified %q: not a file name", k)
		}
		add(k, r.Unified[k])
	}
	if len(r.Devices) > 0 {
		notes = append(notes, "device cgroup rules not enforced: the container has only the device nodes it is given")
	}
	if r.BlockIO != nil || len(r.Hugepg) > 0 {
		notes = append(notes, "blockIO and hugepage limits ignored: Burrow has no io or hugetlb controller")
	}
	return files, notes, nil
}

// HoldBack takes the file name out of files and returns its value: start
// writes pids.max once the container's process runs (the init's Go
// threads would count against it).
func HoldBack(files []File, name string) ([]File, string) {
	var out []File
	val := ""
	for _, f := range files {
		if f.Name == name {
			val = f.Value
			continue
		}
		out = append(out, f)
	}
	return out, val
}

// Controllers are the controllers files need, for subtree_control.
func Controllers(files []File) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		c, _, _ := strings.Cut(f.Name, ".")
		if c != "cgroup" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

func max(v int64) string {
	if v <= 0 {
		return "max"
	}
	return strconv.FormatInt(v, 10)
}

// weight converts cgroup v1's shares (2..262144) to v2's weight (1..10000).
func weight(shares uint64) uint64 {
	if shares < 2 {
		shares = 2
	}
	if shares > 262144 {
		shares = 262144
	}
	return 1 + (shares-2)*9999/262142
}

func cpuMax(quota *int64, period *uint64) string {
	p := uint64(100000)
	if period != nil && *period != 0 {
		p = *period
	}
	q := "max"
	if quota != nil && *quota > 0 {
		q = strconv.FormatInt(*quota, 10)
	}
	return q + " " + strconv.FormatUint(p, 10)
}

// swapMax is memory.swap.max: v1's swap counts memory and swap together.
func swapMax(limit *int64, swap int64) (string, error) {
	switch {
	case swap == -1:
		return "max", nil
	case swap == 0:
		return "", nil
	case limit == nil || *limit <= 0:
		return "", fmt.Errorf("memory.swap %d without a memory limit", swap)
	case swap < *limit:
		return "", fmt.Errorf("memory.swap %d below memory.limit %d", swap, *limit)
	}
	return strconv.FormatInt(swap-*limit, 10), nil
}
