// Package vfs is the kernel's file tree: a mount table that is itself an
// io/fs.FS (E07.F02). A path goes to the file system mounted at its longest
// matching prefix; listing a directory shows the mount points inside it,
// even when the parent file system has no such directory.
//
// Reading uses io/fs, so every file system (and the VFS as a whole) is
// checked with testing/fstest.TestFS. Writing goes through Writable, which
// read-only file systems (tarfs) simply do not implement. Paths here are
// io/fs paths ("etc/motd", "." for the root); Clean converts "/etc/motd".
package vfs

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

// Writable is a file system that can change (memfs, devfs).
type Writable interface {
	fs.FS
	WriteFile(name string, data []byte, mode fs.FileMode, mtime time.Time) error
	Mkdir(name string, mode fs.FileMode, mtime time.Time) error
	Remove(name string) error
}

// VFS is safe for concurrent use.
type VFS struct {
	mu     sync.RWMutex
	mounts []mount // longest point first; at one point, the newest first
	now    func() time.Time
	views  *views // W39-S02: the mount namespaces' tables this one was copied with (views.go)
	unit   int    // BUG-0326: differs between views of different user namespaces
}

type mount struct {
	point string // "." is the root
	fsys  fs.FS
	kind  string
	// W39-S01 (mounts.go): where the mount starts inside fsys ("." its
	// root; a bind mount's source), its flags, its number and its parent's,
	// and what mount(2) was given as the source
	base       string
	flags      MountFlags
	id, parent int
	source     string
	// W41-S04 (propagate.go): the peer group it shares mounts with (0:
	// none), the group it receives them from as a slave (0: none), and
	// whether it may be bound elsewhere
	group, master int
	unbindable    bool
	// BUG-0326: a mount that came from a mount namespace of another user
	// namespace: flags that may not be cleared, and whether it may not be
	// taken away or left out of a bind (it hides what is below it)
	kept   MountFlags
	locked bool
	dev    uint64 // W42-S06: the disk's number (SetSource), 0 for none
}

// MountInfo describes one mount, for `mounts` and /proc/mounts (ReadOnly
// since W23-S03: a file system that cannot be written, or says it is not;
// since W39-S01 also a mount made read-only).
type MountInfo struct {
	Point, Kind string
	ReadOnly    bool
	// W39-S01: /proc/<pid>/mountinfo's fields
	ID, Parent int
	Root       string // the mount's root inside its file system ("/", or a bind's source)
	Source     string
	Flags      MountFlags
	FSOptions  string // the file system's own options (W41-S03: an overlay's lowerdir=...)
	// W41-S04: mountinfo's shared:N, master:N and unbindable
	Group, Master int
	Unbindable    bool
	Dev           uint64 // W42-S06: the disk it is on (mountinfo's major:minor), 0 for none
}

func New() *VFS { return &VFS{now: time.Now} }

// Clean turns a user path ("/etc/motd", "etc//x/", "/") into an io/fs path.
func Clean(p string) string {
	if c := strings.TrimPrefix(path.Clean("/"+p), "/"); c != "" {
		return c
	}
	return "."
}

// Mount attaches fsys at point (an io/fs path). The kernel's points are
// unique; mount(2)'s may be stacked (MountOver, mounts.go).
func (v *VFS) Mount(point string, fsys fs.FS, kind string) error {
	if !fsattr.ValidPath(point) {
		return &fs.PathError{Op: "mount", Path: point, Err: fs.ErrInvalid}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, m := range v.mounts {
		if m.point == point {
			return &fs.PathError{Op: "mount", Path: point, Err: fs.ErrExist}
		}
	}
	v.addLocked(mount{point: point, fsys: fsys, kind: kind, base: ".", source: kind})
	return nil
}

func depth(p string) int {
	if p == "." {
		return 0
	}
	return strings.Count(p, "/") + 1
}

// KindOf is the kind of the mount that holds name ("tarfs", "fat32", ...;
// statfs, W16-S02), or "" when nothing does.
func (v *VFS) KindOf(name string) string {
	m, _, ok := v.resolve(name)
	if !ok {
		return ""
	}
	return m.kind
}

// Mounts lists the mount table, root first.
func (v *VFS) Mounts() []MountInfo {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]MountInfo, 0, len(v.mounts))
	for i := len(v.mounts) - 1; i >= 0; i-- {
		m := v.mounts[i]
		if Detached(m.point) { // BUG-0229: kept for open descriptors, not in the table
			continue
		}
		out = append(out, MountInfo{Point: "/" + strings.TrimPrefix(m.point, "."), Kind: m.kind,
			ReadOnly: readOnly(m.fsys) || m.flags&ReadOnly != 0, ID: m.id, Parent: m.parent,
			Root: "/" + strings.TrimPrefix(m.base, "."), Source: m.source, Flags: m.flags,
			Group: m.group, Master: m.master, Unbindable: m.unbindable, Dev: m.dev})
		if o, ok := m.fsys.(interface{ MountOptions() string }); ok { // W41-S03: an overlay's layers
			out[len(out)-1].FSOptions = o.MountOptions()
		}
	} // the shallowest first; at one point, the oldest first
	return out
}

