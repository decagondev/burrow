package overlay

// copyup.go - the tree an overlay is made from (Tree: the mounter's VFS,
// or memfs in the host tests) and copy-up (W41-S03): before a lower file
// or directory changes, its parents are made in the upper layer, then the
// file is copied there with its owner, mode, times and attributes: data,
// a link, a node made in the work directory and renamed into place, so a
// half-made copy is never seen. A directory is made in place and merges
// with the ones below. Runs with o.mu held. Never writes a lower layer.
// Docs: WAVE-41-oci-podman.md (S03).

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

// Tree is what the overlay needs from the tree its layers live in.
type Tree interface {
	Open(name string) (fs.File, error)
	Lstat(name string) (fs.FileInfo, error)
	ReadLink(name string) (string, error)
	Xattr(name, attr string) ([]byte, error)
	Xattrs(name string) ([]string, error)
	WriteFileAs(name string, data []byte, n fsattr.New) error
	MkdirAs(name string, n fsattr.New) error
	Symlink(target, name string, n fsattr.New) error
	Link(oldname, newname string) error
	Remove(name string) error
	Rename(oldname, newname string) error
	Chmod(name string, mode fs.FileMode) error
	Chown(name string, uid, gid uint32) error
	Lchown(name string, uid, gid uint32) error
	Chtimes(name string, atime, mtime time.Time) error
	SetXattr(name, attr string, value []byte, how int) error
	RemoveXattr(name, attr string) error
	MakeFifoAs(name string, n fsattr.New) error
	MakeSocketAs(name string, n fsattr.New) error
	MakeDeviceAs(name string, n fsattr.New, rdev uint64) error
}

const keptMode = fs.ModePerm | fsattr.SpecialBits

// newOf is what a copy of info is made with.
func newOf(info fs.FileInfo) fsattr.New {
	a, _ := fsattr.Of(info)
	return fsattr.New{UID: a.UID, GID: a.GID, Mode: info.Mode() & keptMode, Mtime: info.ModTime()}
}

// copyUp puts name, and its parents, in the upper layer.
func (o *FS) copyUp(name string) error {
	if !o.upper {
		return syscall.EROFS
	}
	if name == "." {
		return nil
	}
	f, err := o.lookup(name)
	if err != nil {
		return err
	}
	if o.inUpper(f) {
		return nil
	}
	if err := o.copyUp(path.Dir(name)); err != nil {
		return err
	}
	src, dst, info := o.at(f.top(), name), o.at(0, name), f.info
	n := newOf(info)
	if info.IsDir() {
		if err := o.t.MkdirAs(dst, n); err != nil {
			return err
		}
		return o.finish(src, dst, info)
	}
	tmp := o.tmpName()
	if err := o.makeCopy(src, tmp, info, n); err != nil {
		o.t.Remove(tmp)
		return err
	}
	if err := o.finish(src, tmp, info); err != nil {
		o.t.Remove(tmp)
		return err
	}
	return o.t.Rename(tmp, dst)
}

func (o *FS) tmpName() string {
	o.tmp++
	return path.Join(o.work, fmt.Sprintf("#%x", o.tmp))
}

// makeCopy makes dst a copy of src's contents with n's owner and mode.
func (o *FS) makeCopy(src, dst string, info fs.FileInfo, n fsattr.New) error {
	switch m := info.Mode(); {
	case m.IsRegular():
		data, err := o.readAll(src)
		if err != nil {
			return err
		}
		return o.t.WriteFileAs(dst, data, n)
	case m&fs.ModeSymlink != 0:
		target, err := o.t.ReadLink(src)
		if err != nil {
			return err
		}
		return o.t.Symlink(target, dst, n)
	case m&fs.ModeNamedPipe != 0:
		return o.t.MakeFifoAs(dst, n)
	case m&fs.ModeSocket != 0:
		return o.t.MakeSocketAs(dst, n)
	case m&fs.ModeDevice != 0:
		a, _ := fsattr.Of(info)
		n.Mode |= m & (fs.ModeDevice | fs.ModeCharDevice)
		return o.t.MakeDeviceAs(dst, n, a.Rdev)
	}
	return syscall.EOPNOTSUPP
}

func (o *FS) readAll(name string) ([]byte, error) {
	f, err := o.t.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// finish gives dst src's attributes (not the overlay's own) and times.
func (o *FS) finish(src, dst string, info fs.FileInfo) error {
	names, err := o.t.Xattrs(src)
	if err != nil && !errors.Is(err, syscall.EOPNOTSUPP) {
		return err
	}
	for _, x := range names {
		if strings.HasPrefix(x, o.prefix) {
			continue
		}
		v, err := o.t.Xattr(src, x)
		if err == nil {
			err = o.t.SetXattr(dst, x, v, 0)
		}
		if err != nil {
			return err
		}
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil // a link's times are not set through it
	}
	a, _ := fsattr.Of(info)
	return o.t.Chtimes(dst, a.Atime, info.ModTime())
}
