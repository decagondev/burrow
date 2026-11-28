package main

// caps.go - Linux's capabilities for launch.go (W38-S06): names, the
// bounding set's drops, capset and the ambient set, each a raw call on the
// launching thread (on Linux capabilities are per thread, and execve keeps
// the calling thread's). Never touches another process.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var capNames = []string{
	"chown", "dac_override", "dac_read_search", "fowner", "fsetid", "kill", "setgid", "setuid",
	"setpcap", "linux_immutable", "net_bind_service", "net_broadcast", "net_admin", "net_raw",
	"ipc_lock", "ipc_owner", "sys_module", "sys_rawio", "sys_chroot", "sys_ptrace", "sys_pacct",
	"sys_admin", "sys_boot", "sys_nice", "sys_resource", "sys_time", "sys_tty_config", "mknod",
	"lease", "audit_write", "audit_control", "setfcap", "mac_override", "mac_admin", "syslog",
	"wake_alarm", "block_suspend", "audit_read", "perfmon", "bpf", "checkpoint_restore",
}

const capLast = 40 // CAP_CHECKPOINT_RESTORE

// capNumber reads a capability's name, with or without "cap_", any case.
func capNumber(name string) (int, bool) {
	n := strings.TrimPrefix(strings.ToLower(name), "cap_")
	for i, c := range capNames {
		if c == n {
			return i, true
		}
	}
	return 0, false
}

// CapName is cap's name as Linux's tools print it.
func CapName(c int) string {
	if c >= 0 && c < len(capNames) {
		return "cap_" + capNames[c]
	}
	return "cap_" + strconv.Itoa(c)
}

const (
	prCapbsetDrop     = 24
	prSetKeepcaps     = 8
	prSetNoNewPrivs   = 38
	prSetPdeathsig    = 1
	prCapAmbient      = 47
	prCapAmbientRaise = 2
	capVersion3       = 0x20080522
)

func prctl(op, a uintptr) error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, op, a, 0, 0, 0, 0); e != 0 {
		return e
	}
	return nil
}

// dropBounding drops every capability not in keep from the bounding set.
func dropBounding(keep []int) error {
	in := mask(keep)
	for c := 0; c <= capLast; c++ {
		if in&(1<<c) != 0 {
			continue
		}
		if err := prctl(prCapbsetDrop, uintptr(c)); err != nil && err != syscall.EINVAL {
			return err // EINVAL: a capability this kernel does not know
		}
	}
	return nil
}

// setCaps makes caps the effective, permitted and inheritable sets.
func setCaps(caps []int) error {
	m := mask(caps)
	hdr := struct{ version, pid uint32 }{capVersion3, 0}
	var data [2]struct{ effective, permitted, inheritable uint32 }
	for i := range data {
		v := uint32(m >> (32 * i))
		data[i].effective, data[i].permitted, data[i].inheritable = v, v, v
	}
	if _, _, e := syscall.RawSyscall(syscall.SYS_CAPSET, uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0); e != 0 {
		return e
	}
	return nil
}

// raiseAmbient puts caps in the ambient set, so a non-root program keeps
// them across execve.
func raiseAmbient(caps []int) error {
	for _, c := range caps {
		if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, prCapAmbient, prCapAmbientRaise, uintptr(c), 0, 0, 0); e != 0 {
			return e
		}
	}
	return nil
}

func mask(caps []int) uint64 {
	var m uint64
	for _, c := range caps {
		m |= 1 << c
	}
	return m
}
