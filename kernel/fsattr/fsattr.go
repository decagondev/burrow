// Package fsattr is what a file system knows about a file beyond io/fs
// (W19-S01, S04): its owner, links and inode as fs.FileInfo.Sys(), the
// owner and mode a new file is created with, and the interface of file
// systems that keep owners (ext2, memfs). It sits below kernel/vfs so that
// file systems and the VFS can both use it. Never holds policy: who may do
// what is decided in kernel/proc. Docs: docs/04-plan/waves/WAVE-19-unix.md.
package fsattr

import (
	"io/fs"
	"time"
)

// Attr is a file's Unix attributes, as stat(2) reports them. The mode
// itself (type, permissions, set-uid, set-gid, sticky) is fs.FileInfo.Mode().
type Attr struct {
	UID, GID uint32
	Nlink    uint32 // names (and, for a directory, "." and its children's "..")
	Ino      uint64 // unique within the file system
	Atime    time.Time
	Ctime    time.Time // the inode's last change, not its creation
	Rdev     uint64    // a device node's number, Linux's dev_t (W41-S03: 0/0 is an overlay whiteout)
	// Blocks is the storage the file holds, in 512-byte units, when
	// HasBlocks says the file system keeps it (ext2's i_blocks: a sparse
	// file holds less than its size, W46-S04); without it st_blocks is the
	// size rounded up.
	Blocks    uint64
	HasBlocks bool
}

// Of is info's Attr, and whether the file system gave one. Without one the
// owner is root's.
func Of(info fs.FileInfo) (Attr, bool) {
	a, ok := info.Sys().(Attr)
	return a, ok
}

// New is what a file is created with: its owner, and its mode (permission,
// set-uid, set-gid and sticky bits; the umask already applied).
type New struct {
	UID, GID uint32
	Mode     fs.FileMode
	Mtime    time.Time
}

// Keep, as Chown's uid or gid, leaves that one as it is.
const Keep = ^uint32(0)

// SpecialBits are the mode bits besides the permissions that Chmod sets.
const SpecialBits = fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky

// Owner is a file system that keeps owners. Creating calls take the new
// file's New (an existing file keeps its own owner and mode: WriteFileAs
// then replaces only its data); Chmod and Chown change them ("." is the
// file system's root). The VFS uses them when a file system has them.
type Owner interface {
	WriteFileAs(name string, data []byte, n New) error
	MkdirAs(name string, n New) error
	MakeSocketAs(name string, n New) error
	Chmod(name string, mode fs.FileMode) error
	Chown(name string, uid, gid uint32) error
}

// Linker is a file system that holds links (W19-S05: ext2, memfs). Symlink
// makes name a symbolic link to target, owned and moded as n says; Link
// gives oldname's file the name newname too (not a directory: EPERM; an
// existing newname: EEXIST); Lchown is Chown of a link itself.
type Linker interface {
	Symlink(target, name string, n New) error
	Link(oldname, newname string) error
	Lchown(name string, uid, gid uint32) error
}

// Space is a file system's size in bytes (statfs, df; W23-S03): the whole,
// what is free, and what files use. A file system only memory limits
// (a writable memfs) reports Total 0, and the kernel sizes it as Linux
// sizes tmpfs.
type Space struct{ Total, Free, Used uint64 }

// Sizer is a file system that knows its Space; ReadOnly says whether it
// takes writes at all (the mount table's ro or rw).
type Sizer interface {
	Space() Space
	ReadOnly() bool
}

// Timer is a file system that keeps times a program may set (W29-S02:
// utimensat): Chtimes sets name's access and modification times, and a
// zero time leaves that one as it is (UTIME_OMIT). Now for either asks for
// the file system's own clock, the one reading its change time takes too
// (UTIME_NOW: Linux gives all three the same instant, BUG-0194).
type Timer interface {
	Chtimes(name string, atime, mtime time.Time) error
}

// Now is Chtimes's "the change time's instant" (UTIME_NOW); NowOr turns
// it into now and leaves any other time as it is.
var Now = time.Unix(0, 0).Add(-1)

// NowOr is t, or now when t is Now.
func NowOr(t, now time.Time) time.Time {
	if t.Equal(Now) {
		return now
	}
	return t
}

// Flagger is a file system that keeps Linux's inode attribute flags
// (W37-S04: ext2's, for FS_IOC_GETFLAGS and SETFLAGS); it enforces the
// append-only and immutable ones itself, on every write path.
type Flagger interface {
	Flags(name string) (uint32, error)
	SetFlags(name string, flags uint32) error
}

// Mkdev is Linux's dev_t for a major and minor number (glibc's makedev),
// as st_rdev carries it (W41-S05: devfs's devices have Linux's numbers).
func Mkdev(major, minor uint32) uint64 {
	ma, mi := uint64(major), uint64(minor)
	return mi&0xff | ma&0xfff<<8 | mi&^0xff<<12 | ma&^0xfff<<32
}
