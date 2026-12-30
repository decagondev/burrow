package proc

// stat.go - the stat family: stat, lstat, fstat, newfstatat, and statx
// (W14-S03, from the same struct stat). There are no symbolic links yet, so
// lstat is stat and readlink says "not a link" (-EINVAL); since W19-S05
// lstat and AT_SYMLINK_NOFOLLOW describe a link itself. The inode number,
// links, owner and times come from the file system's vfs.Attr when it gives
// one (ext2 since W19-S01); otherwise the owner is root and the inode a hash
// of the path. Never decides anything from them. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"io/fs"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/vfs"
)

const (
	statBytes  = 144 // struct stat
	statxBytes = 256 // struct statx

	statxBasicStats = 0x7ff      // STATX_TYPE ... STATX_BLOCKS
	statxReserved   = 0x80000000 // STATX__RESERVED
	atNoAutomount   = 0x800
	atStatxSyncType = 0x6000
)

// statBuf is Linux's struct stat for info.
func statBuf(name string, info fs.FileInfo) []byte {
	st := make([]byte, statBytes)
	put := func(off int, v uint64) { binary.LittleEndian.PutUint64(st[off:], v) }
	mtime := info.ModTime()
	ino, nlink, atime, ctime := inoOf(name, info), uint64(1), mtime, mtime
	if a, ok := vfs.AttrOf(info); ok {
		nlink = uint64(a.Nlink)
		atime, ctime = a.Atime, a.Ctime
		binary.LittleEndian.PutUint32(st[28:], a.UID) // st_uid
		put(40, a.Rdev)                               // st_rdev (W41-S03: device nodes on ext2 and memfs)
		binary.LittleEndian.PutUint32(st[32:], a.GID) // st_gid
	}
	put(8, ino)
	put(16, nlink)
	binary.LittleEndian.PutUint32(st[24:], uint32(unixMode(info.Mode()))) // st_mode
	put(48, uint64(info.Size()))
	put(56, PageSize)                                                         // st_blksize
	put(64, blocksOf(info))                                                   // st_blocks
	for off, t := range map[int]time.Time{72: atime, 88: mtime, 104: ctime} { // st_atim, st_mtim, st_ctim
		put(off, uint64(t.Unix()))         // seconds, rounded down before 1970 as a timespec is
		put(off+8, uint64(t.Nanosecond())) // BUG-0092: the nanoseconds too (they were 0)
	}
	return st
}

// blocksOf is info's st_blocks: what the file system says the file holds
// (W46-S04: a sparse ext2 file holds less than its size), plus the pages an
// open file has written and not yet written back; else its size rounded up.
func blocksOf(info fs.FileInfo) uint64 {
	a, ok := vfs.AttrOf(info)
	if !ok || !a.HasBlocks {
		return uint64(info.Size()+511) / 512
	}
	if p, ok := info.(interface{ PendingSectors() uint64 }); ok {
		return a.Blocks + p.PendingSectors()
	}
	return a.Blocks
}

// inoOf is name's inode number: the file system's, else a hash of the path
// (stable per path). getdents64 gives the same (BUG-0045).
func inoOf(name string, info fs.FileInfo) uint64 {
	if a, ok := vfs.AttrOf(info); ok && a.Ino != 0 { // devfs's groups give none (W40-S10)
		return a.Ino
	}
	h := fnv.New64a()
	h.Write([]byte(name))
	return h.Sum64() | 1
}

// withDev sets st_dev to a number for the mount holding name, so that
// programs tell file systems apart (df, find -xdev; W23-S03): an anonymous
// device, major 0, as Linux gives tmpfs and procfs.
func (p *Process) withDev(st []byte, name string) []byte {
	if d, ok := p.files().(interface{ DevOf(string) uint64 }); ok && d.DevOf(name) != 0 {
		binary.LittleEndian.PutUint64(st[0:], d.DevOf(name)) // W42-S06: the disk's own number
	} else if m, ok := p.files().(interface{ MountOf(string) string }); ok {
		h := fnv.New32a()
		h.Write([]byte(m.MountOf(name)))
		binary.LittleEndian.PutUint64(st[0:], uint64(h.Sum32()%0xFFFF+1)) // st_dev
	}
	if c := p.Cred(); c.User != nil { // W41-S08: the owner as p's user namespace names it (65534 unmapped)
		le := binary.LittleEndian
		le.PutUint32(st[28:], c.User.fromKernel(le.Uint32(st[28:]), false))
		le.PutUint32(st[32:], c.User.fromKernel(le.Uint32(st[32:]), true))
	}
	return st
}

