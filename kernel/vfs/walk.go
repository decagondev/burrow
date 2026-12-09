package vfs

// walk.go - links through the VFS (W19-S05): Lstat and ReadLink (the VFS
// is an fs.ReadLinkFS), Symlink, Link and Lchown handed to the mount that
// holds the name, and Resolve, the one path walker: a path is taken a
// component at a time, symbolic links are followed (at most 40, then
// ELOOP; the last one only when asked), ".." goes back along the path as
// walked, not as written, and mounts are crossed. Everything else in the
// VFS takes the link-free paths Resolve gives. A file system without links
// (FAT, tarfs before W19, devfs) has none to follow. Since W23-S01 a file
// system's links may read differently for each process (procfs's self):
// ResolveAs and ReadLinkAs carry the Caller to it. Never decides who may
// pass: the visit callback does (kernel/proc checks search permission).
// Docs: docs/04-plan/waves/WAVE-19-unix.md, WAVE-23-proc-virtio.md.

import (
	"errors"
	"io/fs"
	"strings"
	"syscall"

	"burrow/kernel/fsattr"
)

const maxLinks = 40 // as Linux

// Caller is the process (and thread) a path is walked for; the zero Caller
// is the kernel itself. Root (W39-S01) is the caller's root directory, a
// link-free io/fs path ("" or "." for the tree's): ".." stops there and an
// absolute link starts there, as chroot(2) wants.
type Caller struct {
	PID, TID int
	Root     string
}

// Sees is p (an absolute path from the tree's root) as c names it from its
// root (W39-S01, /proc's links): "/" at the root, the part below it, or p
// itself when it lies outside.
func (c Caller) Sees(p string) string {
	if c.Root == "" || c.Root == "." || !strings.HasPrefix(p, "/") {
		return p
	}
	switch r := "/" + c.Root; {
	case p == r:
		return "/"
	case strings.HasPrefix(p, r+"/"):
		return p[len(r):]
	}
	return p
}

// CallerLinks is a file system whose links read differently for each
// caller (procfs: self is the caller's pid). ReadLink without one is
// ReadLinkAs for the zero Caller.
type CallerLinks interface {
	ReadLinkAs(name string, c Caller) (string, error)
}

// Lstat describes name; a final symbolic link is described itself.
func (v *VFS) Lstat(name string) (fs.FileInfo, error) {
	if !fsattr.ValidPath(name) {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: fs.ErrInvalid}
	}
	m, rel, ok := v.resolve(name)
	if rl, isRL := m.fsys.(fs.ReadLinkFS); ok && isRL && rel != "." {
		info, err := rl.Lstat(rel)
		if !errors.Is(err, fs.ErrNotExist) || len(v.below(name)) == 0 {
			return info, wrap("lstat", name, err)
		}
	}
	return fs.Stat(v, name) // a mount's root, or a directory only mounts make
}

// ReadLink is the target of the symbolic link name.
func (v *VFS) ReadLink(name string) (string, error) { return v.ReadLinkAs(name, Caller{}) }

// ReadLinkAs is the target of the symbolic link name, as c sees it.
func (v *VFS) ReadLinkAs(name string, c Caller) (string, error) {
	if !fsattr.ValidPath(name) {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrInvalid}
	}
	m, rel, ok := v.resolve(name)
	if cl, isCL := m.fsys.(CallerLinks); ok && isCL && rel != "." {
		target, err := cl.ReadLinkAs(rel, c)
		return target, v.notLinkBelow("readlink", name, err)
	}
	if rl, isRL := m.fsys.(fs.ReadLinkFS); ok && isRL && rel != "." {
		target, err := rl.ReadLink(rel)
		return target, v.notLinkBelow("readlink", name, err)
	}
	if _, err := fs.Stat(v, name); err != nil {
		return "", err
	}
	return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrInvalid} // not a link
}

// linker is the fsattr.Linker holding name, and name inside it.
func (v *VFS) linker(op, name string) (fsattr.Linker, string, error) {
	w, rel, err := v.writable(op, name)
	if err != nil {
		return nil, "", err
	}
	l, ok := w.(fsattr.Linker)
	if !ok {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: syscall.EPERM} // FAT: no links, as vfat
	}
	return l, rel, nil
}

// Symlink makes name a symbolic link to target.
func (v *VFS) Symlink(target, name string, n NewFile) error {
	l, rel, err := v.linker("symlink", name)
	if err != nil {
		return err
	}
	return wrap("symlink", name, l.Symlink(target, rel, n))
}

