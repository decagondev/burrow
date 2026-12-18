package spec

// proc.go - the namespaces, capabilities, rlimits and signals of a config
// as numbers. Pure. A namespace Burrow lacks (time) is an error, never
// skipped: a container must not run with less isolation than it asked
// for. A new user namespace (W52-S03) needs both maps; joining one by path
// is refused. Docs: WAVE-41-oci-podman.md (S05), WAVE-52 (S03).

import (
	"fmt"
	"strconv"
	"strings"
)

// Linux's clone flags for the namespaces.
const (
	CloneNewNS     = 0x00020000
	CloneNewCgroup = 0x02000000
	CloneNewUTS    = 0x04000000
	CloneNewIPC    = 0x08000000
	CloneNewUser   = 0x10000000
	CloneNewPID    = 0x20000000
	CloneNewNet    = 0x40000000
)

var nsFlags = map[string]uintptr{
	"mount": CloneNewNS, "cgroup": CloneNewCgroup, "uts": CloneNewUTS, "ipc": CloneNewIPC,
	"pid": CloneNewPID, "network": CloneNewNet, "user": CloneNewUser,
}

// NSFile is a namespace's name under /proc/<pid>/ns.
var NSFile = map[string]string{
	"mount": "mnt", "cgroup": "cgroup", "uts": "uts", "ipc": "ipc", "pid": "pid", "network": "net", "user": "user",
}

// NSJoin is a namespace entered by its path.
type NSJoin struct {
	Type, Path string
	Flag       uintptr
}

// Namespaces are the flags of the new ones at clone (the cgroup one
// apart: it is made after the process joins its cgroup) and the ones to
// join, in the config's order.
func Namespaces(l *Linux) (clone uintptr, newCgroup bool, joins []NSJoin, err error) {
	seen := map[string]bool{}
	for _, ns := range l.Namespaces {
		f, ok := nsFlags[ns.Type]
		switch {
		case ns.Type == "time":
			return 0, false, nil, fmt.Errorf("namespace %q: not yet on Burrow", ns.Type)
		case ns.Type == "user" && ns.Path != "":
			return 0, false, nil, fmt.Errorf("namespace user by path: not supported")
		case ns.Type == "user" && (len(l.UIDMappings) == 0 || len(l.GIDMappings) == 0):
			return 0, false, nil, fmt.Errorf("namespace user: uidMappings and gidMappings wanted")
		case !ok:
			return 0, false, nil, fmt.Errorf("namespace %q: unknown", ns.Type)
		case seen[ns.Type]:
			return 0, false, nil, fmt.Errorf("namespace %q twice", ns.Type)
		}
		seen[ns.Type] = true
		switch {
		case ns.Path != "" && ns.Type == "pid":
			return 0, false, nil, fmt.Errorf("namespace pid by path: not supported")
		case ns.Path != "":
			joins = append(joins, NSJoin{ns.Type, ns.Path, f})
		case ns.Type == "cgroup":
			newCgroup = true
		default:
			clone |= f
		}
	}
	return clone, newCgroup, joins, nil
}

// Has says whether the config makes or joins a namespace of kind t.
func (l *Linux) Has(t string) bool {
	for _, ns := range l.Namespaces {
		if ns.Type == t {
			return true
		}
	}
	return false
}

// Caps are the five capability sets as masks.
type Caps struct {
	Bounding, Effective, Inheritable, Permitted, Ambient uint64
}

// ProcessCaps reads the sets; no capabilities object means none at all.
func ProcessCaps(c *Capabilities) (Caps, error) {
	var out Caps
	if c == nil {
		return out, nil
	}
	sets := []struct {
		names []string
		mask  *uint64
	}{{c.Bounding, &out.Bounding}, {c.Effective, &out.Effective}, {c.Inheritable, &out.Inheritable},
		{c.Permitted, &out.Permitted}, {c.Ambient, &out.Ambient}}
	for _, s := range sets {
		for _, n := range s.names {
			c, ok := CapNumber(n)
			if !ok {
				return out, fmt.Errorf("capability %q: unknown", n)
			}
			*s.mask |= 1 << c
		}
	}
	return out, nil
}

