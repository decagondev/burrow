package proc

// landlock.go - Landlock's three calls (W38-S03, Linux's numbers 444-446,
// ABI version 6) over kernel/landlock: landlock_create_ruleset makes a
// ruleset descriptor (or reports the ABI), landlock_add_rule adds a path
// beneath an open directory or file, or a TCP port, and
// landlock_restrict_self stacks the ruleset on the caller's domain, which
// lives on its Cred (so fork shares it and execve keeps it). The checks
// (landlockcheck.go) ask the domain with the walk's resolved path. Needs
// no_new_privs or CAP_SYS_ADMIN to restrict. Never lets a ruleset change a
// domain it is already part of.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S03).

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"syscall"

	"burrow/kernel/landlock"
)

const (
	llCreateVersion = 1 // LANDLOCK_CREATE_RULESET_VERSION
	llRulePath      = 1 // LANDLOCK_RULE_PATH_BENEATH
	llRulePort      = 2 // LANDLOCK_RULE_NET_PORT
	llAttrBytes     = 24
	llPathAttrBytes = 12 // struct landlock_path_beneath_attr, packed
	llPortAttrBytes = 16
)

// rulesetFile is a ruleset's descriptor.
type rulesetFile struct{ rs *landlock.Ruleset }

func (r *rulesetFile) Read([]byte) (int, error)   { return 0, syscall.EINVAL }
func (r *rulesetFile) Close() error               { return nil }
func (r *rulesetFile) Stat() (fs.FileInfo, error) { return anonInfo("landlock-ruleset"), nil }

// llErrno is a landlock error as Linux's errno.
func llErrno(err error) int64 {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, landlock.ErrNoAccess):
		return -int64(syscall.ENOMSG)
	case errors.Is(err, landlock.ErrTooMany):
		return -int64(syscall.E2BIG)
	}
	return -int64(syscall.EINVAL)
}

// landlock_create_ruleset(attr, size, flags).
func sysLandlockCreateFn(p *Process, a [6]uint64) (int64, bool) {
	va, size, flags := a[0], a[1], a[2]
	if flags == llCreateVersion {
		if va != 0 || size != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		return ok(landlock.ABI)
	}
	switch {
	case flags != 0:
		return ok(-int64(syscall.EINVAL))
	case va == 0:
		return ok(-int64(syscall.EFAULT)) // before the size, as Linux (BUG-0308)
	case size < 8:
		return ok(-int64(syscall.EINVAL))
	case size > PageSize:
		return ok(-int64(syscall.E2BIG))
	}
	b := make([]byte, max(size, llAttrBytes))
	if err := p.mem.CopyIn(va, b[:min(size, uint64(len(b)))]); err != nil {
		return ok(errno(err))
	}
	for _, x := range b[llAttrBytes:max(size, llAttrBytes)] { // a newer struct's fields must be zero; an older one's missing are (BUG-0131)
		if x != 0 {
			return ok(-int64(syscall.E2BIG))
		}
	}
	le := binary.LittleEndian
	rs, err := landlock.NewRuleset(le.Uint64(b), le.Uint64(b[8:]), le.Uint64(b[16:]))
	if err != nil {
		return ok(llErrno(err))
	}
	f := newFile(&rulesetFile{rs: rs}, nil)
	f.flags = oRDWR
	n, ferr := p.fds.add(f, 0, true) // O_CLOEXEC, as Linux makes it
	if ferr != nil {
		f.unref()
		return ok(errno(ferr))
	}
	return ok(int64(n))
}

// rulesetOf is fd's ruleset: EBADF for no descriptor, EBADFD for another kind.
func (p *Process) rulesetOf(fd uint64) (*landlock.Ruleset, int64) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, -int64(syscall.EBADF)
	}
	r, isRS := f.f.(*rulesetFile)
	if !isRS {
		return nil, -int64(syscall.EBADFD)
	}
	return r.rs, 0
}

// landlock_add_rule(fd, type, attr, flags).
func sysLandlockAddFn(p *Process, a [6]uint64) (int64, bool) {
	if a[3] != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	rs, e := p.rulesetOf(a[0])
	if e != 0 {
		return ok(e)
	}
	le := binary.LittleEndian
	switch a[1] {
	case llRulePath:
		var b [llPathAttrBytes]byte
		if err := p.mem.CopyIn(a[2], b[:]); err != nil {
			return ok(errno(err))
		}
		rights, dirfd := le.Uint64(b[:]), int32(le.Uint32(b[8:]))
		if rights == 0 {
			return ok(-int64(syscall.ENOMSG))
		}
		if rights&^rs.FS != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		f := p.fds.get(uint64(uint32(dirfd)))
		if f == nil {
			return ok(-int64(syscall.EBADF))
		}
		name := f.getPath()
		if name == "" { // a pipe or a socket: not a file beneath anything
			return ok(-int64(syscall.EBADFD))
		}
		info, err := p.statPath(name, true)
		if err != nil {
			return ok(errno(err))
		}
		return ok(llErrno(rs.AddPath(name, rights, info.IsDir())))
	case llRulePort:
		var b [llPortAttrBytes]byte
		if err := p.mem.CopyIn(a[2], b[:]); err != nil {
			return ok(errno(err))
		}
		return ok(llErrno(rs.AddPort(le.Uint64(b[8:]), le.Uint64(b[:]))))
	}
	return ok(-int64(syscall.EINVAL))
}

// landlock_restrict_self(fd, flags).
func sysLandlockRestrictFn(p *Process, a [6]uint64) (int64, bool) {
	if a[1] != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	rs, e := p.rulesetOf(a[0])
	if e != 0 {
		return ok(e)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := &p.cred; !c.NoNewPrivs && !c.nsCapable(c.User, capSysAdmin) { // W41-S08: in its user namespace, as Linux
		return ok(-int64(syscall.EPERM))
	}
	d, err := p.cred.Landlock.Restrict(rs)
	if err != nil {
		return ok(llErrno(err))
	}
	n := p.cred.clone()
	n.Landlock = d
	p.cred = n
	return ok(0)
}

func init() {
	table[444] = sysLandlockCreateFn
	table[445] = sysLandlockAddFn
	table[446] = sysLandlockRestrictFn
}
