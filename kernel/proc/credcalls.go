package proc

// credcalls.go - the id system calls (W19-S03): get*id, getres*id,
// getgroups, set*id, setre*id, setres*id, setfs*id and setgroups, over
// cred.go's rules. The user and group calls are one code path each,
// told apart by which ids they change. Since W41-S08 ids are named in the
// caller's user namespace (userns.go): an unmapped one is EINVAL going in
// and 65534 coming out, and the privilege is that namespace's. Never lets
// a call change the ids halfway: a refusal leaves them as they were.
// Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

const ngroupsMax = 65536 // NGROUPS_MAX

// idsOf is the user (group false) or group ids of c.
func idsOf(c *Cred, group bool) *ids {
	if group {
		return &c.GID
	}
	return &c.UID
}

// getID answers get*id: one of the ids.
func getID(group bool, which int) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		c := p.Cred()
		return ok(int64(c.userNS().fromKernel(idsOf(&c, group)[which], group)))
	}
}

// getRes answers getresuid/getresgid(&r, &e, &s).
func getRes(group bool) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		c := p.Cred()
		x := idsOf(&c, group)
		for i := range 3 {
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], c.userNS().fromKernel(x[i], group))
			if err := p.mem.CopyOut(a[i], b[:]); err != nil {
				return ok(errno(err))
			}
		}
		return ok(0)
	}
}

// change applies f to p's user or group ids under p.mu, all or nothing;
// f may do what an unprivileged process may not with CAP_SETUID (user
// ids) or CAP_SETGID (group ids) in p's user namespace. A change of user
// ids then fixes the capabilities as Linux does (fixSetuid, or
// fixSetfsuid for setfsuid). in are the call's ids, named in p's
// namespace: f gets them as the kernel's, or EINVAL for an unmapped one.
func (p *Process) change(group, fsOnly bool, in []uint32, f func(x *ids, k []uint32, priv bool) error) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.cred.clone()
	k := make([]uint32, len(in))
	for i, id := range in {
		if id == keep {
			k[i] = keep
			continue
		}
		var mapped bool
		if k[i], mapped = n.userNS().toKernel(id, group); !mapped {
			if fsOnly {
				k[i] = keep // setfsuid of an unmapped id changes nothing
				continue
			}
			return -int64(syscall.EINVAL)
		}
	}
	priv := p.cred.nsCapable(p.cred.User, capSetuid)
	if group {
		priv = p.cred.nsCapable(p.cred.User, capSetgid)
	}
	if err := f(idsOf(&n, group), k, priv); err != nil {
		return errno(err)
	}
	switch {
	case group:
	case fsOnly:
		n.fixSetfsuid(p.cred.UID[idFS])
	default:
		n.fixSetuid(&p.cred)
	}
	if o, x := idsOf(&p.cred, group), idsOf(&n, group); o[idEff] != x[idEff] || o[idFS] != x[idFS] {
		p.undumpable = true // as Linux's commit_creds: no tracing a process whose ids changed (W35-S02)
		p.pdeathSig = 0     // and no parent's death signal (W38-S06)
	}
	p.cred = n
	return 0
}

func setID(group bool) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		return ok(p.change(group, false, []uint32{uint32(a[0])}, func(x *ids, k []uint32, root bool) error { return x.set(k[0], root) }))
	}
}

func setRE(group bool) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		return ok(p.change(group, false, []uint32{uint32(a[0]), uint32(a[1])}, func(x *ids, k []uint32, root bool) error {
			return x.setRE(k[0], k[1], root)
		}))
	}
}

func setRES(group bool) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		return ok(p.change(group, false, []uint32{uint32(a[0]), uint32(a[1]), uint32(a[2])}, func(x *ids, k []uint32, root bool) error {
			return x.setRES(k[0], k[1], k[2], root)
		}))
	}
}

func setFS(group bool) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		var old uint32
		p.change(group, true, []uint32{uint32(a[0])}, func(x *ids, k []uint32, root bool) error {
			old = x.setFS(k[0], root)
			return nil
		})
		c := p.Cred()
		return ok(int64(c.userNS().fromKernel(old, group)))
	}
}

// getgroups(size, list): the count when size is 0, EINVAL when they do not fit.
func sysGetgroupsFn(p *Process, a [6]uint64) (int64, bool) {
	c := p.Cred()
	g := c.Groups
	size := int(int32(a[0]))
	switch {
	case size < 0:
		return ok(-int64(syscall.EINVAL))
	case size == 0:
		return ok(int64(len(g)))
	case size < len(g):
		return ok(-int64(syscall.EINVAL))
	}
	b := make([]byte, 4*len(g))
	for i, id := range g {
		binary.LittleEndian.PutUint32(b[4*i:], c.userNS().fromKernel(id, true))
	}
	if err := p.mem.CopyOut(a[1], b); err != nil {
		return ok(errno(err))
	}
	return ok(int64(len(g)))
}

// setgroups(size, list): CAP_SETGID only; in a user namespace (W41-S08)
// its own, once its gid map is written and setgroups is not denied.
func sysSetgroupsFn(p *Process, a [6]uint64) (int64, bool) {
	size := int(int32(a[0]))
	if size < 0 || size > ngroupsMax {
		return ok(-int64(syscall.EINVAL))
	}
	b := make([]byte, 4*size)
	if err := p.mem.CopyIn(a[1], b); err != nil {
		return ok(errno(err))
	}
	g := make([]uint32, size)
	for i := range g {
		g[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ns := p.cred.userNS()
	if !p.cred.nsCapable(p.cred.User, capSetgid) || !ns.mayUseSetgroups() {
		return ok(-int64(syscall.EPERM))
	}
	for i, id := range g {
		k, mapped := ns.toKernel(id, true)
		if !mapped {
			return ok(-int64(syscall.EINVAL))
		}
		g[i] = k
	}
	p.cred.Groups = g
	return ok(0)
}

func init() {
	for nr, fn := range map[uint64]handler{
		102: getID(false, idReal), 107: getID(false, idEff), 104: getID(true, idReal), 108: getID(true, idEff),
		118: getRes(false), 120: getRes(true), 115: sysGetgroupsFn, 116: sysSetgroupsFn,
		105: setID(false), 106: setID(true), 113: setRE(false), 114: setRE(true),
		117: setRES(false), 119: setRES(true), 122: setFS(false), 123: setFS(true),
	} {
		table[nr] = fn
	}
}
