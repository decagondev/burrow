package main

// process.go - the last steps before a container's program (create's
// init and exec's process alike), on one locked thread as runc's
// finalize: rlimits, oom_score_adj, umask, the bounding set, the groups
// and ids with capabilities kept across them, the capability sets and the
// ambient set, no_new_privs, the seccomp filter (before the id change
// when no_new_privs is off, since it then needs CAP_SYS_ADMIN), the
// working directory, and execve. Never returns on success.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"burrow/user/go/root/burrow-oci/spec"
	"burrow/user/go/seccomp"
)

const (
	prCapbsetDrop     = 24
	prSetKeepcaps     = 8
	prSetNoNewPrivs   = 38
	prCapAmbient      = 47
	prCapAmbientRaise = 2
	capVersion3       = 0x20080522
	sysSeccomp        = 317
	seccompSetFilter  = 1
	defaultPath       = "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
)

func prctl(op, a uintptr) error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, op, a, 0, 0, 0, 0); e != 0 {
		return e
	}
	return nil
}

// compileSeccomp is the container's filter, or nil.
func compileSeccomp(p *seccomp.Profile, caps spec.Caps) ([]seccomp.Insn, error) {
	if p == nil {
		return nil, nil
	}
	env := seccomp.Env{Caps: map[string]bool{}, Kernel: [2]int{6, 6}}
	for _, n := range spec.Names(caps.Effective | caps.Bounding) {
		env.Caps[n] = true
	}
	return seccomp.Compile(p, env)
}

// keepGroups: podman's --group-add keep-groups (W60-S04), which asks by this
// annotation, crun's: the program keeps the groups its caller has outside,
// since a user namespace cannot name them (burrow-apk: the microphone).
func keepGroups(s *spec.Spec) bool {
	v := s.Annotations["run.oci.keep_original_groups"]
	return v != "" && v != "0"
}

// finish turns this thread into p and executes it.
func finish(p *spec.Process, filter []seccomp.Insn, keep bool) error {
	runtime.LockOSThread()
	caps, err := spec.ProcessCaps(p.Capabilities)
	if err != nil {
		return err
	}
	for _, r := range p.Rlimits {
		n, _ := spec.RlimitNumber(r.Type)
		// syscall.Setrlimit, not a raw prlimit: Go raised its own soft
		// RLIMIT_NOFILE at start and restores it in Exec unless told so
		if err := syscall.Setrlimit(n, &syscall.Rlimit{Cur: r.Soft, Max: r.Hard}); err != nil {
			return fmt.Errorf("rlimit %s: %v", r.Type, err)
		}
	}
	if p.OOMScoreAdj != nil {
		os.WriteFile("/proc/self/oom_score_adj", []byte(fmt.Sprint(*p.OOMScoreAdj)), 0) // absent on Burrow: no OOM scores
	}
	if p.User.Umask != nil {
		syscall.Umask(int(*p.User.Umask))
	}
	if !p.NoNewPrivileges && filter != nil {
		if err := installFilter(filter); err != nil {
			return fmt.Errorf("seccomp: %v", err)
		}
	}
	if err := becomeUser(p.User, caps, keep); err != nil {
		return err
	}
	if p.NoNewPrivileges {
		if err := prctl(prSetNoNewPrivs, 1); err != nil {
			return fmt.Errorf("no_new_privs: %v", err)
		}
		if filter != nil {
			if err := installFilter(filter); err != nil {
				return fmt.Errorf("seccomp: %v", err)
			}
		}
	}
	cwd := p.Cwd
	if cwd == "" {
		cwd = "/"
	}
	if err := syscall.Chdir(cwd); err != nil {
		return fmt.Errorf("chdir %s: %v", cwd, err)
	}
	prog, err := lookPath(p.Args[0], p.Env)
	if err != nil {
		return err
	}
	writePidsMax() // pidslimit.go: the limit in place before the program runs
	return fmt.Errorf("exec %s: %v", p.Args[0], syscall.Exec(prog, p.Args, p.Env))
}

// becomeUser narrows the bounding set, changes the ids keeping the
// capabilities, then sets the five sets. With keep the groups stay as
// they are.
func becomeUser(u spec.User, c spec.Caps, keep bool) error {
	for n := 0; n <= spec.CapLast; n++ {
		if c.Bounding&(1<<n) == 0 {
			if err := prctl(prCapbsetDrop, uintptr(n)); err != nil && err != syscall.EINVAL {
				return fmt.Errorf("bounding set: drop %d: %v", n, err)
			}
		}
	}
	if err := prctl(prSetKeepcaps, 1); err != nil {
		return fmt.Errorf("keepcaps: %v", err)
	}
	if !keep {
		if err := setGroups(u.AdditionalGids); err != nil {
			return err
		}
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESGID, uintptr(u.GID), uintptr(u.GID), uintptr(u.GID)); e != 0 {
		return fmt.Errorf("setresgid %d: %v", u.GID, e)
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, uintptr(u.UID), uintptr(u.UID), uintptr(u.UID)); e != 0 {
		return fmt.Errorf("setresuid %d: %v", u.UID, e)
	}
	hdr := struct{ version, pid uint32 }{capVersion3, 0}
	var data [2]struct{ effective, permitted, inheritable uint32 }
	for i := range data {
		data[i].effective = uint32(c.Effective >> (32 * i))
		data[i].permitted = uint32(c.Permitted >> (32 * i))
		data[i].inheritable = uint32(c.Inheritable >> (32 * i))
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_CAPSET, uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0); e != 0 {
		return fmt.Errorf("capset: %v", e)
	}
	for n := 0; n <= spec.CapLast; n++ {
		if c.Ambient&(1<<n) != 0 {
			if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, prCapAmbient, prCapAmbientRaise, uintptr(n), 0, 0, 0); e != 0 {
				return fmt.Errorf("ambient %s: %v", spec.CapNames[n], e)
			}
		}
	}
	return nil
}

func setGroups(gids []uint32) error {
	var gp uintptr
	if len(gids) > 0 {
		gp = uintptr(unsafe.Pointer(&gids[0]))
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETGROUPS, uintptr(len(gids)), gp, 0); e != 0 {
		return fmt.Errorf("setgroups: %v", e)
	}
	return nil
}

func installFilter(prog []seccomp.Insn) error {
	code := seccomp.Bytes(prog)
	fprog := struct {
		len uint16
		_   [6]byte
		ptr unsafe.Pointer
	}{len: uint16(len(prog)), ptr: unsafe.Pointer(&code[0])}
	_, _, e := syscall.RawSyscall(sysSeccomp, seccompSetFilter, 0, uintptr(unsafe.Pointer(&fprog)))
	runtime.KeepAlive(code)
	if e != 0 {
		return e
	}
	return nil
}

// lookPath finds name in the process's PATH (in the container's tree).
func lookPath(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	path := defaultPath
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			path = e
		}
	}
	for _, dir := range strings.Split(strings.TrimPrefix(path, "PATH="), ":") {
		if dir == "" {
			dir = "."
		}
		f := filepath.Join(dir, name)
		if st, err := os.Stat(f); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return f, nil
		}
	}
	return "", fmt.Errorf("exec %s: not found in %s", name, path)
}
