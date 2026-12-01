package devfs

// links.go - symbolic links in /dev (BUG-0086): /dev/stdin, stdout, stderr
// and fd, which point into /proc/self/fd on Linux; programs open them by
// name (Node's fs.readFileSync('/dev/stdin'), shells' redirections, test
// suites). The kernel registers them at boot (cmd/kernel/initrd.go); the
// VFS walker sees them through ReadLink and Lstat (fs.ReadLinkFS) and
// follows them, so devfs itself never opens one. Docs: BUGS_AND_MITIGATIONS.md.

import (
	"io/fs"
	"path"
)

// Link adds the symbolic link name pointing at target.
func (f *FS) Link(name, target string) error {
	if !fs.ValidPath(name) || name == "." || target == "" {
		return &fs.PathError{Op: "link", Path: name, Err: fs.ErrInvalid}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, dup := f.devs[name]; dup || f.isDir(name) {
		return &fs.PathError{Op: "link", Path: name, Err: fs.ErrExist}
	}
	f.devs[name] = entry{mode: fs.ModeSymlink | 0o777, target: target}
	return nil
}

// ReadLink is the target of the link name (fs.ReadLinkFS).
func (f *FS) ReadLink(name string) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	e, ok := f.devs[name]
	switch {
	case !ok && !f.isDir(name):
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrNotExist}
	case e.target == "":
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrInvalid}
	}
	return e.target, nil
}

// Lstat is Stat: devfs describes a link itself, never what it points at.
func (f *FS) Lstat(name string) (fs.FileInfo, error) { return f.Stat(name) }

// linkInfo is a link's description, its size its target's length as Linux.
type linkInfo struct {
	info
	target string
}

func (l linkInfo) Size() int64 { return int64(len(l.target)) }

func (e entry) describe(name string) fs.FileInfo {
	if e.target != "" {
		return linkInfo{info{path.Base(name), e.mode}, e.target}
	}
	return withAttr(info{path.Base(name), e.mode}, e.gid, e.rdev)
}
