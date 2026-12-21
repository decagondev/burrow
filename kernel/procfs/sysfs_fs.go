package procfs

// sysfs_fs.go - /proc/sys/fs (W53-S01): pipe-max-size, read-only, the
// most a pipe's F_SETPIPE_SZ takes without CAP_SYS_RESOURCE; it must stay
// kernel/proc's pipeMaxBytes (pipe.go). rclone reads it before it sizes
// its pipes. Never takes a write.
// Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S01).

import (
	"io/fs"

	"burrow/kernel/fsattr"
)

const (
	inoSysFS       = inoSys + 90 // sys/fs/
	inoPipeMaxSize = inoSysFS + 1
	pipeMaxSize    = "1048576\n" // kernel/proc pipeMaxBytes
)

// fsNode is sys/fs/ or its file.
func (f *FS) fsNode(rest []string) (node, error) {
	switch {
	case len(rest) == 0:
		return f.dir("fs", fsattr.Attr{Ino: inoSysFS}, func() []string { return []string{"pipe-max-size"} }), nil
	case len(rest) == 1 && rest[0] == "pipe-max-size":
		return f.file("pipe-max-size", dropCachesMode, fsattr.Attr{Ino: inoPipeMaxSize}, func() []byte { return []byte(pipeMaxSize) }), nil
	}
	return node{}, fs.ErrNotExist
}