// resolve finds the mount for name and the path inside its file system
// (below a bind mount's base, W39-S01).
func (v *VFS) resolve(name string) (mount, string, bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.resolveLocked(name)
}

func (v *VFS) resolveLocked(name string) (mount, string, bool) {
	for _, m := range v.mounts {
		switch {
		case m.point == ".":
			return m, inside(m.base, name), true
		case name == m.point:
			return m, m.base, true
		case strings.HasPrefix(name, m.point+"/"):
			return m, inside(m.base, name[len(m.point)+1:]), true
		}
	}
	return mount{}, "", false
}

// children are the mount points directly inside directory dir.
func (v *VFS) children(dir string) []mount {
	v.mu.RLock()
	defer v.mu.RUnlock()
	var out []mount
	for _, m := range v.mounts {
		if m.point != "." && path.Dir(m.point) == dir {
			out = append(out, m)
		}
	}
	return out
}

// Open implements fs.FS.
func (v *VFS) Open(name string) (fs.File, error) {
	if !fsattr.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	m, rel, ok := v.resolve(name)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	f, err := m.fsys.Open(rel)
	if err != nil {
		if extra := v.below(name); errors.Is(err, fs.ErrNotExist) && len(extra) > 0 {
			return newMergedDir(virtualDir{path.Base(name)}, extra) // only mounts make it (BUG-0030)
		}
		return nil, &fs.PathError{Op: "open", Path: name, Err: unwrap(err)}
	}
	if st, err := f.Stat(); name == m.point && name != "." && err == nil && st.IsDir() {
		f = renamed{f, path.Base(name)} // a mount root is named after its point; a bound file stays itself (W39-S01)
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		if extra := v.below(name); len(extra) > 0 {
			return newMergedDir(f, extra)
		}
	}
	return f, nil
}

func unwrap(err error) error {
	if pe, ok := err.(*fs.PathError); ok {
		return pe.Err
	}
	return err
}

func (v *VFS) writable(op, name string) (Writable, string, error) {
	if !fsattr.ValidPath(name) {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	m, rel, ok := v.resolve(name)
	if !ok {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
	}
	w, ok := m.fsys.(Writable)
	if s, isS := m.fsys.(fsattr.Sizer); !ok && isS && s.ReadOnly() { // W56-S04: NTFS
		return nil, "", &fs.PathError{Op: op, Path: name, Err: syscall.EROFS}
	}
	if !ok || rel == "." {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrPermission}
	}
	if m.flags&ReadOnly != 0 { // W39-S01: a mount made read-only
		return nil, "", &fs.PathError{Op: op, Path: name, Err: syscall.EROFS}
	}
	return w, rel, nil
}

// MakeSocket creates a socket node (a bound Unix socket's name, W14-S07)
// on a file system that can hold one; elsewhere (FAT, as Linux's vfat)
// it is a permission error.
func (v *VFS) MakeSocket(name string) error {
	w, rel, err := v.writable("bind", name)
	if err != nil {
		return err
	}
	m, ok := w.(interface {
		MakeSocket(name string, mtime time.Time) error
	})
	if !ok {
		return &fs.PathError{Op: "bind", Path: name, Err: fs.ErrPermission}
	}
	return wrap("bind", name, m.MakeSocket(rel, v.now()))
}

