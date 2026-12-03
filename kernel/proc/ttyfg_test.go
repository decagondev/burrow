package proc_test

// ttyfg_test.go - W41-S10, BUG-0144: after setsid a process has no
// controlling terminal, so /dev/tty is ENXIO and TIOCSPGRP on the console
// (opened by name) is ENOTTY; a console process may make its own group
// the foreground but not another session's (EPERM).

import (
	"encoding/binary"
	"syscall"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/tty"
)

func TestBug0144NoTerminalNoForeground(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	p := r.spawn()
	term.SetForeground(p.PGID)
	const nrOpen, nrIoctl, nrFork, nrSetsid, tiocspgrp = 2, 16, 57, 112, 0x5410
	devTTY := r.str(p, scratch, "/dev/tty")
	tty1 := r.str(p, scratch+64, "/dev/tty1")
	child := r.call(p, nrFork)
	kid := r.newestThread(p.TID())
	do := func(nr uint64, args ...uint64) int64 {
		var a [6]uint64
		copy(a[:], args)
		r.nu.Inject(proc.Request{TID: kid, Nr: nr, Args: a})
		return r.await(kid)
	}
	if e := do(nrSetsid); e != child {
		t.Fatalf("setsid = %d, want %d", e, child)
	}
	if e := do(nrOpen, devTTY, 2); e != -int64(syscall.ENXIO) {
		t.Errorf("/dev/tty with no controlling terminal = %d, want ENXIO", e)
	}
	fd := do(nrOpen, tty1, 2)
	if fd < 0 {
		t.Fatalf("open /dev/tty1 = %d", fd)
	}
	var pg [4]byte
	binary.LittleEndian.PutUint32(pg[:], uint32(child))
	if e := do(nrIoctl, uint64(fd), tiocspgrp, scratch+128); e != -int64(syscall.ENOTTY) {
		t.Errorf("TIOCSPGRP on a terminal that is not its own = %d, want ENOTTY", e)
	}
	if got := term.Foreground(); got != p.PGID {
		t.Errorf("the console's foreground = %d, want %d still", got, p.PGID)
	}
	own := r.call(p, nrOpen, devTTY, 2)
	if own < 0 {
		t.Fatalf("the console process's /dev/tty = %d", own)
	}
	r.put(p, scratch+128, pg[:])
	if e := r.call(p, nrIoctl, uint64(own), tiocspgrp, scratch+128); e != -int64(syscall.EPERM) {
		t.Errorf("TIOCSPGRP to another session's group = %d, want EPERM", e)
	}
	binary.LittleEndian.PutUint32(pg[:], uint32(p.PGID))
	r.put(p, scratch+128, pg[:])
	if e := r.call(p, nrIoctl, uint64(own), tiocspgrp, scratch+128); e != 0 {
		t.Errorf("TIOCSPGRP to its own group = %d, want 0", e)
	}
}
