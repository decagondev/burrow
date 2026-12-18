package vfs

// resolveflags.go - openat2's restrictions on a walk (W52-S02; bubblewrap
// opens every path of its new root with RESOLVE_IN_ROOT and
// RESOLVE_NO_MAGICLINKS). A Caller's Resolve says which apply; the zero
// value is the ordinary walk. NoSymlinks makes following any link ELOOP;
// NoMagicLinks makes following one of procfs's per-process links (a
// descriptor, exe, cwd, root, a namespace) ELOOP; InRoot walks inside the
// Caller's Root as chroot does (Resolve's own rules) and refuses magic
// links with EXDEV; Beneath refuses with EXDEV what would leave Root: a
// ".." above it, an absolute link, a magic link; NoXDev refuses with EXDEV
// a walk that leaves the mount it started on. Never changes how a walk
// with no restriction goes. The walker's small helpers (its root, at)
// live here too, to keep walk.go short. Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md.

import (
	"io/fs"
	"regexp"
	"strings"
	"syscall"
)

// ResolveFlags are openat2's RESOLVE_* restrictions, as the walker keeps them.
type ResolveFlags uint8

const (
	NoXDev       ResolveFlags = 1 << iota // RESOLVE_NO_XDEV
	NoMagicLinks                          // RESOLVE_NO_MAGICLINKS
	NoSymlinks                            // RESOLVE_NO_SYMLINKS
	Beneath                               // RESOLVE_BENEATH: Root is the start, never left
	InRoot                                // RESOLVE_IN_ROOT: Root is the start, as a chroot
)

// magicLink matches procfs's links that are not text (Linux's "magic
// links"): /proc/<pid>[/task/<tid>]/{fd/N, exe, cwd, root, ns/*, map_files/*}.
var magicLink = regexp.MustCompile(`^\d+(/task/\d+)?/(fd/\d+|exe|cwd|root|ns/[a-z_]+|map_files/[^/]+)$`)

// isMagic says whether the link name lies in a proc mount and is magic.
func (v *VFS) isMagic(name string) bool {
	m, rel, ok := v.resolve(name)
	return ok && m.kind == "proc" && magicLink.MatchString(rel)
}

// mayFollow says whether c's walk may follow the link name (whose target
// is target).
func (v *VFS) mayFollow(name, target string, c Caller) error {
	r := c.Resolve
	switch {
	case r == 0:
		return nil
	case r&NoSymlinks != 0:
		return syscall.ELOOP
	case r&(NoMagicLinks|InRoot|Beneath) != 0 && v.isMagic(name):
		if r&NoMagicLinks != 0 {
			return syscall.ELOOP
		}
		return syscall.EXDEV
	case r&Beneath != 0 && len(target) > 0 && target[0] == '/':
		return syscall.EXDEV
	}
	return nil
}

// mountID is the id of the mount holding the walked path done.
func (v *VFS) mountID(done []string) int {
	m, _, _ := v.resolve(join(done))
	return m.id
}

// stayed checks c's NoXDev: the walk at done is still on the mount it
// started on (start).
func (v *VFS) stayed(done []string, start int, c Caller) error {
	if c.Resolve&NoXDev != 0 && v.mountID(done) != start {
		return syscall.EXDEV
	}
	return nil
}

// rootParts are a root directory's components (none for the tree's root).
func rootParts(root string) []string {
	if root == "" || root == "." {
		return nil
	}
	return strings.Split(root, "/")
}

// atRoot says whether the walk stands at the caller's root.
func atRoot(done, root []string) bool {
	if len(done) != len(root) {
		return false
	}
	for i := range done {
		if done[i] != root[i] {
			return false
		}
	}
	return true
}

// at is the path of parts and what is there.
func (v *VFS) at(parts []string) (string, fs.FileInfo, error) {
	p := join(parts)
	info, err := fs.Stat(v, p)
	return p, info, err
}
