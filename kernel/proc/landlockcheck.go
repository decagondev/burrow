package proc

// landlockcheck.go - where Landlock's rights are asked (W38-S03): perm.go's
// permit, mayOpen, mayCreate and mayRemove ask with the walk's resolved
// path after the permission bits pass, so a refusal is EACCES on top of
// them; a reparenting link or rename asks MayReparent (EXDEV); TCP bind
// and connect ask for the port; kill and an abstract socket's connect ask
// whether the target is outside a scoped layer (EPERM). Rights decided at
// open (TRUNCATE for ftruncate, IOCTL_DEV for a device's ioctl) are kept
// on the open file, as Linux keeps them. Every refusal is an audit
// `landlock` record. Never refuses anything to a process with no domain.
// unveil's view (W38-S04, Cred.Unveil) is asked beside the domain for
// paths, as one more layer; its refusals are records with "by": "unveil".

import (
	"io/fs"
	"path"
	"syscall"

	"burrow/kernel/audit"
	"burrow/kernel/landlock"
)

// llAllow says whether c's domain lets want be done to name; a refusal is
// recorded for p.
func (p *Process) llAllow(c *Cred, name string, want uint64) bool {
	if c.Landlock != nil && !c.Landlock.Allowed(name, want) {
		p.llRecord(name, want)
		return false
	}
	if c.Unveil != nil && !c.Unveil.Allowed(name, want) {
		p.llRecordBy(name, want, "unveil")
		return false
	}
	return true
}

// llAllowName is llAllow for making or removing name: Landlock asks for
// the right on its directory, unveil on the name itself, so that a file
// unveiled alone may be made and removed (BUG-0325).
func (p *Process) llAllowName(c *Cred, name string, want uint64) bool {
	if c.Landlock != nil && !c.Landlock.Allowed(path.Dir(name), want) {
		p.llRecord(path.Dir(name), want)
		return false
	}
	if c.Unveil != nil && !c.Unveil.Allowed(name, want) {
		p.llRecordBy(name, want, "unveil")
		return false
	}
	return true
}

// mountsRefused says whether c is confined to a view of the file system,
// which a mount or another mount namespace would change under it: EPERM, as
// Landlock's hooks have it (BUG-0326: a sandboxed root mounted its way out).
func (c *Cred) mountsRefused() bool {
	return c.Unveil != nil || c.Landlock.Handles(landlock.AllFS)
}

func (p *Process) llRecord(name string, want uint64) { p.llRecordBy(name, want, "") }

func (p *Process) llRecordBy(name string, want uint64, by string) {
	if l := p.sys.audit; l != nil && l.Enabled() != 0 {
		f := audit.Fields{"path": "/" + name, "access": want}
		if by != "" {
			f["by"] = by
		}
		l.Emit(audit.TypeLandlock, p.subject(), f)
	}
}

// llMake is the MAKE_* right for a new file of mode m.
func llMake(m fs.FileMode) uint64 {
	switch {
	case m.IsDir():
		return landlock.MakeDir
	case m&fs.ModeSymlink != 0:
		return landlock.MakeSym
	case m&fs.ModeNamedPipe != 0:
		return landlock.MakeFifo
	case m&fs.ModeSocket != 0:
		return landlock.MakeSock
	case m&fs.ModeCharDevice != 0:
		return landlock.MakeChar
	case m&fs.ModeDevice != 0:
		return landlock.MakeBlock
	}
	return landlock.MakeReg
}

// llOpen is the rights opening info (at name) with flags needs.
func llOpen(info fs.FileInfo, flags int) uint64 {
	var want uint64
	acc := flags & oAccMode
	switch {
	case info.IsDir():
		if acc != oWRONLY {
			want |= landlock.ReadDir
		}
	default:
		if acc != oWRONLY {
			want |= landlock.ReadFile
		}
		if acc != oRDONLY {
			want |= landlock.WriteFile
		}
		if flags&oTrunc != 0 {
			want |= landlock.Truncate
		}
	}
	return want
}

// llDenied is what an open file of info at name may not do later
// (TRUNCATE, IOCTL_DEV), decided now.
func (c *Cred) llDenied(name string, info fs.FileInfo) uint64 {
	if info != nil && info.IsDir() {
		return 0
	}
	var no uint64
	for _, d := range [...]*landlock.Domain{c.Landlock, c.Unveil} {
		if d == nil {
			continue
		}
		if !d.Allowed(name, landlock.Truncate) {
			no |= landlock.Truncate
		}
		if info != nil && info.Mode()&fs.ModeDevice != 0 && d.Handles(landlock.IoctlDev) && !d.Allowed(name, landlock.IoctlDev) {
			no |= landlock.IoctlDev
		}
	}
	return no
}

// llReparent is a link or rename from one name to another: EXDEV when a
// layer will not let it change directory.
func (p *Process) llReparent(c *Cred, from, to string) error {
	if c.Landlock != nil && !c.Landlock.MayReparent(from, to) {
		p.llRecord(path.Dir(to), landlock.Refer)
		return syscall.EXDEV
	}
	if c.Unveil != nil && !c.Unveil.MayReparent(from, to) {
		p.llRecordBy(path.Dir(to), landlock.Refer, "unveil")
		return syscall.EXDEV
	}
	return nil
}

// llIoctlFree are the requests IOCTL_DEV never refuses (Linux's
// is_masked_device_ioctl's common ones).
var llIoctlFree = map[uint64]bool{
	0x5451: true, // FIOCLEX
	0x5450: true, // FIONCLEX
	0x5421: true, // FIONBIO
	0x5452: true, // FIOASYNC
	0x541B: true, // FIONREAD
	0x5460: true, // FIOQSIZE
}

// llPort says whether p may bind (BindTCP) or connect (ConnectTCP) a TCP port.
func (p *Process) llPort(port uint16, want uint64) bool {
	c := p.Cred()
	if c.Landlock == nil || c.Landlock.PortAllowed(port, want) {
		return true
	}
	p.llRecord("", want<<32)
	return false
}

// llScoped says whether p's domain keeps scope from reaching target.
func (p *Process) llScoped(scope uint64, target *Process) bool {
	from := p.Cred()
	if from.Landlock == nil || target == p {
		return false
	}
	to := target.Cred()
	return from.Landlock.Scoped(scope, to.Landlock)
}

// llScopedAbstract says whether p's domain keeps it from connecting to
// l's abstract name: the domain of whoever listened, or who made a
// datagram socket (BUG-0304).
func (p *Process) llScopedAbstract(l *sockEnd) bool {
	from := p.Cred()
	if from.Landlock == nil {
		return false
	}
	l.mu.Lock()
	q, ll := l.lis, l.ll
	l.mu.Unlock()
	switch {
	case q != nil:
		ll = q.ll
	case l.typ != sockDgram:
		return false
	}
	return from.Landlock.Scoped(landlock.ScopeAbstractUnix, ll)
}
