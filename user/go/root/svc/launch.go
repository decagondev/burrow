package main

// launch.go - `svc -launch <name>` (W38-S06): the child svc forks for a
// service, already in its own session with its output on svc's pipe. It
// applies the service's sandbox on one locked thread, in this order, and
// then executes the program from that thread: rlimits; the Landlock
// domain (while still root, so CAP_SYS_ADMIN allows it without
// no_new_privs); the bounding set; the user's groups and ids (keeping
// capabilities across the change); the capability sets and the ambient
// set; no_new_privs; the seccomp filter last, as it may refuse the calls
// before it. Any step that fails ends the launch with status 70, before
// the program runs. The parent's death signal is asked for again after
// the ids change (which clears it), so a service never outlives svc.
// Never changes svc's own process.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"burrow/user/go/seccomp"
)

const launchFailed = 70 // EX_SOFTWARE: the sandbox could not be applied

// svcPID is the supervisor that forked this launch.
var svcPID = os.Getppid()

// ids is who the service runs as.
type ids struct {
	uid, gid int
	home     string
}

func lookupIDs(c *Conf) (ids, error) {
	name := c.User
	if name == "" {
		name = "root"
	}
	u, err := user.Lookup(name)
	if err != nil {
		return ids{}, err
	}
	who := ids{home: u.HomeDir}
	who.uid, _ = strconv.Atoi(u.Uid)
	who.gid, _ = strconv.Atoi(u.Gid)
	if c.Group != "" {
		g, err := user.LookupGroup(c.Group)
		if err != nil {
			return ids{}, err
		}
		who.gid, _ = strconv.Atoi(g.Gid)
	}
	return who, nil
}

// launch applies c's sandbox and executes its program; it returns only on
// failure.
func launch(c *Conf) error {
	runtime.LockOSThread()
	who, err := lookupIDs(c)
	if err != nil {
		return fmt.Errorf("user: %v", err)
	}
	var prog []seccomp.Insn
	if c.Seccomp != "" { // compiled first: reading the profile may need what seccomp then refuses
		if prog, err = compileProfile(c); err != nil {
			return fmt.Errorf("seccomp %s: %v", c.Seccomp, err)
		}
	}
	for _, l := range c.Limits {
		lim := [2]uint64{l.Soft, l.Hard}
		if _, _, e := syscall.RawSyscall6(syscall.SYS_PRLIMIT64, 0, uintptr(l.Resource), uintptr(unsafe.Pointer(&lim)), 0, 0, 0); e != 0 {
			return fmt.Errorf("rlimit %d: %v", l.Resource, e)
		}
	}
	if len(c.Jail) > 0 { // W39-S07: the jail is the sandbox; jail run needs root to make it
		args := append(append([]string{"jail", "run", "--name", c.Name}, c.Jail...), "--")
		args = append(args, c.Exec...)
		env := append([]string{"PATH=/bin:/usr/bin:/sbin:/usr/sbin", "HOME=/", "SVC_NAME=" + c.Name}, withLang(c.Env)...)
		return fmt.Errorf("exec /bin/jail: %v", syscall.Exec("/bin/jail", args, env))
	}
	if len(c.Landlock) > 0 || c.TCPSet {
		if err := restrict(c); err != nil {
			return fmt.Errorf("landlock: %v", err)
		}
	}
	if err := becomeUser(c, who); err != nil {
		return err
	}
	if err := prctl(prSetPdeathsig, uintptr(syscall.SIGKILL)); err != nil { // changed ids cleared ForkExec's
		return fmt.Errorf("pdeathsig: %v", err)
	}
	if os.Getppid() != svcPID { // svc died before that: no one supervises this launch
		return fmt.Errorf("svc (pid %d) is gone", svcPID)
	}
	if c.NoNewPrivs {
		if err := prctl(prSetNoNewPrivs, 1); err != nil {
			return fmt.Errorf("no_new_privs: %v", err)
		}
	}
	if prog != nil {
		if err := installFilter(prog); err != nil {
			return fmt.Errorf("seccomp: %v", err)
		}
	}
	env := append([]string{"PATH=/bin:/usr/bin:/sbin:/usr/sbin", "HOME=" + who.home, "SVC_NAME=" + c.Name}, withLang(c.Env)...)
	return fmt.Errorf("exec %s: %v", c.Exec[0], syscall.Exec(c.Exec[0], c.Exec, env))
}

// withLang is a service's own variables, with the UTF-8 locale a login has
// (W56-S01) unless they set LANG: libc takes the first of two.
func withLang(env []string) []string {
	for _, kv := range env {
		if strings.HasPrefix(kv, "LANG=") {
			return env
		}
	}
	return append([]string{"LANG=C.UTF-8"}, env...)
}

// becomeUser narrows the capabilities and changes ids. Root without a
// caps line keeps everything; with one, root keeps only those; another
// user gets exactly its caps line's, through the ambient set.
func becomeUser(c *Conf, who ids) error {
	root := who.uid == 0
	if root && !c.CapsSet && who.gid == 0 {
		return nil
	}
	if c.CapsSet || !root {
		if err := dropBounding(c.Caps); err != nil {
			return fmt.Errorf("bounding set: %v", err)
		}
	}
	if err := prctl(prSetKeepcaps, 1); err != nil {
		return fmt.Errorf("keepcaps: %v", err)
	}
	gids := []uint32{uint32(who.gid)}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETGROUPS, 1, uintptr(unsafe.Pointer(&gids[0])), 0); e != 0 {
		return fmt.Errorf("setgroups: %v", e)
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESGID, uintptr(who.gid), uintptr(who.gid), uintptr(who.gid)); e != 0 {
		return fmt.Errorf("setresgid: %v", e)
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, uintptr(who.uid), uintptr(who.uid), uintptr(who.uid)); e != 0 {
		return fmt.Errorf("setresuid: %v", e)
	}
	if !c.CapsSet && root {
		return nil
	}
	if err := setCaps(c.Caps); err != nil {
		return fmt.Errorf("capset: %v", err)
	}
	if !root {
		if err := raiseAmbient(c.Caps); err != nil {
			return fmt.Errorf("ambient: %v", err)
		}
	}
	return nil
}

func compileProfile(c *Conf) ([]seccomp.Insn, error) {
	b, err := os.ReadFile(c.Seccomp)
	if err != nil {
		return nil, err
	}
	p, err := seccomp.Parse(b)
	if err != nil {
		return nil, err
	}
	env := seccomp.Env{Caps: map[string]bool{}, Kernel: [2]int{6, 6}}
	for _, n := range seccomp.DefaultCaps {
		env.Caps[n] = true
	}
	for _, n := range c.Caps {
		env.Caps[strings.ToUpper(CapName(n))] = true
	}
	seccomp.AllowNarrowing(p) // a service may still pledge and unveil itself (W38-S07)
	return seccomp.Compile(p, env)
}

const (
	sysSeccomp    = 317
	setModeFilter = 1
)

func installFilter(prog []seccomp.Insn) error {
	code := seccomp.Bytes(prog)
	fprog := struct {
		len uint16
		_   [6]byte
		ptr unsafe.Pointer
	}{len: uint16(len(prog)), ptr: unsafe.Pointer(&code[0])}
	_, _, e := syscall.RawSyscall(sysSeccomp, setModeFilter, 0, uintptr(unsafe.Pointer(&fprog)))
	runtime.KeepAlive(code)
	if e != 0 {
		return e
	}
	return nil
}