// CapNames are Linux's capabilities in number order.
var CapNames = []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_DAC_READ_SEARCH", "CAP_FOWNER", "CAP_FSETID", "CAP_KILL",
	"CAP_SETGID", "CAP_SETUID", "CAP_SETPCAP", "CAP_LINUX_IMMUTABLE", "CAP_NET_BIND_SERVICE", "CAP_NET_BROADCAST",
	"CAP_NET_ADMIN", "CAP_NET_RAW", "CAP_IPC_LOCK", "CAP_IPC_OWNER", "CAP_SYS_MODULE", "CAP_SYS_RAWIO", "CAP_SYS_CHROOT",
	"CAP_SYS_PTRACE", "CAP_SYS_PACCT", "CAP_SYS_ADMIN", "CAP_SYS_BOOT", "CAP_SYS_NICE", "CAP_SYS_RESOURCE", "CAP_SYS_TIME",
	"CAP_SYS_TTY_CONFIG", "CAP_MKNOD", "CAP_LEASE", "CAP_AUDIT_WRITE", "CAP_AUDIT_CONTROL", "CAP_SETFCAP", "CAP_MAC_OVERRIDE",
	"CAP_MAC_ADMIN", "CAP_SYSLOG", "CAP_WAKE_ALARM", "CAP_BLOCK_SUSPEND", "CAP_AUDIT_READ", "CAP_PERFMON", "CAP_BPF",
	"CAP_CHECKPOINT_RESTORE"}

// CapLast is the highest capability's number.
const CapLast = 40

// CapNumber reads "CAP_SYS_ADMIN" (any case, with or without "CAP_").
func CapNumber(name string) (int, bool) {
	n := strings.ToUpper(name)
	if !strings.HasPrefix(n, "CAP_") {
		n = "CAP_" + n
	}
	for i, c := range CapNames {
		if c == n {
			return i, true
		}
	}
	return 0, false
}

// Names lists a mask's capabilities by name.
func Names(mask uint64) []string {
	var out []string
	for c := 0; c <= CapLast; c++ {
		if mask&(1<<c) != 0 {
			out = append(out, CapNames[c])
		}
	}
	return out
}

var rlimits = map[string]int{
	"RLIMIT_CPU": 0, "RLIMIT_FSIZE": 1, "RLIMIT_DATA": 2, "RLIMIT_STACK": 3, "RLIMIT_CORE": 4, "RLIMIT_RSS": 5,
	"RLIMIT_NPROC": 6, "RLIMIT_NOFILE": 7, "RLIMIT_MEMLOCK": 8, "RLIMIT_AS": 9, "RLIMIT_LOCKS": 10,
	"RLIMIT_SIGPENDING": 11, "RLIMIT_MSGQUEUE": 12, "RLIMIT_NICE": 13, "RLIMIT_RTPRIO": 14, "RLIMIT_RTTIME": 15,
}

// RlimitNumber is a limit's resource number.
func RlimitNumber(name string) (int, bool) {
	n, ok := rlimits[name]
	return n, ok
}

var signals = map[string]int{
	"HUP": 1, "INT": 2, "QUIT": 3, "ILL": 4, "TRAP": 5, "ABRT": 6, "IOT": 6, "BUS": 7, "FPE": 8, "KILL": 9,
	"USR1": 10, "SEGV": 11, "USR2": 12, "PIPE": 13, "ALRM": 14, "TERM": 15, "STKFLT": 16, "CHLD": 17,
	"CONT": 18, "STOP": 19, "TSTP": 20, "TTIN": 21, "TTOU": 22, "URG": 23, "XCPU": 24, "XFSZ": 25,
	"VTALRM": 26, "PROF": 27, "WINCH": 28, "IO": 29, "POLL": 29, "PWR": 30, "SYS": 31,
}

// Signal reads kill's signal: "SIGTERM", "TERM", "15", "SIGRTMIN+3".
func Signal(s string) (int, error) {
	if n, err := strconv.Atoi(s); err == nil {
		if n < 1 || n > 64 {
			return 0, fmt.Errorf("signal %d out of range", n)
		}
		return n, nil
	}
	name := strings.TrimPrefix(strings.ToUpper(s), "SIG")
	if n, ok := signals[name]; ok {
		return n, nil
	}
	for base, n := range map[string]int{"RTMIN": 34, "RTMAX": 64} {
		rest, ok := strings.CutPrefix(name, base)
		if !ok {
			continue
		}
		off := 0
		if rest != "" {
			v, err := strconv.Atoi(rest)
			if err != nil {
				break
			}
			off = v
		}
		if n+off >= 34 && n+off <= 64 {
			return n + off, nil
		}
	}
	return 0, fmt.Errorf("unknown signal %q", s)
}