// OpenBlocks opens a regular file to be written in place (W33-S03), on a
// file system that can (ext2: fsattr.BlockOpener); errors.ErrUnsupported
// elsewhere, where files are written whole.
func (v *VFS) OpenBlocks(name string) (fsattr.BlockFile, error) {
	w, rel, err := v.writable("open", name)
	if err != nil {
		return nil, err
	}
	bo, ok := w.(fsattr.BlockOpener)
	if !ok {
		return nil, errors.ErrUnsupported
	}
	return bo.OpenBlocks(rel)
}

// WriteFile creates or replaces a file.
func (v *VFS) WriteFile(name string, data []byte) error {
	w, rel, err := v.writable("write", name)
	if err != nil {
		return err
	}
	return wrap("write", name, w.WriteFile(rel, data, 0o644, v.now()))
}

func (v *VFS) Mkdir(name string) error {
	w, rel, err := v.writable("mkdir", name)
	if err != nil {
		return err
	}
	return wrap("mkdir", name, w.Mkdir(rel, 0o755, v.now()))
}

// Remove deletes a file or an empty directory; a mount point is busy.
func (v *VFS) Remove(name string) error {
	for _, m := range v.children(path.Dir(name)) {
		if m.point == name {
			return &fs.PathError{Op: "remove", Path: name, Err: syscall.EBUSY}
		}
	}
	w, rel, err := v.writable("remove", name)
	if err != nil {
		return err
	}
	return wrap("remove", name, w.Remove(rel))
}

// Renamer is a writable file system that can rename (memfs, fat).
type Renamer interface {
	Rename(oldname, newname string) error
}

// Rename moves oldname to newname inside one mount (EXDEV across mounts,
// as Linux); a mount point is busy.
func (v *VFS) Rename(oldname, newname string) error {
	for _, name := range []string{oldname, newname} {
		for _, m := range v.children(path.Dir(name)) {
			if m.point == name {
				return &fs.PathError{Op: "rename", Path: name, Err: syscall.EBUSY}
			}
		}
	}
	w, from, err := v.writable("rename", oldname)
	if err != nil {
		return err
	}
	w2, to, err := v.writable("rename", newname)
	if err != nil {
		return err
	}
	if w != w2 {
		return &fs.PathError{Op: "rename", Path: newname, Err: syscall.EXDEV}
	}
	r, ok := w.(Renamer)
	if !ok {
		return &fs.PathError{Op: "rename", Path: oldname, Err: fs.ErrPermission}
	}
	return wrap("rename", oldname, r.Rename(from, to))
}

// wrap reports errors with the VFS path, not the path inside the mount.
func wrap(op, name string, err error) error {
	if err == nil {
		return nil
	}
	return &fs.PathError{Op: op, Path: name, Err: unwrap(err)}
}

func (m MountInfo) String() string { return fmt.Sprintf("%-8s on %s", m.Kind, m.Point) }

// Remount puts fsys at point in place of what is mounted there (W19-S06:
// an ext2 root disk takes the initrd's place at "."); the mounts inside it
// (/tmp, /dev) stay.
func (v *VFS) Remount(point string, fsys fs.FS, kind string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i, m := range v.mounts {
		if m.point == point {
			v.mounts[i].fsys, v.mounts[i].kind, v.mounts[i].base, v.mounts[i].source = fsys, kind, ".", kind
			v.mounts[i].dev = 0
			return nil
		}
	}
	return &fs.PathError{Op: "remount", Path: point, Err: fs.ErrNotExist}
}

// SetSource names the disk behind the newest mount at point ("/dev/sda1")
// and its number, as Linux's mount table shows them (W42-S06: lsblk and
// findmnt match a mount to its disk by the number; stat's st_dev is it).
func (v *VFS) SetSource(point, source string, dev uint64) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := len(v.mounts) - 1; i >= 0; i-- {
		if v.mounts[i].point == point {
			v.mounts[i].source, v.mounts[i].dev = source, dev
			return nil
		}
	}
	return &fs.PathError{Op: "mount", Path: point, Err: fs.ErrNotExist}
}
