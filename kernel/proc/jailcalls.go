package proc

// jailcalls.go - the calls that make, join and show jails' parts
// (W39-S02): unshare(2) (new parts for the caller; CLONE_FS, CLONE_FILES,
// CLONE_SYSVSEM and the thread flags change nothing here, as for a
// process whose threads share them), setns(2) on a /proc/<pid>/ns
// descriptor (nstype 0 or its kind) or on a pidfd (every kind nstype
// names; joining a mount namespace moves the root and cwd to its "/"),
// pivot_root(2), and the descriptor /proc/<pid>/ns/<kind> opens (fstat's
// inode is the part's number; NS_GET_NSTYPE). Never lets a process without
// CAP_SYS_ADMIN make or join a part: since W41-S08 in its own user
// namespace to make one, and in the part's owner too to join it; a user
// namespace is made by anyone and joined with CAP_SYS_ADMIN in it, by a
// process of one thread (userns.go). Docs: docs/04-plan/waves/WAVE-39-jails.md,
// WAVE-41-oci-podman.md (S08).

import (
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/vfs"
)

const (
	nsGetNstype  = 0xb703 // NS_GET_NSTYPE
	unshareNoops = cloneFS | cloneFiles | cloneSysvsem | cloneThread | cloneSighand | cloneVM
)

func sysUnshareFn(t *Thread, a [6]uint64) (int64, bool) {
	p, flags := t.p, a[0]
	c := p.Cred()
	switch {
	case flags&^uint64(cloneNewAll|unshareNoops) != 0:
		return ok(-int64(syscall.EINVAL))
	case flags&cloneNewAll == 0:
		return ok(0)
	}
	if flags&cloneNewUser != 0 { // W41-S08: first, so it owns the other new parts
		if p.threadCount() > 1 {
			return ok(-int64(syscall.EINVAL)) // as Linux: a process of one thread
		}
		ns, err := newUserNS(&c, p.root() != "/")
		if err != nil {
			return ok(errno(err))
		}
		c.enterUserNS(ns)
	}
	if e := mayNamespace(&c, flags); e != 0 {
		return ok(e)
	}
	owner := c.User
	if t.ownNet(flags) { // W41-S07 (threadnet.go)
		ns, err := p.sys.newNetNS()
		if err != nil {
			return ok(errno(err))
		}
		ns.owner = owner
		t.setNet(ns)
		return ok(0)
	}
	if flags&cloneNewAll&^cloneNewUser == 0 {
		p.setUser(&c)
		return ok(0)
	}
	if flags&cloneNewNet != 0 { // the process's new namespace is the thread's too
		t.setNet(nil)
	}
	j, err := p.newJail(flags, owner)
	if err != nil {
		return ok(errno(err))
	}
	if flags&cloneNewUser != 0 {
		p.setUser(&c)
	}
	old := p.netNS()
	p.jailPtr.Store(j)
	p.moveNet(old)
	return ok(0)
}

// setUser gives p c's user namespace and the capabilities that came with
// it (W41-S08).
func (p *Process) setUser(c *Cred) {
	p.mu.Lock()
	p.cred.User, p.cred.Caps, p.cred.Secure = c.User, c.Caps, c.Secure
	p.mu.Unlock()
}

// threadCount is how many threads p has.
func (p *Process) threadCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.threads)
}

// nsFile is what /proc/<pid>/ns/<kind> opens: a part of that process's jail.
type nsFile struct {
	jail *Jail
	kind string
	flag uint64
	id   uint64
	pid  *pidNS  // a pid or pid_for_children link's space (W39-S03)
	net  *netNS  // a net link's namespace (W39-S06)
	user *userNS // a user link's namespace (W41-S08)
	held bool    // net counted for this open file (BUG-0327: the namespace went with its last process)
}

// hold counts an open file of a network namespace in it until Close.
func (f *nsFile) hold() *nsFile {
	if f.net != nil {
		f.net.enter()
		f.held = true
	}
	return f
}

func (f *nsFile) Read([]byte) (int, error) { return 0, syscall.EINVAL }
func (f *nsFile) Close() error {
	if f.held {
		f.held = false
		f.net.leave()
	}
	return nil
}

