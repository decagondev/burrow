package exfat

// owned.go - the volume seen with the owner mount(2) named (BUG-0289): the
// same FS and open files, only what Stat says of them differs.
// Docs: docs/06-guides/UNIX.md.

import (
	"io/fs"

	"burrow/kernel/fsattr"
)

type owned struct {
	*FS
	o fsattr.Owned
}

// As implements fsattr.Ownable.
func (f *FS) As(o fsattr.Owned) fs.FS { return &owned{f, o} }

// MountOptions is for /proc/mounts.
func (v *owned) MountOptions() string { return v.o.String() }

func (v *owned) Stat(name string) (fs.FileInfo, error) {
	i, err := v.FS.Stat(name)
	if err != nil {
		return nil, err
	}
	return v.o.Info(i), nil
}

func (v *owned) Open(name string) (fs.File, error) {
	f, err := v.FS.Open(name)
	switch h := f.(type) {
	case *file:
		h.own = &v.o
	case *dir:
		h.own = &v.o
	}
	return f, err
}

// shown is i as own shows it, nil for no owner named.
func shown(i fs.FileInfo, own *fsattr.Owned) fs.FileInfo {
	if own == nil {
		return i
	}
	return own.Info(i)
}