func unixMode(m fs.FileMode) uint64 {
	t := uint64(syscall.S_IFREG)
	switch {
	case m.IsDir():
		t = syscall.S_IFDIR
	case m&fs.ModeCharDevice != 0:
		t = syscall.S_IFCHR
	case m&fs.ModeDevice != 0:
		t = syscall.S_IFBLK
	case m&fs.ModeSymlink != 0:
		t = syscall.S_IFLNK
	case m&fs.ModeNamedPipe != 0:
		t = syscall.S_IFIFO
	case m&fs.ModeSocket != 0:
		t = syscall.S_IFSOCK
	}
	if m&fs.ModeSetuid != 0 {
		t |= syscall.S_ISUID
	}
	if m&fs.ModeSetgid != 0 {
		t |= syscall.S_ISGID
	}
	if m&fs.ModeSticky != 0 {
		t |= syscall.S_ISVTX
	}
	return t | uint64(m.Perm())
}

// fdStat is struct stat for an open descriptor, or -errno.
func (p *Process) fdStat(fd uint64) ([]byte, int64) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, -int64(syscall.EBADF)
	}
	return p.fileStat(f)
}

// fileStat is struct stat for an open description.
func (p *Process) fileStat(f *file) ([]byte, int64) {
	if f.console != nil {
		return p.withDev(statBuf("dev/console", consoleInfo{}), "dev/console"), 0
	}
	info, err := f.f.Stat()
	if _, isFifo := f.f.(interface{ fifoNode() }); isFifo { // a named pipe: its node, as Linux
		if node, e := p.statPath(f.getPath(), true); e == nil && node.Mode().Type() == fs.ModeNamedPipe {
			info = node
		}
	}
	if ptyNumber(f.getPath()) >= 0 { // a slave: as stat of its name says (ptyowner.go)
		info, err = p.sys.ptyInfo(f.getPath())
	}
	if err != nil {
		return nil, errno(err)
	}
	info = p.sharedStat(f, info) // BUG-0188: a writer's size (readshared.go)
	st := p.withDev(statBuf(f.getPath(), info), f.getPath())
	if f.getPath() == "" { // a pipe's or socket's own number, the one /proc/<pid>/fd shows (BUG-0322)
		var ino uint64
		if _, n, has := strings.Cut(target(f), ":["); has {
			fmt.Sscanf(n, "%d]", &ino)
		}
		if ino != 0 {
			binary.LittleEndian.PutUint64(st[8:], ino)
		}
	}
	return st, 0
}

// statOf is struct stat for name relative to dirfd; with AT_EMPTY_PATH and
// an empty (or NULL) name, for dirfd itself.
func (p *Process) statOf(dirfd, nameVA, flags uint64) ([]byte, int64) {
	if flags&atEmptyPath != 0 {
		if nameVA == 0 {
			return p.fdStat(dirfd)
		}
		if s, err := p.mem.CString(nameVA, 1); err == nil && s == "" {
			return p.fdStat(dirfd)
		}
	}
	follow := flags&atSymlinkNofollw == 0
	name, err := p.atFollow(dirfd, nameVA, follow)
	var info fs.FileInfo
	if err == nil {
		info, err = p.statPath(name, follow)
	}
	if err != nil {
		if st, e, done := p.statPathless(dirfd, nameVA, follow); done {
			return st, e
		}
		return nil, errno(err)
	}
	return p.withDev(statBuf(name, info), name), 0
}

