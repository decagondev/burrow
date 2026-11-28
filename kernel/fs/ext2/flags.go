package ext2

// flags.go - an inode's attribute flags (W37-S04): FS_IOC_GETFLAGS and
// SETFLAGS through fsattr.Flagger, and the two every write path keeps,
// as Linux's ext2 does: an immutable inode (IMMUTABLE_FL) is never
// changed, linked, renamed or removed, and nothing is added to or taken
// from an immutable directory; an append-only inode (APPEND_FL) only
// grows, its bytes never change, it is never truncated, renamed, removed,
// linked, chmodded, chowned or retimed, and nothing is taken from an
// append-only directory. Holds for root too: only clearing the flag
// (SetFlags) lifts it, and who may do that is kernel/proc's to decide.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"bytes"
	"syscall"
)

const (
	flagImmutable = 0x10 // EXT2_IMMUTABLE_FL
	flagAppend    = 0x20 // EXT2_APPEND_FL
	// flagsUser are the bits SETFLAGS may change (EXT2_FL_USER_MODIFIABLE).
	flagsUser = 0x000380FF
)

func (in *inode) frozen() bool     { return in.flags&flagImmutable != 0 }
func (in *inode) appendOnly() bool { return in.flags&flagAppend != 0 }

// fixed refuses any change to in but growth: immutable or append-only.
func fixed(in *inode) error {
	if in.frozen() || in.appendOnly() {
		return syscall.EPERM
	}
	return nil
}

// mayAdd refuses a new name in an immutable directory.
func mayAdd(dir *inode) error {
	if dir.frozen() {
		return syscall.EPERM
	}
	return nil
}

// mayTake refuses taking base, which is in, out of dir.
func mayTake(dir, in *inode) error {
	if err := fixed(dir); err != nil {
		return err
	}
	return fixed(in)
}

// Flags is name's attribute flags (a final link followed).
func (f *FS) Flags(name string) (uint32, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, true)
	if err != nil {
		return 0, err
	}
	return in.flags, nil
}

// SetFlags sets name's user-modifiable flags to flags; the rest stay.
func (f *FS) SetFlags(name string, flags uint32) error {
	return f.change("setflags", name, func() error {
		in, err := f.walk(name, true)
		if err != nil {
			return err
		}
		in.flags = in.flags&^flagsUser | flags&flagsUser
		in.ctime = f.stamp()
		return f.putInode(in, false)
	})
}

// mayWrite refuses writing p at off into in unless in is plain, or
// append-only and p leaves every byte it already has as it was (a
// write-back of the last page rewrites some of them).
func (f *FS) mayWrite(in *inode, p []byte, off int64) error {
	switch {
	case in.frozen():
		return syscall.EPERM
	case !in.appendOnly() || off >= in.size:
		return nil
	}
	old := make([]byte, min(int64(len(p)), in.size-off))
	if _, err := newBlockMap(f, in).readAt(old, off); err != nil {
		return err
	}
	if !bytes.Equal(old, p[:len(old)]) {
		return syscall.EPERM
	}
	return nil
}
