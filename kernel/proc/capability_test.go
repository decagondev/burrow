package proc

// capability_test.go - capability.go's and capprctl.go's rules against
// what Linux's commoncap.c does for the same credentials (W38-S01).

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func user(uid uint32) Cred {
	c := Cred{UID: ids{uid, uid, uid, uid}, GID: ids{uid, uid, uid, uid}}
	c.Caps.setPerm(0)
	c.Caps.setEff(0)
	return c
}

func TestZeroCredIsRoot(t *testing.T) {
	var c Cred
	if c.Caps.perm() != capAll || c.Caps.eff() != capAll || c.Caps.bnd() != capAll || c.Caps.inh != 0 || c.Caps.amb != 0 {
		t.Fatalf("zero Cred: %+v", c.Caps)
	}
	for cp := 0; cp <= capLast; cp++ {
		if !c.capable(cp) {
			t.Errorf("root lacks %d", cp)
		}
	}
}

func TestSetuidDropsCapabilities(t *testing.T) {
	var root Cred
	c := root.clone()
	c.UID.set(1000, true)
	c.fixSetuid(&root)
	if c.Caps.perm() != 0 || c.Caps.eff() != 0 {
		t.Errorf("setuid(1000): %x %x", c.Caps.perm(), c.Caps.eff())
	}
	// seteuid(1000) keeps the saved 0: permitted stays, effective goes and comes back.
	c = root.clone()
	c.UID.setRES(keep, 1000, keep, true)
	c.fixSetuid(&root)
	if c.Caps.perm() != capAll || c.Caps.eff() != 0 {
		t.Errorf("seteuid(1000): %x %x", c.Caps.perm(), c.Caps.eff())
	}
	back := c.clone()
	back.UID.setRES(keep, 0, keep, false)
	back.fixSetuid(&c)
	if back.Caps.eff() != capAll {
		t.Errorf("seteuid(0) again: %x", back.Caps.eff())
	}
	// KEEP_CAPS keeps permitted (not effective, not ambient) across setuid.
	c = root.clone()
	c.Secure |= secKeepCaps
	c.Caps.inh, c.Caps.amb = 1<<capNetBindService, 1<<capNetBindService
	c.UID.set(1000, true)
	c.fixSetuid(&root)
	if c.Caps.perm() != capAll || c.Caps.eff() != 0 || c.Caps.amb != 0 {
		t.Errorf("keepcaps: %x %x %x", c.Caps.perm(), c.Caps.eff(), c.Caps.amb)
	}
}

func TestSetfsuidMovesFileCapabilities(t *testing.T) {
	var root Cred
	c := root.clone()
	old := c.UID.setFS(1000, true)
	c.fixSetfsuid(old)
	if c.capable(capDACOverride) || c.capable(capChown) || !c.capable(capKill) {
		t.Errorf("setfsuid(1000): %x", c.Caps.eff())
	}
	old = c.UID.setFS(0, true)
	c.fixSetfsuid(old)
	if c.Caps.eff() != capAll {
		t.Errorf("setfsuid(0): %x", c.Caps.eff())
	}
}

func TestExecCapabilities(t *testing.T) {
	var root Cred
	c := root.clone()
	c.execCaps(&root, false)
	if c.Caps.perm() != capAll || c.Caps.eff() != capAll {
		t.Errorf("root exec: %x %x", c.Caps.perm(), c.Caps.eff())
	}
	// a smaller bounding set bounds what root gets.
	c = root.clone()
	c.Caps.setBnd(capAll &^ (1 << capSysBoot))
	o := c.clone()
	c.execCaps(&o, false)
	if c.capable(capSysBoot) || !c.capable(capKill) {
		t.Errorf("bounded root: %x", c.Caps.eff())
	}
	// a user keeps only its ambient set, effective too.
	u := user(1000)
	u.Caps.setPerm(1 << capNetBindService)
	u.Caps.inh, u.Caps.amb = 1<<capNetBindService, 1<<capNetBindService
	o = u.clone()
	u.execCaps(&o, false)
	if u.Caps.perm() != 1<<capNetBindService || u.Caps.eff() != 1<<capNetBindService || u.execSecure() {
		t.Errorf("ambient exec: %x %x", u.Caps.perm(), u.Caps.eff())
	}
	// a set-user-id root program: everything, ambient cleared, secure.
	u = user(1000)
	u.Caps.amb = 1 << capKill
	o = u.clone()
	u.UID[idEff], u.UID[idSaved], u.UID[idFS] = 0, 0, 0
	u.execCaps(&o, false)
	if u.Caps.eff() != capAll || u.Caps.amb != 0 || !u.execSecure() {
		t.Errorf("set-uid root: %x amb %x", u.Caps.eff(), u.Caps.amb)
	}
	// SECBIT_NOROOT: root gets nothing from its uid.
	c = root.clone()
	c.Secure = secNoRoot
	o = c.clone()
	c.execCaps(&o, false)
	if c.Caps.perm() != 0 {
		t.Errorf("noroot: %x", c.Caps.perm())
	}
	// KEEP_CAPS is cleared by execve.
	c = root.clone()
	c.Secure = secKeepCaps
	o = c.clone()
	c.execCaps(&o, false)
	if c.Secure&secKeepCaps != 0 {
		t.Errorf("keepcaps survived execve")
	}
}