// Link gives oldname's file the name newname too, inside one mount (EXDEV
// across mounts, as Linux).
func (v *VFS) Link(oldname, newname string) error {
	l, from, err := v.linker("link", oldname)
	if err != nil {
		return err
	}
	l2, to, err := v.linker("link", newname)
	if err != nil {
		return err
	}
	if l != l2 {
		return &fs.PathError{Op: "link", Path: newname, Err: syscall.EXDEV}
	}
	return wrap("link", oldname, l.Link(from, to))
}

// Lchown sets the owner of name itself, a symbolic link included.
func (v *VFS) Lchown(name string, uid, gid uint32) error {
	l, rel, err := v.linker("lchown", name)
	if err != nil {
		return err
	}
	return wrap("lchown", name, l.Lchown(rel, uid, gid))
}

// Resolve turns raw (a path from the root, as the caller joined it: it may
// hold "", "." and ".." parts and symbolic links) into a link-free io/fs
// path. follow says whether a final link is followed; a trailing slash
// follows it too and asks for a directory. A missing final component is
// not an error (the caller may create it, or say ENOENT); a missing one
// before it is. visit, if not nil, sees every directory the walk looks
// into (the root first) and may refuse with an error.
func (v *VFS) Resolve(raw string, follow bool, visit func(dir string, info fs.FileInfo) error) (string, error) {
	return v.ResolveAs(raw, follow, Caller{}, visit)
}

// ResolveAs is Resolve for c: links that depend on the caller read as c's.
func (v *VFS) ResolveAs(raw string, follow bool, c Caller, visit func(dir string, info fs.FileInfo) error) (string, error) {
	return v.ResolveFrom("", raw, follow, c, visit)
}

// ResolveFrom is ResolveAs for a raw path that starts with start, a
// link-free directory the caller already stands in (its cwd, or a
// directory it holds open): the walk begins there, so visit never sees
// start's ancestors, as Linux's walk begins at the cwd and needs no search
// permission above it (W46-S04). A raw path that does not start with start
// is walked from the root.
func (v *VFS) ResolveFrom(start, raw string, follow bool, c Caller, visit func(dir string, info fs.FileInfo) error) (string, error) {
	var done []string
	if start != "" && (raw == start || strings.HasPrefix(raw, start+"/")) {
		for _, s := range strings.Split(start, "/") {
			if s != "" && s != "." {
				done = append(done, s)
			}
		}
		raw = raw[len(start):]
	}
	todo := strings.Split(raw, "/")
	trailing := strings.HasSuffix(raw, "/")
	links := 0
	root := rootParts(c.Root)
	cur, curInfo, err := v.at(done) // a removed cwd is ENOENT, as on Linux
	if err != nil {
		return "", err
	}
	for len(todo) > 0 {
		part := todo[0]
		todo = todo[1:]
		if part == "" {
			continue
		}
		if !curInfo.IsDir() { // BUG-0160: "file/." too, as Linux
			return "", syscall.ENOTDIR
		}
		if visit != nil { // "." too: it is looked up in cur (BUG-0179)
			if err := visit(cur, curInfo); err != nil {
				return "", err
			}
		}
		if part == "." {
			continue
		}
		if part == ".." {
			if atRoot(done, root) {
				continue // ".." at the caller's root stays there (W39-S01)
			}
			if len(done) > 0 {
				done = done[:len(done)-1]
			}
			if cur, curInfo, err = v.at(done); err != nil {
				return "", err
			}
			continue
		}
		next := join(append(done, part))
		info, err := v.Lstat(next)
		last := rest(todo)
		switch {
		case errors.Is(err, fs.ErrNotExist) && last:
			return next, nil
		case err != nil:
			return "", err
		}
		if info.Mode()&fs.ModeSymlink != 0 && (!last || follow || trailing) {
			if links++; links > maxLinks {
				return "", syscall.ELOOP
			}
			target, err := v.ReadLinkAs(next, c)
			if err != nil {
				return "", err
			}
			if strings.HasPrefix(target, "/") {
				done = append([]string(nil), root...) // from the caller's root (W39-S01)
			}
			todo = append(strings.Split(target, "/"), todo...)
			if cur, curInfo, err = v.at(done); err != nil {
				return "", err
			}
			continue
		}
		done, cur, curInfo = append(done, part), next, info
	}
	if trailing && !curInfo.IsDir() {
		return "", syscall.ENOTDIR
	}
	return cur, nil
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

func join(parts []string) string {
	if len(parts) == 0 {
		return "."
	}
	return strings.Join(parts, "/")
}

// rest says whether nothing but "" and "." parts is left.
// rest says whether nothing but slashes follows: a final "." or ".." names
// a directory that must be there (BUG-0160: "missing/." is ENOENT, never a
// name to create).
func rest(todo []string) bool {
	for _, p := range todo {
		if p != "" {
			return false
		}
	}
	return true
}
