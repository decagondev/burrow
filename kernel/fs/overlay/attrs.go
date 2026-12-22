package overlay

// attrs.go - an overlay's renames, attribute changes and extended
// attributes (W41-S03), and its open directories. A rename copies the
// source up and moves it within the upper layer; a source a lower layer
// holds leaves a whiteout, and a directory moved over a lower name is
// opaque; a lower or merged directory cannot move (EXDEV, as Linux
// without redirect_dir: mv copies it instead). The overlay's own
// attributes (Config.XattrPrefix) are neither shown nor set through it.
// Docs: WAVE-41-oci-podman.md (S03).

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

// Rename moves oldname to newname as rename(2) does.
func (o *FS) Rename(oldname, newname string) error {
	return o.change("rename", oldname, func() error {
		fo, err := o.lookup(oldname)
		if err != nil {
			return err
		}
		if oldname == newname {
			return nil
		}
		if fo.info.IsDir() && fo.lower {
			return syscall.EXDEV
		}
		if fo.info.IsDir() && (newname == oldname || strings.HasPrefix(newname, oldname+"/")) {
			return syscall.EINVAL
		}
		fn, err := o.lookup(newname)
		switch {
		case err == nil:
			if err := replaceable(fo.info.IsDir(), fn.info.IsDir()); err != nil {
				return err
			}
			if fn.info.IsDir() {
				if err := o.dropUpper(fn, newname); err != nil {
					return err
				}
			}
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
		if err := o.copyUp(oldname); err != nil {
			return err
		}
		if err := o.copyUp(path.Dir(newname)); err != nil {
			return err
		}
		dst := o.at(0, newname)
		wh := false
		if info, err := o.t.Lstat(dst); err == nil && isWhiteout(info) {
			if err := o.t.Remove(dst); err != nil {
				return err
			}
			wh = true
		}
		if err := o.t.Rename(o.at(0, oldname), dst); err != nil {
			return err
		}
		if fo.lower {
			if err := o.whiteout(oldname); err != nil {
				return err
			}
		}
		if fo.info.IsDir() && (wh || fn.lower) {
			return o.t.SetXattr(dst, o.prefix+"opaque", []byte("y"), 0)
		}
		return nil
	})
}

func replaceable(srcDir, dstDir bool) error {
	switch {
	case srcDir && !dstDir:
		return syscall.ENOTDIR
	case !srcDir && dstDir:
		return syscall.EISDIR
	}
	return nil
}

// upperDo copies name up and runs fn on its upper path.
func (o *FS) upperDo(op, name string, fn func(string) error) error {
	return o.change(op, name, func() error {
		if err := o.copyUp(name); err != nil {
			return err
		}
		return fn(o.at(0, name))
	})
}

// Chmod sets name's mode bits.
func (o *FS) Chmod(name string, mode fs.FileMode) error {
	return o.upperDo("chmod", name, func(p string) error { return o.t.Chmod(p, mode) })
}

// Chown sets name's owner and group.
func (o *FS) Chown(name string, uid, gid uint32) error {
	return o.upperDo("chown", name, func(p string) error { return o.t.Chown(p, uid, gid) })
}

// Lchown sets a link's own owner and group.
func (o *FS) Lchown(name string, uid, gid uint32) error {
	return o.upperDo("chown", name, func(p string) error { return o.t.Lchown(p, uid, gid) })
}

// Chtimes sets name's times.
func (o *FS) Chtimes(name string, atime, mtime time.Time) error {
	return o.upperDo("utimes", name, func(p string) error { return o.t.Chtimes(p, atime, mtime) })
}

func (o *FS) private(attr string) bool { return strings.HasPrefix(attr, o.prefix) }

// Xattr is name's attribute attr, from its top layer.
func (o *FS) Xattr(name, attr string) ([]byte, error) {
	f, err := o.lookup(name)
	if err == nil && o.private(attr) {
		err = syscall.EOPNOTSUPP // as Linux's overlay answers for its own
	}
	if err != nil {
		return nil, &fs.PathError{Op: "getxattr", Path: name, Err: err}
	}
	return o.t.Xattr(o.at(f.top(), name), attr)
}

// Xattrs is the names of name's attributes, the overlay's own left out.
func (o *FS) Xattrs(name string) ([]string, error) {
	f, err := o.lookup(name)
	if err != nil {
		return nil, &fs.PathError{Op: "listxattr", Path: name, Err: err}
	}
	all, err := o.t.Xattrs(o.at(f.top(), name))
	var out []string
	for _, a := range all {
		if !o.private(a) {
			out = append(out, a)
		}
	}
	return out, err
}

// SetXattr sets name's attribute attr (copied up first).
func (o *FS) SetXattr(name, attr string, value []byte, how int) error {
	if o.private(attr) {
		return &fs.PathError{Op: "setxattr", Path: name, Err: syscall.EOPNOTSUPP}
	}
	return o.upperDo("setxattr", name, func(p string) error { return o.t.SetXattr(p, attr, value, how) })
}

// RemoveXattr removes name's attribute attr (copied up first).
func (o *FS) RemoveXattr(name, attr string) error {
	if o.private(attr) {
		return &fs.PathError{Op: "removexattr", Path: name, Err: syscall.EOPNOTSUPP}
	}
	return o.upperDo("removexattr", name, func(p string) error { return o.t.RemoveXattr(p, attr) })
}

// dirFile is an open directory: its merged listing, taken at the first
// ReadDir (BUG-0263: at open, describing a directory listed it and read
// every entry's inode); one removed since it was opened lists nothing, as
// on Linux.
type dirFile struct {
	o       *FS
	name    string
	listed  bool
	info    fs.FileInfo
	entries []fs.DirEntry
	off     int
}

func (d *dirFile) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.info.Name(), Err: syscall.EISDIR}
}
func (d *dirFile) Close() error { return nil }

func (d *dirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.listed {
		es, err := d.o.ReadDir(d.name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return nil, err
		}
		d.entries, d.listed = es, true
	}
	rest := d.entries[d.off:]
	if n <= 0 {
		d.off = len(d.entries)
		return rest, nil
	}
	if len(rest) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(rest))
	d.off += n
	return rest[:n], nil
}

// Space is the upper layer's (else the top lower one's) file system's
// size (fsattr.Sizer), where the tree says it.
func (o *FS) Space() fsattr.Space {
	if s, ok := o.base.(interface {
		Space(string) (fsattr.Space, bool)
	}); ok {
		sp, _ := s.Space(o.dirs[0])
		return sp
	}
	return fsattr.Space{}
}

// ReadOnly says whether the overlay has no upper layer (fsattr.Sizer).
func (o *FS) ReadOnly() bool { return !o.upper }
