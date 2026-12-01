package proc

// capability.go - Linux's capabilities on a Cred (W38-S01): the five sets
// (permitted, effective, inheritable, bounding, ambient), securebits and
// no_new_privs, with Linux's rules for execve (security/commoncap.c,
// cap_bprm_creds_from_file, without file capabilities: Burrow has no
// extended attributes) and for the set*id calls (cap_emulate_setxuid and
// the fs-id rule). Root is no longer an effective uid of 0: every check
// asks capable() for the capability Linux asks for there. The zero Cred is
// still root's: permitted, effective and bounding are kept as what is
// missing from them, so a zero value holds every capability, and
// inheritable and ambient are empty, as for Linux's init. Never checks
// files or changes a process: callers hold p.mu and store the result.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md, POSIX_COVERAGE.md.

// Linux's capability numbers (include/uapi/linux/capability.h).
const (
	capChown          = 0
	capDACOverride    = 1
	capDACReadSearch  = 2
	capFowner         = 3
	capFsetid         = 4
	capKill           = 5
	capSetgid         = 6
	capSetuid         = 7
	capSetpcap        = 8
	capLinuxImmutable = 9
	capNetBindService = 10
	capNetRaw         = 13
	capSysChroot      = 18
	capSysPtrace      = 19
	capSysAdmin       = 21
	capSysBoot        = 22
	capSysNice        = 23
	capSysResource    = 24
	capSysTime        = 25
	capMknod          = 27
	capAuditWrite     = 29
	capAuditControl   = 30
	capSetfcap        = 31
	capMacOverride    = 32
	capWakeAlarm      = 35
)

// capAll is every capability Linux knows (CAP_VALID_MASK).
const capAll = uint64(1)<<(capLast+1) - 1

// capFS are the capabilities that follow the fs uid (CAP_FS_MASK).
const capFS = 1<<capChown | 1<<capDACOverride | 1<<capDACReadSearch | 1<<capFowner |
	1<<capFsetid | 1<<capLinuxImmutable | 1<<capMacOverride | 1<<capMknod

// Securebits (include/uapi/linux/securebits.h): each bit has a lock above it.
const (
	secNoRoot            = 1 << 0
	secNoSetuidFixup     = 1 << 2
	secKeepCaps          = 1 << 4
	secNoCapAmbientRaise = 1 << 6
	secAllBits           = 0x55
	secAllLocks          = 0xAA
)

// caps are a Cred's capability sets. off* are the capabilities missing
// from permitted, effective and bounding (zero: all of them, root's).
type caps struct {
	offPerm, offEff, offBnd uint64
	inh, amb                uint64
}

func (k *caps) perm() uint64 { return ^k.offPerm & capAll }
func (k *caps) eff() uint64  { return ^k.offEff & capAll }
func (k *caps) bnd() uint64  { return ^k.offBnd & capAll }

func (k *caps) setPerm(v uint64) { k.offPerm = ^v & capAll }
func (k *caps) setEff(v uint64)  { k.offEff = ^v & capAll }
func (k *caps) setBnd(v uint64)  { k.offBnd = ^v & capAll }

// capable says whether c holds cap in its effective set.
func (c *Cred) capable(cap int) bool { return c.Caps.eff()&(1<<cap) != 0 }

// Root says whether c holds every capability: a full effective set.
func (c *Cred) Root() bool { return c.Caps.eff() == capAll }

// execCaps is cap_bprm_creds_from_file for c after execve, old being the
// caller's credentials: set-id already applied to c's ids (unless
// no_new_privs), no file capabilities.
func (c *Cred) execCaps(old *Cred) {
	k := &c.Caps
	setid := c.UID[idEff] != old.UID[idReal] || c.GID[idEff] != old.GID[idReal]
	var perm uint64
	effective := false
	if c.Secure&secNoRoot == 0 && (c.UID[idEff] == 0 || c.UID[idReal] == 0) {
		perm = k.inh | k.bnd() // the file's sets are all of them for root
		effective = c.UID[idEff] == 0
	}
	if c.NoNewPrivs && (setid || perm&^old.Caps.perm() != 0) {
		perm &= old.Caps.perm()
	}
	if setid {
		k.amb = 0
	}
	perm |= k.amb
	k.setPerm(perm)
	if effective {
		k.setEff(perm)
	} else {
		k.setEff(k.amb)
	}
	c.Secure &^= secKeepCaps
}

// execSecure says whether the program execve gave c must run as
// AT_SECURE: its ids differ, or a user (not real root) holds more than its
// ambient set.
func (c *Cred) execSecure() bool {
	if c.UID[idEff] != c.UID[idReal] || c.GID[idEff] != c.GID[idReal] {
		return true
	}
	return c.UID[idReal] != 0 && c.Caps.perm()&^c.Caps.amb != 0
}

// fixSetuid is cap_emulate_setxuid after setuid, setreuid or setresuid
// changed c's user ids from old's.
func (c *Cred) fixSetuid(old *Cred) {
	if c.Secure&secNoSetuidFixup != 0 {
		return
	}
	k := &c.Caps
	wasRoot := old.UID[idReal] == 0 || old.UID[idEff] == 0 || old.UID[idSaved] == 0
	isRoot := c.UID[idReal] == 0 || c.UID[idEff] == 0 || c.UID[idSaved] == 0
	if wasRoot && !isRoot {
		if c.Secure&secKeepCaps == 0 {
			k.setPerm(0)
			k.setEff(0)
		}
		k.amb = 0
	}
	switch {
	case old.UID[idEff] == 0 && c.UID[idEff] != 0:
		k.setEff(0)
	case old.UID[idEff] != 0 && c.UID[idEff] == 0:
		k.setEff(k.perm())
	}
}

// fixSetfsuid is the fs-id rule after setfsuid: the file system's
// capabilities leave the effective set with a root fs id and come back
// from permitted with one.
func (c *Cred) fixSetfsuid(oldFS uint32) {
	if c.Secure&secNoSetuidFixup != 0 {
		return
	}
	k := &c.Caps
	switch {
	case oldFS == 0 && c.UID[idFS] != 0:
		k.setEff(k.eff() &^ capFS)
	case oldFS != 0 && c.UID[idFS] == 0:
		k.setEff(k.eff() | k.perm()&capFS)
	}
}

// accessCaps is access(2)'s view of c (its fs ids already the real ones):
// a real uid of 0 checks with the permitted set, any other with none.
func (c *Cred) accessCaps() {
	if c.Secure&secNoSetuidFixup != 0 {
		return
	}
	if c.UID[idReal] == 0 {
		c.Caps.setEff(c.Caps.perm())
	} else {
		c.Caps.setEff(0)
	}
}

// setCaps is capset's check and change: inheritable within the old
// inheritable and permitted (any, with CAP_SETPCAP) and the bounding set,
// permitted only shrinking, effective within permitted; ambient keeps only
// what is still permitted and inheritable. false: EPERM, c unchanged.
func (c *Cred) setCaps(eff, perm, inh uint64) bool {
	k := &c.Caps
	eff, perm, inh = eff&capAll, perm&capAll, inh&capAll
	switch {
	case !c.capable(capSetpcap) && inh&^(k.inh|k.perm()) != 0,
		inh&^(k.inh|k.bnd()) != 0,
		perm&^k.perm() != 0,
		eff&^perm != 0:
		return false
	}
	k.setPerm(perm)
	k.setEff(eff)
	k.inh = inh
	k.amb &= perm & inh
	return true
}
