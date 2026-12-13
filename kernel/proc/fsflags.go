package proc

// fsflags.go - inode attribute flags (W37-S04): FS_IOC_GETFLAGS and
// FS_IOC_SETFLAGS on a file opened by path (busybox lsattr and chattr),
// and the open and fcntl checks Linux makes for them: an immutable file
// opens for writing for no one; an append-only one only with O_APPEND,
// never O_TRUNC, and O_APPEND cannot be cleared from it. The file system
// keeps the rest on every write path (fs/ext2/flags.go). Setting flags
// is for the file's owner or root, and the append-only and immutable
// flags for root alone (CAP_LINUX_IMMUTABLE); a change of either is
// always an audit record, whatever the rules. Docs: WAVE-37-audit.md.

import (
	"encoding/binary"
	"fmt"
	"syscall"

	"burrow/kernel/audit"
)

const (
	fsIocGetflags   = 0x80086601 // _IOR('f', 1, long)
	fsIocSetflags   = 0x40086602 // _IOW('f', 2, long)
	fsIoc32Getflags = 0x80046601 // the int-sized forms
	fsIoc32Setflags = 0x40046602
	fsAppendFL      = 0x20
	fsImmutableFL   = 0x10
)

type flagger interface {
	Flags(name string) (uint32, error)
	SetFlags(name string, flags uint32) error
}

// fileFlags is name's flags, 0 where nothing keeps them.
func (p *Process) fileFlags(name string) uint32 {
	if fl, ok := p.files().(flagger); ok {
		if v, err := fl.Flags(name); err == nil {
			return v
		}
	}
	return 0
}

// mayOpenFlags refuses an open for writing that name's flags forbid.
func (p *Process) mayOpenFlags(name string, exists bool, flags int) int64 {
	if !exists || flags&oAccMode == oRDONLY && flags&oTrunc == 0 {
		return 0
	}
	fl := p.fileFlags(name)
	switch {
	case fl&fsImmutableFL != 0:
		return -int64(syscall.EPERM)
	case fl&fsAppendFL != 0 && (flags&oAppend == 0 || flags&oTrunc != 0):
		return -int64(syscall.EPERM)
	}
	return 0
}

// mayClearAppend refuses F_SETFL dropping O_APPEND from an append-only file.
func (p *Process) mayClearAppend(f *file, newFlags int) bool {
	return f.getPath() == "" || newFlags&oAppend != 0 || f.flags&oAccMode == oRDONLY ||
		p.fileFlags(f.getPath())&fsAppendFL == 0
}

// flagsIoctl answers FS_IOC_GETFLAGS and SETFLAGS (handled false: another request).
func (p *Process) flagsIoctl(f *file, req, arg uint64) (int64, bool) {
	if req != fsIocGetflags && req != fsIoc32Getflags && req != fsIocSetflags && req != fsIoc32Setflags {
		return 0, false
	}
	fl, ok := p.files().(flagger)
	if !ok || f.getPath() == "" {
		return -int64(syscall.ENOTTY), true
	}
	cur, err := fl.Flags(f.getPath())
	if err != nil {
		return errno(err), true
	}
	var b [4]byte
	if req == fsIocGetflags || req == fsIoc32Getflags {
		binary.LittleEndian.PutUint32(b[:], cur)
		if err := p.mem.CopyOut(arg, b[:]); err != nil {
			return -int64(syscall.EFAULT), true
		}
		return 0, true
	}
	if err := p.mem.CopyIn(arg, b[:]); err != nil {
		return -int64(syscall.EFAULT), true
	}
	want := binary.LittleEndian.Uint32(b[:])
	c := p.Cred()
	info, err := p.statPath(f.getPath(), true)
	switch {
	case err != nil:
		return errno(err), true
	case !c.owns(info):
		return -int64(syscall.EPERM), true
	case (want^cur)&(fsAppendFL|fsImmutableFL) != 0 && !c.capable(capLinuxImmutable):
		return -int64(syscall.EPERM), true
	}
	if err := fl.SetFlags(f.getPath(), want); err != nil {
		return errno(err), true
	}
	if after, _ := fl.Flags(f.getPath()); (after^cur)&(fsAppendFL|fsImmutableFL) != 0 {
		p.auditAttr(f.getPath(), cur, after)
	}
	return 0, true
}

// auditAttr records a change of the append-only or immutable flag.
func (p *Process) auditAttr(name string, before, after uint32) {
	l := p.sys.audit
	if l == nil {
		return
	}
	l.Emit(audit.TypeAudit, p.subject(), audit.Fields{"op": "attr", "path": fromRoot(name),
		"flags_before": fmt.Sprintf("%#x", before), "flags_after": fmt.Sprintf("%#x", after)})
}
