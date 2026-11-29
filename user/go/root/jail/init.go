package main

// init.go - the jail's first process (W39-S07): made by run with every
// namespace new, it waits for run to place it (its cgroup, its veth end),
// names itself, mounts its tree (the root bound on itself, /proc of its
// pid namespace, a tmpfs /tmp, /dev bound), pivot_roots into it and drops
// the old root, configures its network (lo, its address, the bridge as its
// gateway), drops the capabilities root inside must not have from its
// bounding set, and execs the command as pid 1. Never returns on success.
// Docs: docs/04-plan/waves/WAVE-39-jails.md (S07).

import (
	"fmt"
	"net/netip"
	"os"
	"strings"
	"syscall"
)

// dropped are the capabilities a jail's root lacks: setting the clock,
// restarting, auditing's rules, modules, mounts and namespaces, the network.
var dropped = []int{25, 22, 30, 16, 21, 12} // sys_time, sys_boot, audit_control, sys_module, sys_admin, net_admin

const prCapbsetDrop = 24

func jailInit(args []string) error {
	o, cmd, err := parseRun(args)
	if err != nil {
		return err
	}
	ready := os.NewFile(3, "ready")
	b := make([]byte, 1)
	if n, _ := ready.Read(b); n != 1 {
		return fmt.Errorf("init: run did not place the jail")
	}
	ready.Close()
	if err := syscall.Sethostname([]byte(o.hostname)); err != nil {
		return fmt.Errorf("sethostname: %v", err)
	}
	if err := mountTree(o.root); err != nil {
		return err
	}
	if err := jailNet(o); err != nil {
		return err
	}
	for _, c := range dropped {
		if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prCapbsetDrop, uintptr(c), 0); e != 0 {
			return fmt.Errorf("drop capability %d: %v", c, e)
		}
	}
	path := cmd[0]
	if !strings.Contains(path, "/") {
		path = "/bin/" + path
	}
	env := []string{"PATH=/bin:/sbin:/usr/bin", "HOME=/", "HOSTNAME=" + o.hostname, "TERM=" + os.Getenv("TERM")}
	return syscall.Exec(path, cmd, env)
}

func mountTree(root string) error {
	steps := []struct {
		src, dst, kind string
		flags          uintptr
	}{
		{"", "/", "", syscall.MS_REC | syscall.MS_PRIVATE},
		{root, root, "", syscall.MS_BIND | syscall.MS_REC},
		{"proc", root + "/proc", "proc", syscall.MS_NOSUID | syscall.MS_NODEV | syscall.MS_NOEXEC},
		{"tmpfs", root + "/tmp", "tmpfs", syscall.MS_NOSUID | syscall.MS_NODEV},
		{"/dev", root + "/dev", "", syscall.MS_BIND | syscall.MS_REC},
	}
	for _, s := range steps {
		if err := syscall.Mount(s.src, s.dst, s.kind, s.flags, ""); err != nil {
			return fmt.Errorf("mount %s on %s: %v", s.src, s.dst, err)
		}
	}
	old := root + "/.oldroot"
	os.Mkdir(old, 0o700)
	if err := syscall.PivotRoot(root, old); err != nil {
		return fmt.Errorf("pivot_root %s: %v", root, err)
	}
	if err := syscall.Chdir("/"); err != nil {
		return err
	}
	if err := syscall.Unmount("/.oldroot", syscall.MNT_DETACH); err != nil {
		return fmt.Errorf("umount the old root: %v", err)
	}
	os.Remove("/.oldroot")
	return nil
}

func jailNet(o runOpts) error {
	linkUp("lo")
	if !o.addr.IsValid() {
		return nil
	}
	steps := []func() error{
		func() error { return addAddr(o.inside, o.addr) },
		func() error { return linkUp(o.inside) },
		func() error { return defaultRoute(gateway) },
	}
	for _, s := range steps {
		if err := s(); err != nil {
			return fmt.Errorf("network (%s): %v", o.inside, err)
		}
	}
	return nil
}

var gateway = netip.MustParseAddr("10.99.0.1")
