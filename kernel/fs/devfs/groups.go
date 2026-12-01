package devfs

// groups.go - the group that owns a device file (W40-S10). Linux gives the
// framebuffer to group video and the event devices, joysticks and uinput
// to group input, so a user in those groups runs SDL on the console and a
// game pad without root; Burrow's devices are root's, and Group names the
// group a device registered under a name or a directory gets. A rule set
// before a device registers applies to it, and to devices that come and go
// at run time (a pad plugged in). The owner stays root; never changes a
// device's permission bits. Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md.

import (
	"io/fs"
	"strings"

	"burrow/kernel/fsattr"
)

type groupRule struct {
	name string // a device's name, or a directory ending in "/"
	gid  uint32
}

// Group makes gid the group of the device called name, or of every device
// below it when name ends in "/" ("input/"), registered from now on.
func (f *FS) Group(name string, gid uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.groups = append(f.groups, groupRule{name, gid})
}

// groupOf is the group of a device called name. Caller holds mu.
func (f *FS) groupOf(name string) uint32 {
	for _, r := range f.groups {
		if r.name == name || (strings.HasSuffix(r.name, "/") && strings.HasPrefix(name, r.name)) {
			return r.gid
		}
	}
	return 0
}

// groupInfo describes a device of a group other than root's: its Attr has
// that group, one name and no inode number (stat hashes the path).
type groupInfo struct {
	info
	gid uint32
}

func (g groupInfo) Sys() any { return fsattr.Attr{GID: g.gid, Nlink: 1} }

// withGroup is i, owned by gid when gid is not root's.
func withGroup(i info, gid uint32) fs.FileInfo {
	if gid == 0 {
		return i
	}
	return groupInfo{i, gid}
}
