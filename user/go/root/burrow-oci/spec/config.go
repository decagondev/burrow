// Package spec reads an OCI bundle's config.json (the runtime
// specification 1.2's Linux part) and turns it into the steps burrow-oci
// takes: clone flags and namespaces to join, mounts with their flags,
// cgroup v2 files, capability masks, rlimits, signals, and the state
// document runc prints. Pure: it makes no system call, so every rule is
// tested on the host. Never accepts a config it cannot honour silently:
// what Burrow lacks is an error or a note the caller logs.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).
package spec

import (
	"encoding/json"
	"fmt"
	"strings"

	"burrow/user/go/seccomp"
)

// Spec is config.json, the fields burrow-oci uses.
type Spec struct {
	OCIVersion  string            `json:"ociVersion"`
	Process     *Process          `json:"process"`
	Root        *Root             `json:"root"`
	Hostname    string            `json:"hostname"`
	Domainname  string            `json:"domainname"`
	Mounts      []Mount           `json:"mounts"`
	Hooks       *Hooks            `json:"hooks"`
	Annotations map[string]string `json:"annotations"`
	Linux       *Linux            `json:"linux"`
}

// Process is the container's program; exec's process.json is one too.
type Process struct {
	Terminal        bool          `json:"terminal"`
	ConsoleSize     *Box          `json:"consoleSize"`
	User            User          `json:"user"`
	Args            []string      `json:"args"`
	Env             []string      `json:"env"`
	Cwd             string        `json:"cwd"`
	Capabilities    *Capabilities `json:"capabilities"`
	Rlimits         []Rlimit      `json:"rlimits"`
	NoNewPrivileges bool          `json:"noNewPrivileges"`
	OOMScoreAdj     *int          `json:"oomScoreAdj"`
	ApparmorProfile string        `json:"apparmorProfile"`
	SelinuxLabel    string        `json:"selinuxLabel"`
}

// Box is a terminal's size.
type Box struct {
	Height uint `json:"height"`
	Width  uint `json:"width"`
}

// User is who the process runs as.
type User struct {
	UID            uint32   `json:"uid"`
	GID            uint32   `json:"gid"`
	Umask          *uint32  `json:"umask"`
	AdditionalGids []uint32 `json:"additionalGids"`
}

// Capabilities are the five sets by name.
type Capabilities struct {
	Bounding    []string `json:"bounding"`
	Effective   []string `json:"effective"`
	Inheritable []string `json:"inheritable"`
	Permitted   []string `json:"permitted"`
	Ambient     []string `json:"ambient"`
}

// Rlimit is one POSIX resource limit.
type Rlimit struct {
	Type string `json:"type"`
	Hard uint64 `json:"hard"`
	Soft uint64 `json:"soft"`
}

// Root is the container's root file system.
type Root struct {
	Path     string `json:"path"`
	Readonly bool   `json:"readonly"`
}

// Mount is one entry of mounts.
type Mount struct {
	Destination string   `json:"destination"`
	Type        string   `json:"type"`
	Source      string   `json:"source"`
	Options     []string `json:"options"`
}

// Hook is one program a lifecycle point runs, given the state on stdin.
type Hook struct {
	Path    string   `json:"path"`
	Args    []string `json:"args"`
	Env     []string `json:"env"`
	Timeout *int     `json:"timeout"`
}

// Hooks are the lifecycle's points.
type Hooks struct {
	Prestart        []Hook `json:"prestart"`
	CreateRuntime   []Hook `json:"createRuntime"`
	CreateContainer []Hook `json:"createContainer"`
	StartContainer  []Hook `json:"startContainer"`
	Poststart       []Hook `json:"poststart"`
	Poststop        []Hook `json:"poststop"`
}

// Linux is the platform's part.
type Linux struct {
	Namespaces        []Namespace       `json:"namespaces"`
	UIDMappings       []IDMapping       `json:"uidMappings"`
	GIDMappings       []IDMapping       `json:"gidMappings"`
	Devices           []Device          `json:"devices"`
	CgroupsPath       string            `json:"cgroupsPath"`
	Resources         *Resources        `json:"resources"`
	Sysctl            map[string]string `json:"sysctl"`
	Seccomp           *seccomp.Profile  `json:"seccomp"`
	RootfsPropagation string            `json:"rootfsPropagation"`
	MaskedPaths       []string          `json:"maskedPaths"`
	ReadonlyPaths     []string          `json:"readonlyPaths"`
	MountLabel        string            `json:"mountLabel"`
}

// Namespace is one namespace: new, or joined by path.
type Namespace struct {
	Type string `json:"type"`
	Path string `json:"path"`
}

// IDMapping is one line of a uid_map or gid_map.
type IDMapping struct {
	ContainerID uint32 `json:"containerID"`
	HostID      uint32 `json:"hostID"`
	Size        uint32 `json:"size"`
}

// Device is a device node the container should have.
type Device struct {
	Type     string  `json:"type"`
	Path     string  `json:"path"`
	Major    int64   `json:"major"`
	Minor    int64   `json:"minor"`
	FileMode *uint32 `json:"fileMode"`
	UID      *uint32 `json:"uid"`
	GID      *uint32 `json:"gid"`
}

// Parse reads config.json and checks what the runtime needs of it.
func Parse(b []byte) (*Spec, error) {
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("config.json: %v", err)
	}
	if !strings.HasPrefix(s.OCIVersion, "1.") {
		return nil, fmt.Errorf("config.json: ociVersion %q: want 1.x", s.OCIVersion)
	}
	if s.Root == nil || s.Root.Path == "" {
		return nil, fmt.Errorf("config.json: no root.path")
	}
	if s.Process != nil && len(s.Process.Args) == 0 { // no process at all is allowed until start
		return nil, fmt.Errorf("config.json: no process.args")
	}
	if s.Linux == nil {
		s.Linux = &Linux{}
	}
	if s.Process != nil {
		if err := CheckProcess(s.Process); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

// ParseProcess reads exec's process.json.
func ParseProcess(b []byte) (*Process, error) {
	var p Process
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("process.json: %v", err)
	}
	if len(p.Args) == 0 {
		return nil, fmt.Errorf("process.json: no args")
	}
	return &p, CheckProcess(&p)
}

// CheckProcess refuses what the process cannot be given.
func CheckProcess(p *Process) error {
	if p.Cwd != "" && !strings.HasPrefix(p.Cwd, "/") {
		return fmt.Errorf("process.cwd %q is not absolute", p.Cwd)
	}
	if _, err := ProcessCaps(p.Capabilities); err != nil {
		return err
	}
	for _, r := range p.Rlimits {
		if _, ok := rlimits[r.Type]; !ok {
			return fmt.Errorf("process.rlimits: unknown %q", r.Type)
		}
		if r.Soft > r.Hard {
			return fmt.Errorf("process.rlimits: %s soft %d above hard %d", r.Type, r.Soft, r.Hard)
		}
	}
	return nil
}

// Notes are what Burrow ignores in s, for the log.
func (s *Spec) Notes() []string {
	var n []string
	if s.Process == nil {
		return n
	}
	if p := s.Process; p.ApparmorProfile != "" {
		n = append(n, "apparmor profile "+p.ApparmorProfile+" ignored: Burrow has no AppArmor")
	}
	if p := s.Process; p.SelinuxLabel != "" {
		n = append(n, "selinux label ignored: Burrow has no SELinux")
	}
	if s.Linux.MountLabel != "" {
		n = append(n, "mount label ignored: Burrow has no SELinux")
	}
	return n
}