// statPathless is stat of /proc/<pid>/fd/N for a descriptor without a path
// (a pipe), or of a link that leads there (/dev/stdin): the walker cannot
// follow its "pipe:[N]", so it is the description's (BUG-0086, Node's
// realpath of /dev/stdin). done is false for any other name.
func (p *Process) statPathless(dirfd, nameVA uint64, follow bool) ([]byte, int64, bool) {
	if !follow {
		return nil, 0, false
	}
	last, err := p.atNoFollow(dirfd, nameVA)
	if err != nil {
		return nil, 0, false
	}
	toward := p.towardProcFD(last)
	d, e := p.pathlessFD(toward)
	if d == nil && e == 0 { // W41-S01: /proc/<pid>/ns/<kind>, whose inode is the part's number (podman's check of the user namespace)
		if d, e = p.nsFD(toward); d != nil {
			defer d.unref()
		}
	}
	switch {
	case e != 0:
		return nil, e, true
	case d == nil:
		return nil, 0, false
	}
	st, e := p.fileStat(d)
	return st, e, true
}

func (p *Process) copyStat(st []byte, e int64, bufVA uint64) int64 {
	if e < 0 {
		return e
	}
	return errno(p.mem.CopyOut(bufVA, st))
}

func sysFstatFn(p *Process, a [6]uint64) (int64, bool) {
	st, e := p.fdStat(a[0])
	return ok(p.copyStat(st, e, a[1]))
}

// stat and lstat (no symbolic links yet: the same thing).
func sysStatFn(p *Process, a [6]uint64) (int64, bool) {
	st, e := p.statOf(atFDCWDArg, a[0], 0)
	return ok(p.copyStat(st, e, a[1]))
}

// lstat: a final link is described itself (W19-S05).
func sysLstatFn(p *Process, a [6]uint64) (int64, bool) {
	st, e := p.statOf(atFDCWDArg, a[0], atSymlinkNofollw)
	return ok(p.copyStat(st, e, a[1]))
}

func sysNewfstatatFn(p *Process, a [6]uint64) (int64, bool) {
	if uint32(a[3])&^(atEmptyPath|atSymlinkNofollw|atNoAutomount|atStatxSyncType) != 0 { // BUG-0298
		return ok(-int64(syscall.EINVAL))
	}
	st, e := p.statOf(a[0], a[1], a[3])
	return ok(p.copyStat(st, e, a[2]))
}

// statx(dirfd, path, flags, mask, buf): every basic field, whatever mask
// asks for (Linux may return more than asked); no birth time.
func sysStatxFn(p *Process, a [6]uint64) (int64, bool) {
	if a[2]&^(atEmptyPath|atSymlinkNofollw|atNoAutomount|atStatxSyncType) != 0 || a[3]&statxReserved != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	st, e := p.statOf(a[0], a[1], a[2])
	if e < 0 {
		return ok(e)
	}
	return ok(errno(p.mem.CopyOut(a[4], statx(st))))
}

// readlink and readlinkat (W19-S05): the target, at most size bytes of it
// and no NUL; -EINVAL for anything but a link.
func sysReadlinkFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.readlinkAt(atFDCWDArg, a[0], a[1], a[2]))
}

func sysReadlinkatFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.readlinkAt(a[0], a[1], a[2], a[3]))
}

func (p *Process) readlinkAt(dirfd, nameVA, bufVA, size uint64) int64 {
	if int64(size) <= 0 {
		return -int64(syscall.EINVAL)
	}
	name, err := p.readlinkName(dirfd, nameVA) // opath.go: "" is an O_PATH link's own (BUG-0195)
	if err != nil {
		return errno(err)
	}
	rl, ok := p.files().(fs.ReadLinkFS)
	if !ok {
		if _, err := fs.Stat(p.files(), name); err != nil {
			return errno(err)
		}
		return -int64(syscall.EINVAL)
	}
	var target string
	if cl, as := p.files().(interface {
		ReadLinkAs(string, vfs.Caller) (string, error)
	}); as {
		target, err = cl.ReadLinkAs(name, p.caller()) // /proc/self (W23-S01)
	} else {
		target, err = rl.ReadLink(name)
	}
	if err != nil {
		return errno(err)
	}
	b := []byte(target)[:min(uint64(len(target)), size)]
	if err := p.mem.CopyOut(bufVA, b); err != nil {
		return errno(err)
	}
	return int64(len(b))
}

func init() {
	for nr, h := range map[uint64]handler{
		332: sysStatxFn, 89: sysReadlinkFn, 267: sysReadlinkatFn,
	} {
		table[nr] = h
	}
}
