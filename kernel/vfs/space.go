package vfs

// space.go - what statfs and /proc/mounts ask of a mount (W23-S03): its
// size, from the file system's fsattr.Sizer, and whether it is read-only.
// Docs: docs/04-plan/waves/WAVE-23-proc-virtio.md.

import (
	"io/fs"

	"burrow/kernel/fsattr"
)

// Space is the size of the file system holding name; ok is false when it
// does not know (devfs, procfs).
func (v *VFS) Space(name string) (fsattr.Space, bool) {
	m, _, found := v.resolve(name)
	if s, isSizer := m.fsys.(fsattr.Sizer); found && isSizer {
		return s.Space(), true
	}
	return fsattr.Space{}, false
}

// MountOf is the mount point holding name ("." for the root, "" for none):
// stat's st_dev tells mounts apart by it (W23-S03).
func (v *VFS) MountOf(name string) string {
	m, _, ok := v.resolve(name)
	if !ok {
		return ""
	}
	return m.point
}

// DevOf is the number of the disk behind the mount holding name, 0 when
// none was named (W42-S06, SetSource).
func (v *VFS) DevOf(name string) uint64 {
	m, _, ok := v.resolve(name)
	if !ok {
		return 0
	}
	return m.dev
}

// Stat describes name as opening it would; what cannot be opened (a socket
// node in devfs, W23-S06) is described by its file system's own Stat.
func (v *VFS) Stat(name string) (fs.FileInfo, error) {
	f, err := v.Open(name)
	if err == nil {
		defer f.Close()
		return f.Stat()
	}
	if m, rel, ok := v.resolve(name); ok && rel != "." {
		if info, serr := fs.Stat(m.fsys, rel); serr == nil {
			return info, nil
		}
	}
	return nil, err
}

// readOnly says whether fsys takes no writes: it says so, or it is not Writable.
func readOnly(fsys any) bool {
	if s, ok := fsys.(fsattr.Sizer); ok {
		return s.ReadOnly()
	}
	_, w := fsys.(Writable)
	return !w
}

// FSOf is the file system that holds name (W39-S03: kernel/proc asks a
// /proc path's procfs which pid namespace numbers it), nil for none.
func (v *VFS) FSOf(name string) fs.FS {
	m, _, ok := v.resolve(name)
	if !ok {
		return nil
	}
	return m.fsys
}

// FSPath is the file system that holds name and name inside it (W39-S04:
// kernel/proc opens a cgroup2 file itself).
func (v *VFS) FSPath(name string) (fs.FS, string) {
	m, inner, ok := v.resolve(name)
	if !ok {
		return nil, ""
	}
	return m.fsys, inner
}
