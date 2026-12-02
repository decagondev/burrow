// Command burrow-oci is Burrow's OCI runtime (W41): podman and conmon call it
// as they call runc, and it builds each container from W39's jail through
// Linux's own calls (clone3's namespaces, mount, pivot_root, cgroup v2,
// capabilities, seccomp), never a Burrow-private one, so what works for it
// works for crun later. W41-S01 gave it its command line, version and
// features, which `podman version` and `podman info` ask for; W41-S05
// create, start, state, kill, delete, exec and list (create.go, init.go,
// commands.go, exec.go), from config.json through the pure spec package.
// Never touches a container it did not make (its state lives under --root).
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01, S05), ADR-0019.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"burrow/user/go/root/burrow-oci/spec"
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
	if len(os.Args) > 1 { // this program's own children (create's init, exec's process)
		switch os.Args[1] {
		case "-init":
			os.Exit(initMain(os.Args[2:]))
		case "-exec":
			os.Exit(execMain(os.Args[2:]))
		}
	}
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
	case "create", "start", "state", "kill", "delete", "list":
		ops := map[string]func([]string) error{"create": o.create, "start": o.start, "state": o.state,
			"kill": o.kill, "delete": o.delete, "list": o.list}
		if err := ops[cmd](args[1:]); err != nil {
			fail(o, "burrow-oci: %s: %v", cmd, err)
		}
	case "exec":
		code, err := o.exec(args[1:])
		if err != nil {
			fail(o, "burrow-oci: exec: %v", err)
		}
		os.Exit(code)
	case "run", "ps", "pause", "resume", "update", "checkpoint", "restore", "events":
		fail(o, "burrow-oci: %s is not implemented (podman does not need it)", cmd)
	default:
		fail(o, "burrow-oci: unknown command %q", cmd)
	}
}

// globals takes runc's global flags (--root DIR or --root=DIR, --log,
// --log-format, --debug, --systemd-cgroup, --rootless) off the front of args.
func globals(args []string) (options, []string) {
	o := options{root: defaultRoot(), logFormat: "text"}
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
			"capabilities": spec.CapNames,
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

// logf writes a line to --log (JSON with --log-format json), as runc's
// logrus does; without --log it says nothing.
func (o options) logf(level, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if o.log == "" { // no log asked for: notes stay quiet, as runc's do (an error still reaches stderr through fail)
		return
	}
	f, err := os.OpenFile(o.log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if o.logFormat == "json" {
		b, _ := json.Marshal(map[string]string{"level": level, "msg": msg, "time": time.Now().UTC().Format(time.RFC3339Nano)})
		f.Write(append(b, '\n'))
		return
	}
	fmt.Fprintf(f, "%s: %s\n", level, msg)
}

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

// defaultRoot is where container state lives without --root: as runc's,
// $XDG_RUNTIME_DIR/burrow-oci when run rootless (W41-S09: a user, or root
// in a user namespace that does not map the host's root, as rootless
// podman runs it), else /run/burrow-oci.
func defaultRoot() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" && rootless() {
		return filepath.Join(dir, "burrow-oci")
	}
	return "/run/burrow-oci"
}

// rootless says whether burrow-oci runs without the host's root: as a
// user, or as root in a user namespace that does not map it (W41-S09).
func rootless() bool { return os.Geteuid() != 0 || !hostRoot() }

// hostRoot says whether this process's user namespace maps the host's root
// (the initial namespace's identity map does).
func hostRoot() bool {
	b, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[1] == "0" {
			return true
		}
	}
	return false
}
