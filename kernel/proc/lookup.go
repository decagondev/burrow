package proc

// lookup.go - paths from user space (W19-S05): every one is joined to its
// starting directory as text (the cwd, or a directory descriptor's path)
// and handed to the VFS's walker (vfs.Resolve), which follows symbolic
// links, takes ".." from where a link led, and calls back for every
// directory on the way, where search permission is checked with the
// caller's credentials. What comes back is a link-free path every other
// call uses as it is. A tree without the walker (tests over a plain
// fs.FS) falls back to cleaning the text, as before W19. Never lets a path
// past a directory the caller may not search. Docs: WAVE-19-unix.md.

import (
	"errors"
	"io/fs"
	"strings"
	"syscall"

	"burrow/kernel/vfs"
)

const oNofollow = 0o400000

// resolver is the VFS's walker; links that depend on the caller (/proc/self,
// W23-S01) read as the walking process's.
type resolver interface {
	ResolveAs(raw string, follow bool, c vfs.Caller, visit func(dir string, info fs.FileInfo) error) (string, error)
	ResolveFrom(start, raw string, follow bool, c vfs.Caller, visit func(dir string, info fs.FileInfo) error) (string, error)
}

// caller is p as the VFS knows it.
func (p *Process) caller() vfs.Caller {
	return vfs.Caller{PID: p.PID, TID: p.PID, Root: vfs.Clean(p.root())} // W39-S01: chroot
}

// caller is the walker's caller for t (W41-S07: /proc/thread-self is t's).
func (t *Thread) caller() vfs.Caller {
	c := t.p.caller()
	c.TID = t.TID
	return c
}

// rawPath is name as the walker takes it: from the root for an absolute
// name, else after the cwd (AT_FDCWD) or the directory open at dirfd.
func (p *Process) rawPath(dirfd uint64, name string) (string, error) {
	_, raw, err := p.rawStart(dirfd, name)
	return raw, err
}

// rawStart is rawPath and the directory a relative name starts in ("" for
// an absolute one), whose ancestors the walk does not search (W46-S04).
func (p *Process) rawStart(dirfd uint64, name string) (string, string, error) {
	switch {
	case name == "":
		return "", "", syscall.ENOENT
	case strings.HasPrefix(name, "/"):
		return "", p.fromRoot(name), nil // W39-S01: from the process's root
	case int32(dirfd) == atFDCWD:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.cwd, p.cwd + "/" + name, nil
	}
	d := p.fds.get(dirfd)
	if d == nil || d.f == nil || d.getPath() == "" {
		return "", "", syscall.EBADF
	}
	return d.getPath(), d.getPath() + "/" + name, nil
}

// lookupAs resolves raw as c may (search permission on every directory),
// following a final link when follow is set.
func (p *Process) lookupAs(c *Cred, raw string, follow bool) (string, error) {
	return p.lookupBy(c, raw, follow, p.caller())
}

// lookupBy is lookupAs for the caller who (W41-S07: a thread, whose
// /proc/thread-self is its own).
func (p *Process) lookupBy(c *Cred, raw string, follow bool, who vfs.Caller) (string, error) {
	return p.lookupFrom(c, "", raw, follow, who)
}

// lookupFrom is lookupBy for a raw path that starts in the directory start
// (rawStart's): only start and what lies below it are searched.
func (p *Process) lookupFrom(c *Cred, start, raw string, follow bool, who vfs.Caller) (string, error) {
	if seen, in := seenFrom(p.root(), "/"+cleanPath(raw)); in { // W39-S01: as the root sees it
		if name := cleanPath(seen); isShmPath(name) || isPTYPath(name) {
			return name, nil // /dev/shm and /dev/pts are tables, not directories of the tree
		}
	}
	r, ok := p.files().(resolver)
	if !ok {
		name := cleanPath(raw)
		return name, p.search(c, name)
	}
	return r.ResolveFrom(start, raw, follow, who, func(_ string, info fs.FileInfo) error {
		if !c.allows(info, mayExec) {
			return syscall.EACCES
		}
		return nil
	})
}

// atFollow resolves the name at nameVA for an *at call.
func (p *Process) atFollow(dirfd, nameVA uint64, follow bool) (string, error) {
	return p.atBy(dirfd, nameVA, follow, p.caller())
}

// atBy is atFollow for the caller who (W41-S07).
func (p *Process) atBy(dirfd, nameVA uint64, follow bool, who vfs.Caller) (string, error) {
	name, err := p.mem.CString(nameVA, 4096)
	if err != nil {
		return "", err
	}
	if longPart(name) {
		return "", syscall.ENAMETOOLONG // BUG-0204: before permission, as Linux's lookup
	}
	start, raw, err := p.rawStart(dirfd, name)
	if err != nil {
		return "", err
	}
	c := p.Cred()
	return p.lookupFrom(&c, start, raw, follow, who)
}

// at resolves a name, following a final link (open, stat, chdir, ...).
func (p *Process) at(dirfd, nameVA uint64) (string, error) { return p.atFollow(dirfd, nameVA, true) }

// atNoFollow resolves a name whose last part is the name itself (unlink,
// rename, mkdir, lstat, readlink, symlink, ...).
func (p *Process) atNoFollow(dirfd, nameVA uint64) (string, error) {
	return p.atFollow(dirfd, nameVA, false)
}

// resolvePath resolves a name the kernel holds already (execve's program,
// a script's interpreter, a socket's path), from the cwd.
func (p *Process) resolvePath(name string, follow bool) (string, error) {
	start, raw, err := p.rawStart(atFDCWDArg, name)
	if err != nil {
		return "", err
	}
	c := p.Cred()
	return p.lookupFrom(&c, start, raw, follow, p.caller())
}

// statPath describes name, a final link itself unless follow is set.
func (p *Process) statPath(name string, follow bool) (fs.FileInfo, error) {
	if isPTYPath(name) { // a table, not the tree (procfd.go, W23-S03)
		if rl, ok := p.files().(fs.ReadLinkFS); ok && !follow { // W41-S05: a container's /dev/ptmx is a link
			if li, err := rl.Lstat(name); err == nil && li.Mode()&fs.ModeSymlink != 0 {
				return li, nil
			}
		}
		return p.sys.ptyInfo(name)
	}
	if isShmPath(name) { // so is /dev/shm (shmnames.go)
		if o, err := p.shmNamed(name); err == nil {
			return o.info(), nil
		}
	}
	var info fs.FileInfo
	var err error
	if rl, ok := p.files().(fs.ReadLinkFS); ok && !follow {
		info, err = rl.Lstat(name)
	} else {
		info, err = fs.Stat(p.files(), name)
	}
	if err != nil {
		return nil, err
	}
	return p.sys.written.statSize(name, info), nil // the size an open writer's contents have (BUG-0047)
}

// longPart says whether a part of name is longer than NAME_MAX, which
// Linux's lookup refuses with ENAMETOOLONG (BUG-0204: mkdir of one in a
// directory the caller may not write was EACCES).
func longPart(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if len(part) > nameMax {
			return true
		}
	}
	return false
}

func isLink(info fs.FileInfo) bool { return info != nil && info.Mode()&fs.ModeSymlink != 0 }

func notExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }
