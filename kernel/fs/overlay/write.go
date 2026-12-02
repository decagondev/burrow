package overlay

// write.go - opening and changing an overlay (W41-S03): a file opens from
// the top layer holding it, a directory as the merged listing; a new name
// goes in the upper layer (over a whiteout, which it replaces; a directory
// made there is opaque), a removed name that a lower layer holds leaves a
// whiteout, a rename moves within the upper layer (a lower or merged
// directory: EXDEV, as Linux without redirect_dir), and every other change
// copies the file up first. Never writes a lower layer.
// Docs: WAVE-41-oci-podman.md (S03); overlay.go, copyup.go.

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

const maxLinks = 40

// follow is name with links followed inside the overlay.
func (o *FS) follow(name string) (string, found, error) {
	for i := 0; i <= maxLinks; i++ {
		f, err := o.lookup(name)
		if err != nil || f.info.Mode()&fs.ModeSymlink == 0 {
			return name, f, err
		}
		target, err := o.t.ReadLink(o.at(f.top(), name))
		if err != nil {
			return "", found{}, err
		}
		if path.IsAbs(target) {
			name = path.Clean(target[1:])
		} else {
			name = path.Join(path.Dir(name), target)
		}
		if name == "" || name == ".." || len(name) > 2 && name[:3] == "../" {
			name = "."
		}
	}
	return "", found{}, syscall.ELOOP
}

// Open opens name (fs.FS), a final link followed.
func (o *FS) Open(name string) (fs.File, error) {
	name, f, err := o.follow(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	info := layerInfo{f.info, path.Base(name), f.top()}
	if f.info.IsDir() {
		es, err := o.entries(f, name)
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: name, Err: err}
		}
		return &dirFile{info: info, entries: es}, nil
	}
	file, err := o.t.Open(o.at(f.top(), name))
	if err != nil {
		return nil, err
	}
	if ra, isRA := file.(io.ReaderAt); isRA { // BUG-0141: mmap and pread need ReadAt
		return statAtAs{statAs{file, info}, ra}, nil
	}
	return statAs{file, info}, nil
}

// Stat describes name, a final link followed (fs.StatFS).
func (o *FS) Stat(name string) (fs.FileInfo, error) {
	name, f, err := o.follow(name)
	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: err}
	}
	return layerInfo{f.info, path.Base(name), f.top()}, nil
}

type statAs struct {
	fs.File
	info fs.FileInfo
}

func (s statAs) Stat() (fs.FileInfo, error) { return s.info, nil }

// statAtAs is statAs of a file that reads at an offset (BUG-0141: glibc's
// loader maps its libraries, which an overlay file without ReadAt refused).
type statAtAs struct {
	statAs
	ra io.ReaderAt
}

func (s statAtAs) ReadAt(b []byte, off int64) (int, error) { return s.ra.ReadAt(b, off) }

// Seek passes through when the layer's file seeks.
func (s statAtAs) Seek(off int64, whence int) (int64, error) {
	if sk, isSk := s.statAs.File.(io.Seeker); isSk {
		return sk.Seek(off, whence)
	}
	return 0, syscall.ESPIPE
}

// change runs op under the lock, with name's errors as a PathError.
func (o *FS) change(op, name string, fn func() error) error {
	if !o.upper {
		return &fs.PathError{Op: op, Path: name, Err: syscall.EROFS}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := fn(); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return &fs.PathError{Op: op, Path: name, Err: err}
	}
	return nil
}

// create makes a new name with make (given its upper path): EEXIST if
// the overlay shows one; over a whiteout, which goes; a directory made
// over one is opaque.
func (o *FS) create(op, name string, dir bool, make func(dst string) error) error {
	return o.change(op, name, func() error {
		if _, err := o.lookup(name); err == nil {
			return fs.ErrExist
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := o.copyUp(path.Dir(name)); err != nil {
			return err
		}
		dst := o.at(0, name)
		wh := false
		if info, err := o.t.Lstat(dst); err == nil && isWhiteout(info) {
			if err := o.t.Remove(dst); err != nil {
				return err
			}
			wh = true
		}
		if err := make(dst); err != nil {
			return err
		}
		if dir && wh {
			return o.t.SetXattr(dst, o.prefix+"opaque", []byte("y"), 0)
		}
		return nil
	})
}

// WriteFileAs writes name's data: an existing file is copied up first
// and keeps its owner and mode.
func (o *FS) WriteFileAs(name string, data []byte, n fsattr.New) error {
	o.mu.Lock()
	_, err := o.lookup(name)
	o.mu.Unlock()
	if err == nil {
		return o.change("write", name, func() error {
			if err := o.copyUp(name); err != nil {
				return err
			}
			return o.t.WriteFileAs(o.at(0, name), data, n)
		})
	}
	return o.create("write", name, false, func(dst string) error { return o.t.WriteFileAs(dst, data, n) })
}

// WriteFile is WriteFileAs for root (vfs.Writable).
func (o *FS) WriteFile(name string, data []byte, mode fs.FileMode, mtime time.Time) error {
	return o.WriteFileAs(name, data, fsattr.New{Mode: mode, Mtime: mtime})
}

// MkdirAs makes directory name.
func (o *FS) MkdirAs(name string, n fsattr.New) error {
	return o.create("mkdir", name, true, func(dst string) error { return o.t.MkdirAs(dst, n) })
}

// Mkdir is MkdirAs for root (vfs.Writable).
func (o *FS) Mkdir(name string, mode fs.FileMode, mtime time.Time) error {
	return o.MkdirAs(name, fsattr.New{Mode: mode, Mtime: mtime})
}

// Symlink makes name a link to target.
func (o *FS) Symlink(target, name string, n fsattr.New) error {
	return o.create("symlink", name, false, func(dst string) error { return o.t.Symlink(target, dst, n) })
}

// MakeFifoAs makes a named pipe's node.
func (o *FS) MakeFifoAs(name string, n fsattr.New) error {
	return o.create("mknod", name, false, func(dst string) error { return o.t.MakeFifoAs(dst, n) })
}

// MakeSocketAs makes a socket's node.
func (o *FS) MakeSocketAs(name string, n fsattr.New) error {
	return o.create("bind", name, false, func(dst string) error { return o.t.MakeSocketAs(dst, n) })
}

// MakeDeviceAs makes a device node (n.Mode's type bits say which kind).
func (o *FS) MakeDeviceAs(name string, n fsattr.New, rdev uint64) error {
	return o.create("mknod", name, false, func(dst string) error { return o.t.MakeDeviceAs(dst, n, rdev) })
}

// Link gives oldname's file the name newname too (copied up first).
func (o *FS) Link(oldname, newname string) error {
	if err := o.change("link", oldname, func() error { return o.copyUp(oldname) }); err != nil {
		return err
	}
	return o.create("link", newname, false, func(dst string) error { return o.t.Link(o.at(0, oldname), dst) })
}

// whiteout hides name's lower files.
func (o *FS) whiteout(name string) error {
	return o.t.MakeDeviceAs(o.at(0, name), fsattr.New{Mode: fs.ModeDevice | fs.ModeCharDevice}, 0)
}

// Remove removes a file or an empty directory; a whiteout stays where a
// lower layer holds the name.
func (o *FS) Remove(name string) error {
	return o.change("remove", name, func() error {
		f, err := o.lookup(name)
		if err != nil {
			return err
		}
		if err := o.dropUpper(f, name); err != nil {
			return err
		}
		if f.lower {
			if err := o.copyUp(path.Dir(name)); err != nil {
				return err
			}
			return o.whiteout(name)
		}
		return nil
	})
}

// dropUpper removes name's upper entry, a directory only if the merged
// one is empty (its whiteouts go with it).
func (o *FS) dropUpper(f found, name string) error {
	if f.info.IsDir() {
		es, err := o.entries(f, name)
		if err != nil {
			return err
		}
		if len(es) > 0 {
			return syscall.ENOTEMPTY
		}
	}
	if !o.inUpper(f) {
		return nil
	}
	if f.info.IsDir() {
		es, err := o.readDir(o.at(0, name))
		if err != nil {
			return err
		}
		for _, e := range es { // only whiteouts are left
			if err := o.t.Remove(o.at(0, path.Join(name, e.Name()))); err != nil {
				return err
			}
		}
	}
	return o.t.Remove(o.at(0, name))
}
