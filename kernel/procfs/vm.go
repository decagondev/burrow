package procfs

// vm.go - /proc/sys/vm/drop_caches (W33-S01): writing 1, 2 or 3 empties
// the page cache, as on Linux, so a bench can time a start from the disk
// again. Since W44-S03 mmap_min_addr too, read-only: Linux's 65536, the
// lowest address an mmap hint is taken at (proc/mmaphint.go). Since
// W53-S01 overcommit_memory, read-only 0 (heuristic), which GIMP's GEGL
// reads. drop_caches is the only file here that takes a write; every other write,
// mkdir or remove is EPERM. Docs: docs/04-plan/waves/WAVE-33-file-cache.md.

import (
	"io/fs"
	"strings"
	"time"

	"burrow/kernel/fsattr"
)

// CacheDropper is a Source that can empty the page cache.
type CacheDropper interface{ DropCaches() }

const (
	inoVM          = inoSys + 50 // sys/vm/
	inoDropCaches  = inoVM + 1
	inoMmapMinAddr = inoVM + 2
	inoOvercommit  = inoVM + 3
	dropCachesMode = 0o644
	dropCachesPath = "sys/vm/drop_caches"
)

// vmNode is sys/vm/ or its file.
func (f *FS) vmNode(rest []string) (node, error) {
	switch {
	case len(rest) == 0:
		return f.dir("vm", fsattr.Attr{Ino: inoVM}, func() []string { return []string{"drop_caches", "mmap_min_addr", "overcommit_memory"} }), nil
	case len(rest) == 1 && rest[0] == "drop_caches":
		return f.file("drop_caches", dropCachesMode, fsattr.Attr{Ino: inoDropCaches}, func() []byte { return []byte("0\n") }), nil
	case len(rest) == 1 && rest[0] == "mmap_min_addr":
		return f.file("mmap_min_addr", dropCachesMode, fsattr.Attr{Ino: inoMmapMinAddr}, func() []byte { return []byte("65536\n") }), nil
	case len(rest) == 1 && rest[0] == "overcommit_memory":
		return f.file("overcommit_memory", dropCachesMode, fsattr.Attr{Ino: inoOvercommit}, func() []byte { return []byte("0\n") }), nil
	}
	return node{}, fs.ErrNotExist
}

// WriteFile takes "1", "2" or "3" for sys/vm/drop_caches (the VFS writes a
// file whole) and, since W41-S08, sys/user/max_user_namespaces (user.go);
// nothing else in /proc is written through it.
func (f *FS) WriteFile(name string, data []byte, _ fs.FileMode, _ time.Time) error {
	if name == maxUserNSPath {
		return f.writeMaxUserNS(data)
	}
	if name == corePatternPath { // W44-S05 (core.go)
		return f.writeCorePattern(data)
	}
	if name != dropCachesPath {
		return &fs.PathError{Op: "write", Path: name, Err: fs.ErrPermission}
	}
	switch strings.TrimSpace(string(data)) {
	case "", "0": // the open's truncation: nothing asked yet
		return nil
	case "1", "2", "3":
		if d, ok := f.src.(CacheDropper); ok {
			d.DropCaches()
		}
		return nil
	}
	return &fs.PathError{Op: "write", Path: name, Err: fs.ErrInvalid}
}

// Mkdir: /proc has no room for directories of its callers.
func (f *FS) Mkdir(name string, _ fs.FileMode, _ time.Time) error {
	return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrPermission}
}

// Remove: nothing in /proc is removed.
func (f *FS) Remove(name string) error {
	return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrPermission}
}
