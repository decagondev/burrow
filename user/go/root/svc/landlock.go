package main

// landlock.go - a service's landlock lines as a Landlock domain (W38-S06):
// one ruleset handling ABI 3's file system rights (Linux 6.2 and Burrow)
// and, with landlock_tcp lines, ABI 4's TCP bind and connect by port,
// a path_beneath rule per line, restrict_self on the launching thread. A
// path that does not exist is skipped with a line on stderr (svc's log),
// so one missing directory does not keep a service down.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	sysCreateRuleset = 444
	sysAddRule       = 445
	sysRestrictSelf  = 446
	rulePathBeneath  = 1
	ruleNetPort      = 2
	llBindTCP        = 1
	llConnectTCP     = 2
	oPath            = 0x200000 // O_PATH, which package syscall does not name

	llExecute   = 1 << 0
	llWriteFile = 1 << 1
	llReadFile  = 1 << 2
	llReadDir   = 1 << 3
	llTruncate  = 1 << 14
	llHandled   = 1<<15 - 1                             // EXECUTE..TRUNCATE: ABI 3
	llMake      = llHandled &^ (1<<4 - 1) &^ llTruncate // REMOVE_DIR..REFER
	llFileOnly  = llExecute | llWriteFile | llReadFile | llTruncate
)

// rights turns a landlock line's letters into Landlock's access bits.
func rights(letters string) uint64 {
	var a uint64
	for _, r := range letters {
		switch r {
		case 'r':
			a |= llReadFile | llReadDir
		case 'w':
			a |= llWriteFile | llTruncate
		case 'x':
			a |= llExecute
		case 'c':
			a |= llMake
		}
	}
	return a
}

// restrict makes c's landlock and landlock_tcp lines the thread's domain:
// file system rights handled only with landlock lines, TCP's (ABI 4) only
// with landlock_tcp lines, so the attribute is as short as Linux 6.2's
// when TCP is left alone.
func restrict(c *Conf) error {
	attr := struct{ fs, net uint64 }{}
	size := uintptr(8)
	if len(c.Landlock) > 0 {
		attr.fs = llHandled
	}
	if c.TCPSet {
		attr.net, size = llBindTCP|llConnectTCP, 16
	}
	fd, _, e := syscall.RawSyscall(sysCreateRuleset, uintptr(unsafe.Pointer(&attr)), size, 0)
	if e != 0 {
		return fmt.Errorf("create_ruleset: %v", e)
	}
	defer syscall.Close(int(fd))
	for _, r := range c.Landlock {
		if err := addRule(int(fd), r); err != nil {
			return err
		}
	}
	for _, p := range c.TCPBind {
		if err := addPort(int(fd), llBindTCP, p); err != nil {
			return err
		}
	}
	for _, p := range c.TCPConnect {
		if err := addPort(int(fd), llConnectTCP, p); err != nil {
			return err
		}
	}
	if _, _, e := syscall.RawSyscall(sysRestrictSelf, fd, 0, 0); e != 0 {
		return fmt.Errorf("restrict_self: %v", e)
	}
	return nil
}

func addRule(ruleset int, r Rule) error {
	fi, err := os.Stat(r.Path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "svc: landlock %s: %v (skipped)\n", r.Path, err)
		return nil
	}
	access := rights(r.Rights)
	if !fi.IsDir() {
		access &= llFileOnly
	}
	fd, err := syscall.Open(r.Path, oPath|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open %s: %v", r.Path, err)
	}
	defer syscall.Close(fd)
	var attr [12]byte // struct landlock_path_beneath_attr, packed: u64 allowed, s32 fd
	*(*uint64)(unsafe.Pointer(&attr[0])) = access
	*(*int32)(unsafe.Pointer(&attr[8])) = int32(fd)
	if _, _, e := syscall.RawSyscall6(sysAddRule, uintptr(ruleset), rulePathBeneath, uintptr(unsafe.Pointer(&attr[0])), 0, 0, 0); e != 0 {
		return fmt.Errorf("add_rule %s: %v", r.Path, e)
	}
	return nil
}

func addPort(ruleset int, access uint64, port uint16) error {
	attr := struct{ allowed, port uint64 }{access, uint64(port)} // struct landlock_net_port_attr
	if _, _, e := syscall.RawSyscall6(sysAddRule, uintptr(ruleset), ruleNetPort, uintptr(unsafe.Pointer(&attr)), 0, 0, 0); e != 0 {
		return fmt.Errorf("add_rule port %d: %v", port, e)
	}
	return nil
}