func (f *nsFile) Stat() (fs.FileInfo, error) {
	return nsInfo{f.kind, f.id}, nil
}

// Ioctl answers NS_GET_NSTYPE.
func (f *nsFile) Ioctl(req, _ uint64, _, _ func(uint64, []byte) error) (int64, error) {
	if req == nsGetNstype {
		return int64(f.flag), nil
	}
	return -int64(syscall.ENOTTY), nil
}

type nsInfo struct {
	kind string
	id   uint64
}

func (i nsInfo) Name() string       { return i.kind }
func (i nsInfo) Size() int64        { return 0 }
func (i nsInfo) Mode() fs.FileMode  { return 0o444 }
func (i nsInfo) ModTime() time.Time { return time.Time{} }
func (i nsInfo) IsDir() bool        { return false }
func (i nsInfo) Sys() any           { return fsattr.Attr{Ino: i.id, Nlink: 1} }

// nsLink is a part's link text, as Linux's: "uts:[4026531838]".
func nsLink(kind string, id uint64) string { return kind + ":[" + strconv.FormatUint(id, 10) + "]" }

// nsFD is the description /proc/<pid>/ns/<kind> (a link-free io/fs path)
// opens, nil for any other name; -EACCES when the caller may not trace pid.
func (p *Process) nsFD(name string) (*file, int64) {
	if d := p.boundNS(name); d != nil { // W41-S07: a namespace bound onto a path
		return d, 0
	}
	parts := strings.Split(name, "/")
	tid := 0
	if len(parts) == 6 && parts[2] == "task" { // W41-S07: a thread's are its process's, but its own network
		tid, _ = strconv.Atoi(parts[3])
		parts = []string{parts[0], parts[1], parts[4], parts[5]}
	}
	if len(parts) != 4 || parts[2] != "ns" || p.kindOf(name) != "proc" {
		return nil, 0
	}
	pid, err := strconv.Atoi(parts[1])
	s := p.sys
	s.mu.Lock()
	q := s.byPID[p.procPID(name, pid)] // W39-S03: as the mount numbers it
	s.mu.Unlock()
	if err != nil || q == nil {
		return nil, 0
	}
	for _, k := range nsKinds {
		if k.name != parts[3] {
			continue
		}
		if q != p && !s.MayTrace(p.caller(), q.PID) { // BUG-0266
			return nil, -int64(syscall.EACCES)
		}
		j := q.jail()
		who := q.PID // W41-S07: /proc/<pid>/ns is the leader thread's, as Linux's
		if tid != 0 {
			who = p.procPID(name, tid)
		}
		if t := q.threadOf(who); t != nil {
			j = t.threadJail(j)
		}
		nf := &nsFile{jail: j, kind: k.name, flag: k.flag, id: j.part(k.name, q)}
		switch k.name {
		case "pid":
			nf.pid = q.pidSpace()
		case "pid_for_children":
			nf.pid = j.kids(q)
		case "net":
			nf.net = q.netNS()
			if j.net != nil {
				nf.net, nf.id = j.net, j.net.id
			}
		case "user": // W41-S08
			qc := q.Cred()
			nf.user = qc.userNS()
		}
		d := newFile(nf.hold(), nil)
		return d, 0
	}
	return nil, 0
}

func sysSetnsFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	d := p.fds.get(a[0])
	nstype := a[1]
	if d == nil {
		return ok(-int64(syscall.EBADF))
	}
	c := p.Cred()
	var from *Jail
	var flags uint64
	var user *userNS // W41-S08
	switch f := d.f.(type) {
	case *nsFile:
		if nstype != 0 && nstype != f.flag {
			return ok(-int64(syscall.EINVAL))
		}
		from, flags, user = f.jail, f.flag, f.user
		if f.pid != nil { // W39-S03: the children's namespace, one at or below the caller's
			from = &Jail{pid: f.pid}
		}
	case *pidfd:
		if nstype == 0 || nstype&^uint64(cloneNewAll) != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		select {
		case <-f.done: // it ended: Linux has no namespaces for it any more (BUG-0327)
			return ok(-int64(syscall.ESRCH))
		default:
		}
		from, flags = f.target.jail(), nstype
		tc := f.target.Cred()
		user = tc.userNS()
		if nstype&cloneNewPID != 0 {
			fj := *from
			fj.pid = f.target.pidSpace()
			from = &fj
		}
	default:
		return ok(-int64(syscall.EINVAL))
	}
	if flags&cloneNewAll&^(cloneNewServed|cloneNewUser) != 0 {
		return ok(-int64(syscall.EINVAL)) // the time namespace
	}
	if flags&cloneNewUser != 0 { // W41-S08: Linux's userns_install, before the others
		switch {
		case user == c.userNS(), p.threadCount() > 1:
			return ok(-int64(syscall.EINVAL))
		case !c.nsCapable(user, capSysAdmin):
			return ok(-int64(syscall.EPERM))
		}
		c.enterUserNS(user)
	}
	if others := flags &^ cloneNewUser; others != 0 {
		if !c.nsCapable(c.User, capSysAdmin) {
			return ok(-int64(syscall.EPERM))
		}
		for _, o := range from.owners(others) {
			if !c.nsCapable(o, capSysAdmin) {
				return ok(-int64(syscall.EPERM))
			}
		}
	}
	if flags&cloneNewNS != 0 && c.mountsRefused() { // its paths would name other files there (BUG-0326)
		return ok(-int64(syscall.EPERM))
	}
	if flags&cloneNewPID != 0 && (from.pid == nil || !from.pid.under(p.pidSpace())) {
		return ok(-int64(syscall.EINVAL)) // a pid namespace not below the caller's
	}
	if flags&cloneNewUser != 0 {
		p.setUser(&c)
		if flags == cloneNewUser {
			return ok(0)
		}
		flags &^= cloneNewUser
	}
	if t.ownNet(flags) { // W41-S07 (threadnet.go)
		n := from.net
		if n == nil {
			n = p.sys.rootNet()
		}
		t.setNet(n)
		return ok(0)
	}
	if flags&cloneNewNet != 0 {
		t.setNet(nil)
	}
	old := p.netNS()
	p.jailPtr.Store(p.jail().joined(from, flags))
	p.moveNet(old)
	if flags&cloneNewNS != 0 { // as Linux: the root and cwd become the namespace's "/"
		p.setRoot("/")
		p.mu.Lock()
		p.cwd = "/"
		p.mu.Unlock()
	}
	return ok(0)
}

// pivoter is what pivot_root needs of a mount namespace's view.
type pivoter interface {
	PivotRoot(newRoot, putOld string) error
}

func sysPivotRootFn(p *Process, a [6]uint64) (int64, bool) {
	c := p.Cred()
	v, isV := p.files().(pivoter)
	switch {
	case !c.nsCapable(p.jail().mnt.owner, capSysAdmin) || c.mountsRefused(): // W41-S08: in the mount namespace's owner
		return ok(-int64(syscall.EPERM))
	case !isV:
		return ok(-int64(syscall.EINVAL))
	}
	newRoot, err := p.at(uint64(atFDCWD&0xFFFFFFFF), a[0])
	if err != nil {
		return ok(errno(err))
	}
	putOld, err := p.at(uint64(atFDCWD&0xFFFFFFFF), a[1])
	if err != nil {
		return ok(errno(err))
	}
	for _, n := range []string{newRoot, putOld} {
		info, err := p.statPath(n, true)
		switch {
		case err != nil:
			return ok(errno(err))
		case !info.IsDir():
			return ok(-int64(syscall.ENOTDIR))
		}
	}
	nr, po := vfs.Clean(newRoot), vfs.Clean(putOld)
	if err := v.PivotRoot(nr, po); err != nil {
		return ok(errno(err))
	}
	p.setRoot("/") // the caller's root moves with the tree, as Linux's
	// every cwd and open description in the namespace follows (BUG-0229, pivotpaths.go)
	p.sys.mapPaths(p.files(), func(name string) (string, bool) { return pivotedName(name, nr, po) }, true)
	return ok(0)
}

// moveNet counts p in its network namespace now instead of old (W39-S06).
func (p *Process) moveNet(old *netNS) {
	if n := p.netNS(); n != old {
		n.enter()
		old.leave()
	}
}

func init() {
	ttable[272] = sysUnshareFn // W41-S07: a thread's own network namespace
	ttable[308] = sysSetnsFn
	table[155] = sysPivotRootFn
}