func TestNoNewPrivs(t *testing.T) {
	files := fstest.MapFS{"bin/su": {Mode: 0o755 | fs.ModeSetuid, Data: []byte("x")}} // no owners: root's
	su, _ := files.Stat("bin/su")
	u := user(1000)
	u.NoNewPrivs = true
	id := execCred(&u, su, false, false)
	if u.UID[idEff] != 1000 || u.Caps.perm() != 0 || id.Secure {
		t.Errorf("nnp set-uid: euid %d perm %x secure %v", u.UID[idEff], u.Caps.perm(), id.Secure)
	}
	u = user(1000)
	execCred(&u, su, false, false)
	if u.UID[idEff] != 0 || u.Caps.eff() != capAll {
		t.Errorf("set-uid without nnp: euid %d eff %x", u.UID[idEff], u.Caps.eff())
	}
	u = user(1000) // BUG-0255: under a tracer that may not trace root; AT_SECURE all the same, as Linux
	id = execCred(&u, su, false, true)
	if u.UID != (ids{1000, 1000, 1000, 1000}) || u.Caps.perm() != 0 || u.Caps.eff() != 0 || !id.Secure {
		t.Errorf("set-uid under a user's tracer: uids %v perm %x eff %x secure %v", u.UID, u.Caps.perm(), u.Caps.eff(), id.Secure)
	}
}

func TestCapset(t *testing.T) {
	var root Cred
	c := root.clone()
	if !c.setCaps(1<<capKill, 1<<capKill|1<<capChown, 1<<capChown) || c.Caps.eff() != 1<<capKill {
		t.Fatalf("drop to two: %+v", c.Caps)
	}
	if c.setCaps(1<<capKill, 1<<capKill|1<<capSysBoot, 0) {
		t.Errorf("permitted grew")
	}
	if c.setCaps(1<<capChown|1<<capKill, 1<<capKill, 0) {
		t.Errorf("effective outside permitted")
	}
	if c.setCaps(0, 0, 1<<capSysBoot) {
		t.Errorf("inheritable outside permitted without CAP_SETPCAP")
	}
}

func TestCapPrctl(t *testing.T) {
	var c Cred
	p := func(a ...uint64) int64 {
		var args [6]uint64
		copy(args[:], a)
		return c.prctl(args)
	}
	const einval, eperm = -22, -1
	for _, step := range []struct {
		args []uint64
		want int64
	}{
		{[]uint64{prCapbsetRead, capSysBoot}, 1},
		{[]uint64{prCapbsetRead, capLast + 1}, einval},
		{[]uint64{prCapbsetDrop, capSysBoot}, 0},
		{[]uint64{prCapbsetRead, capSysBoot}, 0},
		{[]uint64{prSetNoNewPrivs, 1}, 0},
		{[]uint64{prSetNoNewPrivs, 1, 1}, einval},
		{[]uint64{prGetNoNewPrivs}, 1},
		{[]uint64{prCapAmbient, ambientRaise, capKill}, eperm}, // not inheritable
		{[]uint64{prSetKeepcaps, 2}, einval},
		{[]uint64{prSetKeepcaps, 1}, 0},
		{[]uint64{prGetKeepcaps}, 1},
		{[]uint64{prSetSecurebits, secKeepCaps | secKeepCapsLocked}, 0},
		{[]uint64{prSetKeepcaps, 0}, eperm},
		{[]uint64{prSetSecurebits, 0}, eperm}, // a lock cannot be taken away
		{[]uint64{prCapAmbient, 9, capKill}, einval},
	} {
		if got := p(step.args...); got != step.want {
			t.Errorf("prctl%v = %d, want %d", step.args, got, step.want)
		}
	}
	c.Caps.inh = 1 << capKill
	if p(prCapAmbient, ambientRaise, capKill) != 0 || p(prCapAmbient, ambientIsSet, capKill) != 1 {
		t.Errorf("ambient raise: %x", c.Caps.amb)
	}
	if p(prCapAmbient, ambientClearAll) != 0 || c.Caps.amb != 0 {
		t.Errorf("ambient clear: %x", c.Caps.amb)
	}
}

func TestDACWithCapabilities(t *testing.T) {
	files := fstest.MapFS{ // no owners: root's
		"secret": {Mode: 0o600, Data: []byte("x")},
		"prog":   {Mode: 0o644, Data: []byte("x")},
		"dir":    {Mode: fs.ModeDir | 0o700},
	}
	info := func(n string) fs.FileInfo { i, _ := fs.Stat(files, n); return i }
	u := user(1000)
	u.Caps.setEff(1 << capDACReadSearch)
	if !u.allows(info("secret"), mayRead) || u.allows(info("secret"), mayWrite) ||
		!u.allows(info("dir"), mayRead|mayExec) || u.allows(info("dir"), mayWrite) {
		t.Errorf("CAP_DAC_READ_SEARCH")
	}
	u.Caps.setEff(1 << capDACOverride)
	if !u.allows(info("secret"), mayRead|mayWrite) || u.allows(info("prog"), mayExec) || !u.allows(info("dir"), mayWrite) {
		t.Errorf("CAP_DAC_OVERRIDE")
	}
	// every capability but the two DAC ones: held to the others bits of a
	// file it does not own.
	u.Caps.setEff(capAll &^ (1<<capDACOverride | 1<<capDACReadSearch))
	if u.allows(info("secret"), mayRead) || !u.allows(info("prog"), mayRead) {
		t.Errorf("without the DAC capabilities")
	}
}
