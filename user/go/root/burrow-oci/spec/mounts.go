package spec

// mounts.go - config.json's mounts as mount(2) steps (Linux's flag
// numbers): the options split into flags, propagation and file-system
// data; a bind's other flags as a remount, since Linux ignores them on
// the bind itself; runtime-only options (tmpcopyup) kept apart. Pure.
// Never lets a destination climb out of the root: ".." is cleaned away
// before it is joined. Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"path"
	"strings"
)

// Linux's mount flags.
const (
	MsRdonly      = 0x1
	MsNosuid      = 0x2
	MsNodev       = 0x4
	MsNoexec      = 0x8
	MsSynchronous = 0x10
	MsRemount     = 0x20
	MsMandlock    = 0x40
	MsDirsync     = 0x80
	MsNoatime     = 0x400
	MsNodiratime  = 0x800
	MsBind        = 0x1000
	MsRec         = 0x4000
	MsSilent      = 0x8000
	MsUnbindable  = 0x20000
	MsPrivate     = 0x40000
	MsSlave       = 0x80000
	MsShared      = 0x100000
	MsRelatime    = 0x200000
	MsStrictatime = 0x1000000
	MsLazytime    = 0x2000000
)

type flagOpt struct {
	clear bool
	flag  uintptr
}

var flagOpts = map[string]flagOpt{
	"ro": {false, MsRdonly}, "rw": {true, MsRdonly}, "nosuid": {false, MsNosuid}, "suid": {true, MsNosuid},
	"nodev": {false, MsNodev}, "dev": {true, MsNodev}, "noexec": {false, MsNoexec}, "exec": {true, MsNoexec},
	"sync": {false, MsSynchronous}, "async": {true, MsSynchronous}, "remount": {false, MsRemount},
	"mand": {false, MsMandlock}, "nomand": {true, MsMandlock}, "dirsync": {false, MsDirsync},
	"noatime": {false, MsNoatime}, "atime": {true, MsNoatime}, "nodiratime": {false, MsNodiratime},
	"diratime": {true, MsNodiratime}, "bind": {false, MsBind}, "rbind": {false, MsBind | MsRec},
	"relatime": {false, MsRelatime}, "norelatime": {true, MsRelatime}, "strictatime": {false, MsStrictatime},
	"nostrictatime": {true, MsStrictatime}, "lazytime": {false, MsLazytime}, "nolazytime": {true, MsLazytime},
	"silent": {false, MsSilent}, "loud": {true, MsSilent},
}

var propOpts = map[string]uintptr{
	"private": MsPrivate, "rprivate": MsPrivate | MsRec, "shared": MsShared, "rshared": MsShared | MsRec,
	"slave": MsSlave, "rslave": MsSlave | MsRec, "unbindable": MsUnbindable, "runbindable": MsUnbindable | MsRec,
}

// remountable are the flags a bind takes only through a remount.
const remountable = MsRdonly | MsNosuid | MsNodev | MsNoexec | MsNoatime | MsNodiratime | MsRelatime | MsStrictatime

// Step is one mount the container gets.
type Step struct {
	Source, Type, Data string
	Target             string  // absolute in the container, cleaned
	Flags              uintptr // the first mount(2)
	Remount            uintptr // a bind's flags, applied by MS_REMOUNT|MS_BIND; 0: none
	Props              []uintptr
	Bind, CopyUp       bool
}

// Options splits mount options into flags, propagation, data and the
// runtime's own (tmpcopyup).
func Options(opts []string) (flags uintptr, props []uintptr, data string, copyUp bool, err error) {
	var rest []string
	for _, o := range opts {
		if f, ok := flagOpts[o]; ok {
			if f.clear {
				flags &^= f.flag
			} else {
				flags |= f.flag
			}
			continue
		}
		if p, ok := propOpts[o]; ok {
			props = append(props, p)
			continue
		}
		switch {
		case o == "tmpcopyup":
			copyUp = true
		case o == "notmpcopyup" || o == "copy-symlink" || o == "z" || o == "Z" || o == "U":
		case o == "idmap" || o == "ridmap" || strings.HasPrefix(o, "idmap="):
			return 0, nil, "", false, fmt.Errorf("mount option %q: no id-mapped mounts on Burrow", o)
		default:
			rest = append(rest, o)
		}
	}
	return flags, props, strings.Join(rest, ","), copyUp, nil
}

// Steps turns the config's mounts into steps, in order.
func Steps(mounts []Mount) ([]Step, error) {
	var out []Step
	for _, m := range mounts {
		if !strings.HasPrefix(m.Destination, "/") {
			return nil, fmt.Errorf("mount destination %q is not absolute", m.Destination)
		}
		flags, props, data, copyUp, err := Options(m.Options)
		if err != nil {
			return nil, err
		}
		s := Step{Source: m.Source, Type: m.Type, Data: data, Target: path.Clean(m.Destination), Props: props, CopyUp: copyUp}
		if s.Type == "cgroup" {
			s.Type = "cgroup2" // Burrow has only the unified hierarchy
		}
		if s.Type == "bind" || flags&MsBind != 0 {
			s.Bind, s.Type, s.Data = true, "", ""
			s.Flags = MsBind | flags&MsRec
			s.Remount = flags & remountable
		} else {
			s.Flags = flags
		}
		if copyUp && s.Type != "tmpfs" {
			return nil, fmt.Errorf("mount %s: tmpcopyup on %q, not tmpfs", m.Destination, m.Type)
		}
		out = append(out, s)
	}
	return out, nil
}

// RootPropagation is the flag the whole tree gets before the root is bound
// (runc's default: rslave, so the host's later mounts still arrive).
func RootPropagation(p string) (uintptr, error) {
	if p == "" {
		return MsSlave | MsRec, nil
	}
	f, ok := propOpts[p]
	if !ok {
		return 0, fmt.Errorf("rootfsPropagation %q: unknown", p)
	}
	return f, nil
}

// Join puts a container path under the root, never above it.
func Join(root, p string) string {
	return path.Join(root, path.Clean("/"+p))
}
