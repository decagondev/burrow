package proc

// utimes.go - utimensat(2) (W29-S02: CPython's os.utime on the first boot
// left the time as it was; until then the call was accepted and changed
// nothing, W13). The times go to the file system through vfs.Chtimes
// (memfs, ext2 and FAT keep them; tarfs and devfs are EROFS). Linux's rules:
// NULL times or UTIME_NOW for both need the owner, root or write
// permission (EACCES); any other time needs the owner or root (EPERM);
// UTIME_OMIT for both is a success that checks nothing; a NULL path is the
// descriptor itself (futimens). BUG-0161: a file a writer has open is
// written back first, so its later write-back cannot stamp over the times.
// AT_SYMLINK_NOFOLLOW names a link, whose
// own times are set (memfs and ext2 keep them; W29-S03: a dangling link's
// had been ENOENT, as its target's were asked for).
// Docs: POSIX_COVERAGE.md (Files), WAVE-29-python.md.

import (
	"encoding/binary"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

const (
	utimeNow  = 1<<30 - 1 // tv_nsec: the current time
	utimeOmit = 1<<30 - 2 // tv_nsec: leave this one
)

type timer interface {
	Chtimes(name string, atime, mtime time.Time) error
}

// utimensat(dirfd, path, times, flags).
func sysUtimensatFn(p *Process, a [6]uint64) (int64, bool) {
	if a[3]&^atSymlinkNofollw != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	atime, mtime, explicit, e := p.readUtimes(a[2])
	if e < 0 {
		return ok(e)
	}
	var name string
	var err error
	switch {
	case a[1] == 0: // futimens
		f := p.fds.get(a[0])
		if f == nil {
			return ok(-int64(syscall.EBADF))
		}
		name, err = p.stillNamed(f)
	case a[3]&atSymlinkNofollw != 0:
		name, err = p.atNoFollow(a[0], a[1])
	default:
		name, err = p.atFollow(a[0], a[1], true)
	}
	if err != nil {
		return ok(errno(err))
	}
	if atime.IsZero() && mtime.IsZero() && explicit {
		return ok(0) // UTIME_OMIT twice
	}
	if name == "" {
		return ok(0) // a descriptor without a path (a pipe): no times to keep
	}
	info, err := p.statPath(name, a[1] == 0 || a[3]&atSymlinkNofollw == 0) // NOFOLLOW: the link itself, dangling or not
	if err != nil {
		return ok(errno(err))
	}
	c := p.Cred()
	switch {
	case explicit && !c.owns(info):
		return ok(-int64(syscall.EPERM))
	case !explicit && !c.owns(info) && !c.allows(info, mayWrite):
		return ok(-int64(syscall.EACCES))
	}
	t, isT := p.files().(timer)
	if !isT {
		return ok(-int64(syscall.EROFS))
	}
	if err := p.sys.written.flushName(name); err != nil { // BUG-0161: its writes first, as Linux's came at write()
		return ok(errno(err))
	}
	return ok(p.sys.onOK(errno(t.Chtimes(name, atime, mtime)), func() { p.sys.note(name, inAttrib, info.IsDir()) }))
}

// readUtimes reads times[2] at va (0: both now): a zero time for
// UTIME_OMIT, and explicit unless both are UTIME_NOW.
func (p *Process) readUtimes(va uint64) (atime, mtime time.Time, explicit bool, e int64) {
	now := fsattr.Now // the file system's instant, its change time's too (BUG-0194)
	if va == 0 {
		return now, now, false, 0
	}
	var b [32]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return time.Time{}, time.Time{}, false, errno(err)
	}
	var out [2]time.Time
	omitted := 0
	for i := range out {
		sec, nsec := int64(binary.LittleEndian.Uint64(b[16*i:])), int64(binary.LittleEndian.Uint64(b[16*i+8:]))
		switch {
		case nsec == utimeNow:
			out[i] = now
		case nsec == utimeOmit:
			omitted++
		case nsec < 0 || nsec >= 1e9:
			return time.Time{}, time.Time{}, false, -int64(syscall.EINVAL)
		default:
			out[i] = time.Unix(sec, nsec)
			explicit = true
		}
	}
	return out[0], out[1], explicit || omitted > 0, 0 // one now and one left alone needs the owner (BUG-0322)
}

func init() { table[280] = sysUtimensatFn }
