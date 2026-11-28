// Package seccomp compiles a seccomp profile in Docker's and podman's JSON
// format (moby/profiles' seccomp.Seccomp) into a classic BPF program for
// x86-64, as libseccomp does for them, and installs it (W38-S02). Its
// rules: the default action for any call no rule names; a rule's names,
// action and argument conditions (all of them must hold); includes and
// excludes by capability and architecture (and minKernel, against the
// kernel the caller says it is); a call with x32's bit or another arch
// gets the default action and KILL_PROCESS. Never emits a program the
// kernel's checker would refuse. Docs: WAVE-38-sandboxing.md (S02).
package seccomp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Profile is the JSON's top level.
type Profile struct {
	DefaultAction   string `json:"defaultAction"`
	DefaultErrnoRet *uint  `json:"defaultErrnoRet"`
	Syscalls        []Rule `json:"syscalls"`
}

// Rule is one entry of "syscalls".
type Rule struct {
	Names    []string `json:"names"`
	Action   string   `json:"action"`
	ErrnoRet *uint    `json:"errnoRet"`
	Args     []Arg    `json:"args"`
	Includes Filter   `json:"includes"`
	Excludes Filter   `json:"excludes"`
}

// Arg is one argument condition.
type Arg struct {
	Index    uint   `json:"index"`
	Value    uint64 `json:"value"`
	ValueTwo uint64 `json:"valueTwo"`
	Op       string `json:"op"`
}

// Filter is includes or excludes.
type Filter struct {
	Caps      []string `json:"caps"`
	Arches    []string `json:"arches"`
	MinKernel string   `json:"minKernel"`
}

// Env is what includes and excludes are decided against.
type Env struct {
	Caps   map[string]bool // CAP_... the container holds
	Kernel [2]int          // major, minor
}

// DefaultCaps is Docker's default capability set for a container.
var DefaultCaps = []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FSETID", "CAP_FOWNER", "CAP_MKNOD",
	"CAP_NET_RAW", "CAP_SETGID", "CAP_SETUID", "CAP_SETFCAP", "CAP_SETPCAP", "CAP_NET_BIND_SERVICE",
	"CAP_SYS_CHROOT", "CAP_KILL", "CAP_AUDIT_WRITE"}

// Parse reads a profile.
func Parse(b []byte) (*Profile, error) {
	var p Profile
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// applies says whether r is in the profile for env on x86-64.
func (r *Rule) applies(env Env) bool {
	in, ex := r.Includes, r.Excludes
	for _, c := range in.Caps {
		if !env.Caps[c] {
			return false
		}
	}
	if len(in.Arches) > 0 && !hasArch(in.Arches) {
		return false
	}
	if in.MinKernel != "" && !atLeast(env.Kernel, in.MinKernel) {
		return false
	}
	for _, c := range ex.Caps {
		if env.Caps[c] {
			return false
		}
	}
	if len(ex.Arches) > 0 && hasArch(ex.Arches) {
		return false
	}
	return ex.MinKernel == "" || !atLeast(env.Kernel, ex.MinKernel)
}

func hasArch(arches []string) bool {
	for _, a := range arches {
		if a == "amd64" || a == "x86_64" || a == "SCMP_ARCH_X86_64" {
			return true
		}
	}
	return false
}

func atLeast(k [2]int, v string) bool {
	maj, min, _ := strings.Cut(v, ".")
	a, _ := strconv.Atoi(maj)
	b, _ := strconv.Atoi(min)
	return k[0] > a || k[0] == a && k[1] >= b
}

// action is a profile's action as a seccomp return value.
func action(name string, errno *uint) (uint32, error) {
	e := uint32(1) // EPERM
	if errno != nil {
		e = uint32(*errno)
	}
	switch name {
	case "SCMP_ACT_ALLOW":
		return retAllow, nil
	case "SCMP_ACT_ERRNO":
		return retErrno | e&0xffff, nil
	case "SCMP_ACT_KILL", "SCMP_ACT_KILL_THREAD":
		return retKillThread, nil
	case "SCMP_ACT_KILL_PROCESS":
		return retKillProcess, nil
	case "SCMP_ACT_TRAP":
		return retTrap, nil
	case "SCMP_ACT_TRACE":
		return retTrace | e&0xffff, nil
	case "SCMP_ACT_LOG":
		return retLog, nil
	}
	return 0, fmt.Errorf("seccomp: action %q", name)
}
