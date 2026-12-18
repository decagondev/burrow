package devfs

// dirs.go - empty directories in /dev (W52-S03): /dev/shm, which POSIX
// shared memory's names live under (kernel/proc/shm.go answers for them by
// path) and which podman stats and binds into a container that shares the
// host's IPC namespace. Every other directory exists because a device lives
// below it. Never holds files: a directory made here only lists what is
// registered below it. Docs: WAVE-52-alpine-containers.md (S03, PIT-218).

import (
	"io/fs"
	"strings"
)

// AddDir makes an empty directory with mode perm (fs.ModeSticky kept).
func (f *FS) AddDir(name string, perm fs.FileMode) error {
	if !fs.ValidPath(name) || name == "." {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrInvalid}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, dup := f.devs[name]; dup || f.isDir(name) {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrExist}
	}
	f.dirs[name] = fs.ModeDir | perm&(fs.ModePerm|fs.ModeSticky)
	return nil
}

// hasDir: name is a directory made by AddDir or above one. Caller holds mu.
func (f *FS) hasDir(name string) bool {
	for d := range f.dirs {
		if d == name || strings.HasPrefix(d, name+"/") {
			return true
		}
	}
	return false
}

// dirMode is a directory's mode: its own, or 0755. Caller holds mu.
func (f *FS) dirMode(name string) fs.FileMode {
	if m, ok := f.dirs[name]; ok {
		return m
	}
	return fs.ModeDir | 0o755
}

// listDirs adds the made directories directly below prefix to seen.
// Caller holds mu.
func (f *FS) listDirs(prefix string, seen map[string]fs.DirEntry) {
	for d := range f.dirs {
		rest, ok := strings.CutPrefix(d, prefix)
		if !ok {
			continue
		}
		child, _, _ := strings.Cut(rest, "/")
		if _, have := seen[child]; !have {
			seen[child] = fs.FileInfoToDirEntry(info{child, f.dirMode(prefix + child)})
		}
	}
}
