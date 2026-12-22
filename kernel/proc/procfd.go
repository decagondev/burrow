package proc

// procfd.go - opening /proc/<pid>/fd/N (W23-S03), Linux's "magic links":
// a descriptor opened at a path reads as that path, and the walker follows
// it, so opening it reopens the file by its path (a new description, with
// the permission checks of any open); a pipe, a socket, an eventfd, the
// console has no path, so opening its link gives the caller the same
// description; a memfd's gives a new one (BUG-0266, memfdopen.go). Only a process that may trace the owner gets
// either. Pseudo-terminals are a table, not files of the tree: stat of
// /dev/pts/N and /dev/ptmx is answered here, so ttyname's check (stat of
// the link's target against fstat of the descriptor) holds.
// Docs: WAVE-23-proc-virtio.md.

import (
	"io/fs"
	"path"
	"strconv"
	"strings"
	"syscall"

	"burrow/kernel/vfs"
)

// openProcFD opens /proc/<pid>/fd/N when N has no path, also through the
// links that lead there (/dev/stdin, BUG-0086); done is false for every
// other name (the usual open follows a path's link).
func (p *Process) openProcFD(dirfd, nameVA uint64, flags int, who vfs.Caller) (res int64, done bool) {
	name, err := p.atBy(dirfd, nameVA, false, who)
	if err == nil && flags&oNofollow == 0 {
		name = p.towardProcFD(name)
	}
	if err != nil {
		return 0, false
	}
	d, e := p.pathlessFD(name)
	if d == nil && e == 0 {
		d, e = p.nsFD(name) // /proc/<pid>/ns/<kind> (W39-S02, jailcalls.go)
		if d != nil {
			d.setPath(name)
			d.flags = flags & oAccMode
			got, err := p.fds.add(d, 0, flags&oCloexec != 0)
			if err != nil {
				d.unref()
				return errno(err), true
			}
			return int64(got), true
		}
	}
	switch {
	case e != 0:
		return e, true
	case d == nil:
		return 0, false
	}
	if sf, isShm := d.f.(*shmFile); isShm && flags&oPath == 0 {
		if d, e = reopenMemfd(sf.o, flags); e != 0 {
			return e, true
		}
	} else {
		d.ref()
	}
	got, err := p.fds.add(d, 0, flags&oCloexec != 0)
	if err != nil {
		d.unref()
		return errno(err), true
	}
	return int64(got), true
}

// pathlessFD is the description /proc/<pid>/fd/N names when it has no
// path (a pipe, a socket, the console), or -EACCES when the caller may not
// trace pid; nil and 0 for any other name (a path the walker follows).
func (p *Process) pathlessFD(name string) (*file, int64) {
	parts := strings.Split(name, "/")
	if p.kindOf(name) != "proc" || len(parts) != 4 || parts[2] != "fd" {
		return nil, 0
	}
	pid, err1 := strconv.Atoi(parts[1])
	n, err2 := strconv.Atoi(parts[3])
	s := p.sys
	s.mu.Lock()
	q := s.byPID[p.procPID(name, pid)] // W39-S03: as the mount numbers it
	s.mu.Unlock()
	if err1 != nil || err2 != nil || q == nil {
		return nil, 0
	}
	d := q.fds.get(uint64(n))
	if d == nil || strings.HasPrefix(target(d), "/") && d.console == nil && !strings.HasSuffix(target(d), " (deleted)") {
		return nil, 0
	}
	if !s.MayTrace(p.caller(), q.PID) { // BUG-0266: pid is the mount's number
		return nil, -int64(syscall.EACCES)
	}
	return d, 0
}

// towardProcFD follows name's final links while they lead to other names
// of the tree (/dev/stdin to /proc/<pid>/fd/0), stopping at a name in
// /proc: there a descriptor without a path is a link the walker cannot
// follow ("pipe:[N]"), and openProcFD gives the same description instead.
func (p *Process) towardProcFD(name string) string {
	cl, isCL := p.files().(interface {
		ReadLinkAs(string, vfs.Caller) (string, error)
	})
	if !isCL {
		return name
	}
	c := p.Cred()
	for hops := 0; hops < 8 && p.kindOf(name) != "proc"; hops++ {
		if info, err := p.statPath(name, false); err != nil || !isLink(info) {
			return name
		}
		target, err := cl.ReadLinkAs(name, p.caller())
		if err != nil {
			return name
		}
		if !strings.HasPrefix(target, "/") {
			target = "/" + path.Join(path.Dir(name), target)
		}
		next, err := p.lookupAs(&c, target, false)
		if err != nil {
			return name
		}
		name = next
	}
	return name
}

// ptyInfo describes /dev/ptmx and an open pair's /dev/pts/N.
func (s *System) ptyInfo(name string) (fs.FileInfo, error) {
	if name == "dev/ptmx" || name == ptsPrefix+"ptmx" { // W41-S05: a container's pts/ptmx too
		return ptmxInfo{}, nil
	}
	n, err := strconv.Atoi(strings.TrimPrefix(name, ptsPrefix))
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil || s.ptys[n] == nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return s.ptsInfoLocked(n), nil
}
