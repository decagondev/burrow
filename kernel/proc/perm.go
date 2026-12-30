package proc

// perm.go - permission checks (W19-S04), as Linux makes them: a file's
// owner class is chosen once (owner, else group, else others) and only its
// bits count; every directory on a path needs search (execute) permission;
// creating or removing a name needs write and search on its directory, and
// in a sticky directory removing one needs owning the file or the
// directory. Where the bits refuse, CAP_DAC_OVERRIDE passes every check
// except running a file with no execute bit at all, CAP_DAC_READ_SEARCH
// reading and searching, and CAP_FOWNER what owning a file allows (W38-S01;
// root held them all before). The checks use the fs ids; access(2) uses
// the real ones. A file system that keeps no owners (FAT, devfs) has root own every
// file. Never changes anything. Docs: docs/04-plan/waves/WAVE-19-unix.md.

import (
	"io/fs"
	"path"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/landlock"
	"burrow/kernel/vfs"
)

const (
	mayExec  = 1
	mayWrite = 2
	mayRead  = 4
)

func (c *Cred) inGroup(gid uint32) bool {
	if gid == c.GID[idFS] {
		return true
	}
	for _, g := range c.Groups {
		if g == gid {
			return true
		}
	}
	return false
}

// isOwner says whether c's fs uid owns the file.
func (c *Cred) isOwner(info fs.FileInfo) bool {
	a, _ := vfs.AttrOf(info)
	return c.UID[idFS] == a.UID
}

// owns says whether c owns the file or holds CAP_FOWNER (chmod, utimes,
// sticky directories); since W41-S08 in its user namespace, over a file
// whose owner and group have names there (capableOn, userns.go).
func (c *Cred) owns(info fs.FileInfo) bool { return c.isOwner(info) || c.capableOn(info, capFowner) }

// allows says whether c may do want (mayRead|mayWrite|mayExec) to the
// file: its class's bits, else generic_permission's capabilities.
func (c *Cred) allows(info fs.FileInfo, want uint32) bool {
	perm := uint32(info.Mode().Perm())
	a, _ := vfs.AttrOf(info)
	bits := perm // others
	switch {
	case c.UID[idFS] == a.UID:
		bits = perm >> 6
	case c.inGroup(a.GID):
		bits = perm >> 3
	}
	switch {
	case bits&want == want:
		return true
	case info.IsDir():
		return c.capableOn(info, capDACOverride) || want&mayWrite == 0 && c.capableOn(info, capDACReadSearch)
	case c.capableOn(info, capDACOverride) && (want&mayExec == 0 || perm&0o111 != 0):
		return true
	}
	return want&^mayRead == 0 && c.capableOn(info, capDACReadSearch)
}

// passesAll says whether c may search and read any directory (the walk's
// shortcut).
func (c *Cred) passesAll() bool { return c.capable(capDACOverride) || c.capable(capDACReadSearch) }

// search checks that c may pass through every directory above name (an
// io/fs path), the root included: ENOENT, ENOTDIR or EACCES on the first
// that fails, in path order. Only for trees without the walker (lookup.go).
func (p *Process) search(c *Cred, name string) error {
	if name == "." || c.passesAll() {
		return nil
	}
	dir := "."
	parts := strings.Split(name, "/")
	for i := 0; i < len(parts); i++ {
		info, err := fs.Stat(p.files(), dir)
		switch {
		case err != nil:
			return err
		case !info.IsDir():
			return syscall.ENOTDIR
		case !c.allows(info, mayExec):
			return syscall.EACCES
		}
		if i == len(parts)-1 {
			break
		}
		dir = path.Join(dir, parts[i])
	}
	return nil
}

// permit checks want on name itself: name comes from the walk, which
// checked search permission on the way (lookup.go).
func (p *Process) permit(c *Cred, name string, want uint32) error {
	info, err := fs.Stat(p.files(), name)
	if err != nil {
		return err
	}
	if !c.allows(info, want) {
		return syscall.EACCES
	}
	return nil
}

// mayCreate checks that c may add (or take away) a name in name's directory.
func (p *Process) mayCreate(c *Cred, name string) error {
	return p.permit(c, path.Dir(name), mayWrite|mayExec)
}

// mayMake is mayCreate for a new file of mode m, with Landlock's MAKE_*
// right on the directory (W38-S03), unveil's on the name.
func (p *Process) mayMake(c *Cred, name string, m fs.FileMode) error {
	if err := p.mayCreate(c, name); err != nil {
		return err
	}
	if !p.llAllowName(c, name, llMake(m)) {
		return syscall.EACCES
	}
	return nil
}

// mayRemove is mayCreate plus the sticky bit's rule, for victim (name's
// file), and Landlock's REMOVE_* right on the directory.
func (p *Process) mayRemove(c *Cred, name string, victim fs.FileInfo) error {
	if err := p.mayCreate(c, name); err != nil {
		return err
	}
	rm := uint64(landlock.RemoveFile)
	if victim.IsDir() {
		rm = landlock.RemoveDir
	}
	if !p.llAllowName(c, name, rm) {
		return syscall.EACCES
	}
	dir, err := fs.Stat(p.files(), path.Dir(name))
	if err != nil {
		return err
	}
	if dir.Mode()&fs.ModeSticky != 0 && !c.owns(victim) && !c.owns(dir) {
		return syscall.EPERM
	}
	return nil
}

// newAttrs is what c creates name with: c's fs ids, mode less the umask,
// and the directory's group (and, for a directory, its set-group-id bit)
// when the directory is set-group-id.
func (p *Process) newAttrs(c *Cred, name string, mode fs.FileMode, isDir bool) vfs.NewFile {
	p.mu.Lock()
	umask := fs.FileMode(p.umask)
	p.mu.Unlock()
	n := vfs.NewFile{UID: c.UID[idFS], GID: c.GID[idFS], Mode: mode &^ umask, Mtime: time.Now()}
	if dir, err := fs.Stat(p.files(), path.Dir(name)); err == nil && dir.Mode()&fs.ModeSetgid != 0 {
		a, _ := vfs.AttrOf(dir)
		n.GID = a.GID
		if isDir {
			n.Mode |= fs.ModeSetgid
		}
	}
	return n
}

// unixToMode is the permission, set-id and sticky bits of a mode_t.
func unixToMode(bits uint32) fs.FileMode {
	m := fs.FileMode(bits & 0o777)
	if bits&syscall.S_ISUID != 0 {
		m |= fs.ModeSetuid
	}
	if bits&syscall.S_ISGID != 0 {
		m |= fs.ModeSetgid
	}
	if bits&syscall.S_ISVTX != 0 {
		m |= fs.ModeSticky
	}
	return m
}

// accessWant is what open's flags ask of a file.
func accessWant(flags int) uint32 {
	want := uint32(0)
	switch flags & oAccMode {
	case oRDONLY:
		want = mayRead
	case oWRONLY:
		want = mayWrite
	default:
		want = mayRead | mayWrite
	}
	if flags&oTrunc != 0 {
		want |= mayWrite
	}
	return want
}
