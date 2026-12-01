// Command burrow-oci is Burrow's OCI runtime (W41): podman and conmon call it
// as they call runc, and it builds each container from W39's jail through
// Linux's own calls (clone3's namespaces, mount, pivot_root, cgroup v2,
// capabilities, seccomp), never a Burrow-private one, so what works for it
// works for crun later. W41-S01 is its command line, version and features,
// which `podman version` and `podman info` ask for; create, start, state,
// kill and delete come with W41-S05. Never touches a container it did not
// make (its state lives under --root).
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01, S05), ADR-0019.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const (
	version     = "0.1.0"
	specVersion = "1.2.1" // the runtime specification it implements
)

// options are runc's global flags, which podman and conmon pass before the command.
type options struct {
	root, log, logFormat string
	debug                bool
}

func main() {
	o, args := globals(os.Args[1:])
	if len(args) == 0 {
		usage()
		os.Exit(1)
	}
	switch cmd := args[0]; cmd {
	case "--version", "-v", "version":
		fmt.Printf("burrow-oci version %s\nspec: %s\n", version, specVersion)
	case "features":
		features()
	case "create", "start", "run", "state", "kill", "delete", "exec", "list", "ps", "pause", "resume", "update", "checkpoint", "restore":
		fail(o, "burrow-oci: %s comes with W41-S05", cmd)
	default:
		fail(o, "burrow-oci: unknown command %q", cmd)
	}
}

// globals takes runc's global flags (--root DIR or --root=DIR, --log,
// --log-format, --debug, --systemd-cgroup, --rootless) off the front of args.
func globals(args []string) (options, []string) {
	o := options{root: "/run/burrow-oci", logFormat: "text"}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "-v" && args[0] != "--version" {
		name, value, hasValue := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
		args = args[1:]
		take := func() string {
			if hasValue {
				return value
			}
			if len(args) == 0 {
				return ""
			}
			v := args[0]
			args = args[1:]
			return v
		}
		switch name {
		case "root":
			o.root = take()
		case "log":
			o.log = take()
		case "log-format":
			o.logFormat = take()
		case "debug":
			o.debug = true
		case "systemd-cgroup", "rootless", "no-pivot", "no-new-keyring":
			if hasValue {
				_ = value
			}
		}
	}
	return o, args
}

// features prints the runtime spec's features document.
func features() {
	f := map[string]any{
		"ociVersionMin": "1.0.0",
		"ociVersionMax": specVersion,
		"hooks":         []string{"prestart", "createRuntime", "createContainer", "startContainer", "poststart", "poststop"},
		"mountOptions":  []string{"bind", "rbind", "ro", "rw", "nosuid", "nodev", "noexec", "private", "rprivate", "shared", "rshared", "slave", "rslave"},
		"linux": map[string]any{
			"namespaces":   []string{"cgroup", "ipc", "mount", "network", "pid", "uts"},
			"capabilities": capabilityNames,
			"cgroup":       map[string]any{"v1": false, "v2": true, "systemd": false},
			"seccomp":      map[string]any{"enabled": true, "actions": []string{"SCMP_ACT_ALLOW", "SCMP_ACT_ERRNO", "SCMP_ACT_KILL", "SCMP_ACT_KILL_PROCESS", "SCMP_ACT_KILL_THREAD", "SCMP_ACT_LOG", "SCMP_ACT_TRACE", "SCMP_ACT_TRAP"}},
			"apparmor":     map[string]any{"enabled": false},
			"selinux":      map[string]any{"enabled": false},
		},
		"annotations": map[string]string{"io.github.burrow.runtime": "burrow-oci " + version},
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	fmt.Println(string(b))
}

// capabilityNames are Linux's, in number order (CAP_CHOWN .. CAP_CHECKPOINT_RESTORE).
var capabilityNames = []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_DAC_READ_SEARCH", "CAP_FOWNER", "CAP_FSETID", "CAP_KILL",
	"CAP_SETGID", "CAP_SETUID", "CAP_SETPCAP", "CAP_LINUX_IMMUTABLE", "CAP_NET_BIND_SERVICE", "CAP_NET_BROADCAST",
	"CAP_NET_ADMIN", "CAP_NET_RAW", "CAP_IPC_LOCK", "CAP_IPC_OWNER", "CAP_SYS_MODULE", "CAP_SYS_RAWIO", "CAP_SYS_CHROOT",
	"CAP_SYS_PTRACE", "CAP_SYS_PACCT", "CAP_SYS_ADMIN", "CAP_SYS_BOOT", "CAP_SYS_NICE", "CAP_SYS_RESOURCE", "CAP_SYS_TIME",
	"CAP_SYS_TTY_CONFIG", "CAP_MKNOD", "CAP_LEASE", "CAP_AUDIT_WRITE", "CAP_AUDIT_CONTROL", "CAP_SETFCAP", "CAP_MAC_OVERRIDE",
	"CAP_MAC_ADMIN", "CAP_SYSLOG", "CAP_WAKE_ALARM", "CAP_BLOCK_SUSPEND", "CAP_AUDIT_READ", "CAP_PERFMON", "CAP_BPF",
	"CAP_CHECKPOINT_RESTORE"}

// fail reports msg as runc does: to stderr, and to --log as JSON when asked.
func fail(o options, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintln(os.Stderr, msg)
	if o.log != "" {
		if f, err := os.OpenFile(o.log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
			if o.logFormat == "json" {
				b, _ := json.Marshal(map[string]string{"level": "error", "msg": msg})
				f.Write(append(b, '\n'))
			} else {
				fmt.Fprintln(f, msg)
			}
			f.Close()
		}
	}
	os.Exit(1)
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: burrow-oci [--root DIR] [--log FILE] [--log-format text|json] <command> [arguments]")
}
