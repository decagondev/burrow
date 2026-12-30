package proc

// cred.go - who a process is (W19-S03): real, effective, saved and
// file-system user and group ids, and supplementary groups, with Linux's
// rules for changing them (setuid(2), setreuid(2), setresuid(2),
// setfsuid(2)). What root may do is capabilities since W38-S01
// (capability.go): changing ids needs CAP_SETUID or CAP_SETGID. Credentials belong
// to the process, not the thread: musl changes every thread's at once, so
// programs cannot tell. Never checks file permissions (W19-S04 does, from
// the fs ids). Docs: docs/04-plan/waves/WAVE-19-unix.md.

import (
	"encoding/binary"
	"slices"
	"syscall"

	"burrow/kernel/landlock"
)

// keep is -1 as an id argument: leave that id as it is.
const keep = ^uint32(0)

// Index into ids.
const (
	idReal = iota
	idEff
	idSaved
	idFS
)

// ids are one kind of id (user or group): real, effective, saved, fs.
type ids [4]uint32

// Cred is a process's identity. The zero value is root, with every
// capability (capability.go).
type Cred struct {
	UID, GID   ids
	Groups     []uint32
	Caps       caps             // W38-S01
	Secure     uint32           // securebits
	NoNewPrivs bool             // PR_SET_NO_NEW_PRIVS: execve gains nothing
	Landlock   *landlock.Domain // W38-S03: its layers (immutable, shared); nil: none
	Unveil     *landlock.Domain // W38-S04: unveil's view, one layer (pledge.go); nil: all; dropped by execve
	User       *userNS          // W41-S08: its user namespace (userns.go); nil: the initial one
}

func (c Cred) clone() Cred {
	c.Groups = slices.Clone(c.Groups)
	return c
}

// has says whether id is one of the real, effective and saved ids.
func (x *ids) has(id uint32) bool {
	return id == x[idReal] || id == x[idEff] || id == x[idSaved]
}

// set is setuid(id): root sets all three; others the effective id, to the
// real or the saved one.
func (x *ids) set(id uint32, root bool) error {
	switch {
	case id == keep:
		return syscall.EINVAL
	case root:
		x[idReal], x[idEff], x[idSaved] = id, id, id
	case id == x[idReal] || id == x[idSaved]:
		x[idEff] = id
	default:
		return syscall.EPERM
	}
	x[idFS] = x[idEff]
	return nil
}

// setRE is setreuid(r, e): the real id may become the real or effective
// one, the effective id any of the three; a new real id, or an effective id
// other than the old real one, also becomes the saved id.
func (x *ids) setRE(r, e uint32, root bool) error {
	n := *x
	if r != keep {
		if !root && r != x[idReal] && r != x[idEff] {
			return syscall.EPERM
		}
		n[idReal] = r
	}
	if e != keep {
		if !root && !x.has(e) {
			return syscall.EPERM
		}
		n[idEff] = e
	}
	if r != keep || e != keep && e != x[idReal] {
		n[idSaved] = n[idEff]
	}
	n[idFS] = n[idEff]
	*x = n
	return nil
}

// setRES is setresuid(r, e, s): without root each new id must be one of
// the three already held.
func (x *ids) setRES(r, e, s uint32, root bool) error {
	n := *x
	for i, id := range []uint32{r, e, s} {
		if id == keep {
			continue
		}
		if !root && !x.has(id) {
			return syscall.EPERM
		}
		n[i] = id
	}
	n[idFS] = n[idEff]
	*x = n
	return nil
}

// setFS is setfsuid(id): the old fs id, always; the new one only if root or
// one of the ids held.
func (x *ids) setFS(id uint32, root bool) uint32 {
	old := x[idFS]
	if id != keep && (root || x.has(id) || id == x[idFS]) {
		x[idFS] = id
	}
	return old
}

// FS is c's fs ids, the owner of what it makes in a file system.
func (c Cred) FS() (uid, gid uint32) { return c.UID[idFS], c.GID[idFS] }

// Cred is a copy of p's credentials.
func (p *Process) Cred() Cred {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cred.clone()
}

// peerCred is who sent a socket message or connected (SO_PEERCRED,
// SCM_CREDENTIALS): the pid and, as Linux reports them, the effective ids.
type peerCred struct {
	pid      int32
	uid, gid uint32
	name     string // a datagram's sender's bound name (sockdgram.go, W23-S06)
}

func (p *Process) peerCred() peerCred {
	p.mu.Lock()
	defer p.mu.Unlock()
	return peerCred{pid: int32(p.PID), uid: p.cred.UID[idEff], gid: p.cred.GID[idEff]}
}

// mayKill is Linux's check for kill(2): CAP_KILL in the target's user
// namespace (W41-S08), or the sender's real or effective uid is the
// target's real or saved uid; SIGCONT also within a session.
func (p *Process) mayKill(t *Process, sig int) bool {
	from, to := p.Cred(), t.Cred()
	switch {
	case p.llScoped(landlock.ScopeSignal, t): // W38-S03: outside a signal-scoped layer, whatever the ids
		return false
	case from.nsCapable(to.User, capKill), sig == sigCONT && p.SID == t.SID:
		return true
	}
	for _, a := range []uint32{from.UID[idReal], from.UID[idEff]} {
		if a == to.UID[idReal] || a == to.UID[idSaved] {
			return true
		}
	}
	return false
}

// msgCred is what a message carries when its sender claims nothing: the
// pid and, unlike SO_PEERCRED, the real ids (Linux's scm_send).
func (p *Process) msgCred() peerCred {
	p.mu.Lock()
	defer p.mu.Unlock()
	return peerCred{pid: int32(p.PID), uid: p.cred.UID[idReal], gid: p.cred.GID[idReal]}
}

// claim is the struct ucred a sender put in SCM_CREDENTIALS, which the
// receiver gets (BUG-0329), or nil when it may not name these: its own
// pid and ids it holds, as Linux asks; CAP_SYS_ADMIN may claim any pid,
// CAP_SETUID any uid and CAP_SETGID any gid. Since W41-S08 the ids are
// named in the sender's user namespace, whose capabilities count, and
// must map there.
func (p *Process) claim(b []byte) *peerCred {
	c := p.Cred()
	le := binary.LittleEndian
	ns := c.userNS()
	pid := int32(le.Uint32(b))
	uid, uok := ns.toKernel(le.Uint32(b[4:]), false)
	gid, gok := ns.toKernel(le.Uint32(b[8:]), true)
	global := p.in(int(pid))
	if !(uok && gok && (global == p.PID || c.nsCapable(c.User, capSysAdmin)) && // W39-S03: the claim in the sender's numbers
		(c.UID.has(uid) || c.nsCapable(c.User, capSetuid)) && (c.GID.has(gid) || c.nsCapable(c.User, capSetgid))) {
		return nil
	}
	return &peerCred{pid: int32(global), uid: uid, gid: gid}
}
