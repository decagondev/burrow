package proc

// openat2.go - openat2(2) (W52-S02; bubblewrap opens its new root's paths
// with it): openat with a struct open_how {flags, mode, resolve} whose
// checks are strict where openat's are lenient, and RESOLVE_* rules for the
// walk (vfs/resolveflags.go). A struct smaller than its first version (24
// bytes) is EINVAL, a larger one whose extra bytes are not zero E2BIG.
// Flags Linux does not know, flags above 32 bits, a mode without O_CREAT
// or O_TMPFILE (or with bits beyond 07777), O_PATH with anything but
// O_DIRECTORY, O_NOFOLLOW and O_CLOEXEC, unknown resolve bits and
// RESOLVE_BENEATH with RESOLVE_IN_ROOT are EINVAL. RESOLVE_CACHED is
// EAGAIN: no lookup is served from a cache alone here, so the caller asks
// again without it, as Linux lets it. RESOLVE_IN_ROOT walks the name from
// the directory (dirfd, or the cwd) as if it were the root; RESOLVE_BENEATH
// refuses an absolute name and any step out of it with EXDEV. With no
// resolve flags the walk is openat's. Never opens what openat would refuse.
// Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S02).

import (
	"encoding/binary"
	"strings"
	"syscall"

	"burrow/kernel/vfs"
)

// open_how's resolve bits (Linux's RESOLVE_*).
const (
	resolveNoXDev       = 0x01
	resolveNoMagiclinks = 0x02
	resolveNoSymlinks   = 0x04
	resolveBeneath      = 0x08
	resolveInRoot       = 0x10
	resolveCached       = 0x20
	resolveAll          = 0x3F

	openHowSize0 = 24       // OPEN_HOW_SIZE_VER0
	oTmpfile     = 0x410000 // __O_TMPFILE | O_DIRECTORY
	// openat2 accepts only the flags Linux knows (VALID_OPEN_FLAGS)
	oValid = oAccMode | oCreat | oExcl | 0x100 /* O_NOCTTY */ | oTrunc | oAppend | oNonblock |
		0x101000 /* O_SYNC, O_DSYNC */ | 0x2000 /* FASYNC */ | 0x4000 /* O_DIRECT */ |
		0x8000 /* O_LARGEFILE */ | oDirectory | oNofollow | 0x40000 /* O_NOATIME */ | oCloexec |
		oPath | oTmpfile
)

// openHow is struct open_how.
type openHow struct{ flags, mode, resolve uint64 }

// readOpenHow copies in an open_how of size bytes, or -errno.
func (p *Process) readOpenHow(va, size uint64) (openHow, int64) {
	switch {
	case size < openHowSize0:
		return openHow{}, -int64(syscall.EINVAL)
	case size > 4096:
		return openHow{}, -int64(syscall.E2BIG)
	}
	b := make([]byte, size)
	if err := p.mem.CopyIn(va, b); err != nil {
		return openHow{}, -int64(syscall.EFAULT)
	}
	for _, c := range b[openHowSize0:] {
		if c != 0 {
			return openHow{}, -int64(syscall.E2BIG)
		}
	}
	le := binary.LittleEndian
	return openHow{le.Uint64(b), le.Uint64(b[8:]), le.Uint64(b[16:])}, 0
}

// check is open_how's validation, as Linux's build_open_flags.
func (h openHow) check() int64 {
	creates := h.flags&oCreat != 0 || h.flags&oTmpfile == oTmpfile
	switch {
	case h.flags>>32 != 0, h.flags&^uint64(oValid) != 0:
		return -int64(syscall.EINVAL)
	case creates && h.mode&^0o7777 != 0, !creates && h.mode != 0:
		return -int64(syscall.EINVAL)
	case h.flags&oPath != 0 && h.flags&^uint64(oPath|oDirectory|oNofollow|oCloexec|0x8000) != 0:
		return -int64(syscall.EINVAL)
	case h.resolve&^resolveAll != 0, h.resolve&(resolveBeneath|resolveInRoot) == resolveBeneath|resolveInRoot:
		return -int64(syscall.EINVAL)
	case h.resolve&resolveCached != 0:
		return -int64(syscall.EAGAIN)
	}
	return 0
}

// walkFlags are h's resolve bits as the VFS's walker keeps them.
func (h openHow) walkFlags() vfs.ResolveFlags {
	var r vfs.ResolveFlags
	for _, b := range []struct {
		bit  uint64
		flag vfs.ResolveFlags
	}{{resolveNoXDev, vfs.NoXDev}, {resolveNoMagiclinks, vfs.NoMagicLinks}, {resolveNoSymlinks, vfs.NoSymlinks},
		{resolveBeneath, vfs.Beneath}, {resolveInRoot, vfs.InRoot}} {
		if h.resolve&b.bit != 0 {
			r |= b.flag
		}
	}
	return r
}

// openat2(dirfd, path, how, size).
func sysOpenat2Fn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	h, e := p.readOpenHow(a[2], a[3])
	if e == 0 {
		e = h.check()
	}
	switch {
	case e != 0:
		return ok(e)
	case h.resolve == 0:
		return ok(p.openAtNet(a[0], a[1], int(h.flags), uint32(h.mode), t.cancel(), t.netNS(), t.caller()))
	}
	name, err := p.mem.CString(a[1], 4096)
	if err != nil {
		return ok(errno(err))
	}
	resolved, err := p.resolveHow(a[0], name, h, t.caller())
	if err != nil {
		return ok(errno(err))
	}
	return ok(p.openName(resolved, strings.HasSuffix(name, "/"), int(h.flags), uint32(h.mode), t.cancel(), t.netNS(), t.caller()))
}

// resolveHow walks name from dirfd under h's resolve rules for who.
func (p *Process) resolveHow(dirfd uint64, name string, h openHow, who vfs.Caller) (string, error) {
	if longPart(name) {
		return "", syscall.ENAMETOOLONG
	}
	if name == "" {
		return "", syscall.ENOENT
	}
	start, _, err := p.rawStart(dirfd, ".") // the directory the walk is held inside
	if err != nil {
		return "", err
	}
	start = cleanPath(start)
	raw := start + "/" + name
	switch {
	case h.resolve&resolveInRoot != 0:
		raw = start + "/" + strings.TrimLeft(name, "/")
		who.Root = start
	case h.resolve&resolveBeneath != 0 && strings.HasPrefix(name, "/"):
		return "", syscall.EXDEV
	case h.resolve&resolveBeneath != 0:
		who.Root = start
	case strings.HasPrefix(name, "/"):
		start, raw = "", p.fromRoot(name)
	}
	who.Resolve = h.walkFlags()
	follow := h.flags&oNofollow == 0 && h.flags&(oCreat|oExcl) != oCreat|oExcl
	c := p.Cred()
	return p.lookupFrom(&c, start, raw, follow, who)
}

func init() {
	ttable[437] = sysOpenat2Fn
}
