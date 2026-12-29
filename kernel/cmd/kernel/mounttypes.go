//go:build burrow

package main

// mounttypes.go - the kinds of file system mount(2) may make (W39-S01):
// tmpfs (a memfs; mode= sets its root's mode, 1777 by default as Linux's;
// size= is accepted and not enforced), proc (procfs over the processes
// again), sysfs (the boot's /sys tree again) and ext2, vfat or exfat on a data
// volume the boot left unmounted, named as /dev/<name> (vdb, sdb1, ...),
// and overlay (W41-S03, overlaymount.go).
// Never opens a volume twice: one the boot or an earlier mount(2) holds is
// EBUSY, since two instances of a file system on one disk would each overwrite
// the other's metadata. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/proc"
	"burrow/kernel/procfs"
)

// heldVolumes are the volumes a file system is open on (mountDisk and mount(2)).
var heldVolumes = struct {
	sync.Mutex
	names map[string]bool
}{names: map[string]bool{}}

// holdVolume marks name open; false when it already was.
func holdVolume(name string) bool {
	heldVolumes.Lock()
	defer heldVolumes.Unlock()
	if heldVolumes.names[name] {
		return false
	}
	heldVolumes.names[name] = true
	return true
}

func (k *kernel) addFSTypes(st procfs.Static, sys fs.FS) {
	k.procs.AddFSType("tmpfs", func(_, data string, by *proc.Process) (fs.FS, error) {
		m := memfs.New()
		if err := m.Chmod(".", tmpfsMode(data)); err != nil {
			return nil, err
		}
		uid, gid, err := tmpfsOwner(data, by)
		if err != nil {
			return nil, err
		}
		return m, m.Chown(".", uid, gid)
	})
	k.procs.AddFSType("proc", func(_, _ string, by *proc.Process) (fs.FS, error) { // W39-S03: by's pid namespace
		return procfs.New(by.ProcSource(), st), nil
	})
	if sys != nil {
		k.procs.AddFSType("sysfs", func(string, string, *proc.Process) (fs.FS, error) { return sys, nil })
	}
	k.procs.AddFSType("cgroup2", func(_, _ string, by *proc.Process) (fs.FS, error) { // W39-S04: from by's cgroup namespace
		return by.CgroupFS(), nil
	})
	for _, kind := range []string{"ext2", "vfat", "exfat"} {
		k.procs.AddFSType(kind, k.volumeMaker(kind))
	}
	k.procs.AddFSType("overlay", makeOverlay) // W41-S03 (overlaymount.go)
	// W41-S05: a container's /dev/pts and /dev/mqueue. Burrow's terminals
	// are one table found by path (proc/ptycalls.go), so a devpts mount is
	// an empty directory where /dev/pts/N and pts/ptmx open as in devfs;
	// there are no POSIX message queues, so mqueue is an empty one too.
	for kind, mode := range map[string]fs.FileMode{"devpts": 0o755, "mqueue": fs.ModeSticky | 0o777} {
		k.procs.AddFSType(kind, func(_, _ string, by *proc.Process) (fs.FS, error) {
			m := memfs.New()
			if err := m.Chmod(".", mode); err != nil {
				return nil, err
			}
			uid, gid := by.MountOwner() // W41-S09: the mounter's, as tmpfs's
			return m, m.Chown(".", uid, gid)
		})
	}
}

// tmpfsOwner is the root's owner (W41-S09): the mounter's fs ids, as
// Linux's, or tmpfs's uid= and gid= options named in the mounter's user
// namespace (EINVAL for an id with no name there).
func tmpfsOwner(data string, by *proc.Process) (uid, gid uint32, err error) {
	uid, gid = by.MountOwner()
	for _, opt := range strings.Split(data, ",") {
		k, v, found := strings.Cut(opt, "=")
		if !found || (k != "uid" && k != "gid") {
			continue
		}
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil {
			return 0, 0, syscall.EINVAL
		}
		id, ok := by.KernelID(uint32(n), k == "gid")
		if !ok {
			return 0, 0, syscall.EINVAL
		}
		if k == "uid" {
			uid = id
		} else {
			gid = id
		}
	}
	return uid, gid, nil
}

// tmpfsMode is the root's mode from mount's options ("mode=755,size=64m").
func tmpfsMode(data string) fs.FileMode {
	mode := fs.ModeSticky | 0o777
	for _, opt := range strings.Split(data, ",") {
		if v, isMode := strings.CutPrefix(opt, "mode="); isMode {
			if n, err := strconv.ParseUint(v, 8, 32); err == nil {
				mode = fs.FileMode(n & 0o777)
				if n&0o1000 != 0 {
					mode |= fs.ModeSticky
				}
			}
		}
	}
	return mode
}

// mountName is the kind mount(2) calls the volume's: Linux's.
func (v volume) mountName() string {
	if v.kind == "fat32" {
		return "vfat"
	}
	return v.kind
}

// volumeMaker opens a data volume named by source as kind.
func (k *kernel) volumeMaker(kind string) proc.FSMaker {
	return func(source, _ string, _ *proc.Process) (fs.FS, error) {
		name, _ := strings.CutPrefix(source, "/dev/")
		for _, v := range dataVolumes(k.log.With("block").Warnf) {
			if v.name != name {
				continue
			}
			if !holdVolume(name) {
				return nil, syscall.EBUSY
			}
			vol, err := openVolume(v.dev)
			if err == nil && vol.mountName() != kind {
				err = syscall.EINVAL // the volume holds another kind
			}
			if err != nil {
				heldVolumes.Lock()
				delete(heldVolumes.names, name)
				heldVolumes.Unlock()
				return nil, err
			}
			k.useCache(vol)
			return vol.fsys, nil
		}
		return nil, syscall.ENOTBLK
	}
}
