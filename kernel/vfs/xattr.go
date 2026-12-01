package vfs

// xattr.go - extended attributes through the mount table (W41-S02): each
// call goes to the file system under the name if it keeps them
// (fsattr.Xattrer: ext2, memfs), else EOPNOTSUPP, as Linux answers on a
// file system without them (FAT, devfs, procfs); a change on a read-only
// mount is EROFS. Never checks who may: kernel/proc does (xattr.go).
// Docs: WAVE-41-oci-podman.md (S02).

import (
	"io/fs"
	"syscall"

	"burrow/kernel/fsattr"
)

// Xattr is name's attribute attr.
func (v *VFS) Xattr(name, attr string) ([]byte, error) {
	x, rel, err := v.xattrer("getxattr", name, false)
	if err != nil {
		return nil, err
	}
	b, err := x.Xattr(rel, attr)
	return b, wrap("getxattr", name, err)
}

// Xattrs is the names of name's attributes.
func (v *VFS) Xattrs(name string) ([]string, error) {
	x, rel, err := v.xattrer("listxattr", name, false)
	if err != nil {
		return nil, err
	}
	n, err := x.Xattrs(rel)
	return n, wrap("listxattr", name, err)
}

// SetXattr sets name's attribute attr (how: fsattr.XattrCreate, XattrReplace or 0).
func (v *VFS) SetXattr(name, attr string, value []byte, how int) error {
	x, rel, err := v.xattrer("setxattr", name, true)
	if err != nil {
		return err
	}
	return wrap("setxattr", name, x.SetXattr(rel, attr, value, how))
}

// RemoveXattr removes name's attribute attr.
func (v *VFS) RemoveXattr(name, attr string) error {
	x, rel, err := v.xattrer("removexattr", name, true)
	if err != nil {
		return err
	}
	return wrap("removexattr", name, x.RemoveXattr(rel, attr))
}

// xattrer is the mount under name that keeps attributes.
func (v *VFS) xattrer(op, name string, change bool) (fsattr.Xattrer, string, error) {
	if !fsattr.ValidPath(name) {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	m, rel, ok := v.resolve(name)
	if !ok {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
	}
	x, isX := m.fsys.(fsattr.Xattrer)
	switch {
	case !isX:
		return nil, "", &fs.PathError{Op: op, Path: name, Err: syscall.EOPNOTSUPP}
	case change && m.flags&ReadOnly != 0:
		return nil, "", &fs.PathError{Op: op, Path: name, Err: syscall.EROFS}
	}
	return x, rel, nil
}
