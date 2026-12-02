package cgroup

// owner.go - who owns a group (W41-S09): cgroup v2 delegation, as Linux's.
// A group made by mkdir is its maker's, its directory and every file; root
// delegates a group by chown of its directory (and of cgroup.procs,
// cgroup.threads and cgroup.subtree_control, which share the directory's
// owner here), and the owner may then make groups below it, enable the
// controllers its parent gave it, and move its processes between the
// groups it owns (kernel/proc checks the common ancestor's cgroup.procs).
// The limit files of a delegated group stay root's: its parent's owner
// sets them. Never gives a file an owner it did not ask for.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S09).

import (
	"io/fs"
	"syscall"

	"burrow/kernel/fsattr"
)

// delegable are the files a delegated group's owner gets with its directory.
var delegable = map[string]bool{"cgroup.procs": true, "cgroup.threads": true, "cgroup.subtree_control": true}

// OwnerOf is who owns g's directory (file "") or one of its files.
func (g *Group) OwnerOf(file string) (uid, gid uint32) {
	g.tree.mu.Lock()
	defer g.tree.mu.Unlock()
	if file == "" || delegable[file] {
		return g.uid, g.gid
	}
	return g.fuid, g.fgid
}

// attrOf is what stat says of g's directory or file.
func attrOf(g *Group, file string) fsattr.Attr {
	a := attr(g.id, file)
	a.UID, a.GID = g.OwnerOf(file)
	return a
}

// MkdirAs makes a group owned by n's ids (fsattr.Owner: mkdir).
func (f FS) MkdirAs(name string, n fsattr.New) error {
	if err := f.Mkdir(name, n.Mode, n.Mtime); err != nil {
		return err
	}
	g, _, _ := f.Resolve(name)
	f.Tree.mu.Lock()
	g.uid, g.gid, g.fuid, g.fgid = n.UID, n.GID, n.UID, n.GID
	f.Tree.mu.Unlock()
	return nil
}

// Chown gives a group's directory, or a file it delegates, new owners;
// fsattr.Keep leaves one as it is. Other files keep their maker (EPERM).
func (f FS) Chown(name string, uid, gid uint32) error {
	g, file, ok := f.Resolve(name)
	switch {
	case !ok:
		return fs.ErrNotExist
	case file != "" && !delegable[file]:
		return syscall.EPERM
	}
	f.Tree.mu.Lock()
	defer f.Tree.mu.Unlock()
	if uid != fsattr.Keep {
		g.uid = uid
	}
	if gid != fsattr.Keep {
		g.gid = gid
	}
	return nil
}

// Chmod is refused: a group's modes are fixed.
func (f FS) Chmod(string, fs.FileMode) error { return syscall.EPERM }

// WriteFileAs is refused: files are the groups' own.
func (f FS) WriteFileAs(string, []byte, fsattr.New) error { return syscall.EPERM }

// MakeSocketAs is refused.
func (f FS) MakeSocketAs(string, fsattr.New) error { return syscall.EPERM }

var _ fsattr.Owner = FS{}
