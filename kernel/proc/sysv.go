package proc

// sysv.go - System V shared memory (W18-S04): shmget, shmat, shmdt and
// shmctl over S03's shared objects, for X's MIT-SHM. A segment holds its
// object until IPC_RMID has been called and the last process detached
// (PIT-52); attachments live in each Mem, so fork inherits them and exit
// and execve detach them. Since W52-S02 a segment has owners and a mode
// that are checked and reported as Linux's are (ipcperm.go).
// Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"sync"
	"syscall"
	"time"
)

const (
	ipcPrivate = 0
	ipcCreat   = 0o1000
	ipcExcl    = 0o2000
	ipcRmid    = 0
	ipcSet     = 1
	ipcStat    = 2
	shmRdonly  = 0o10000
	shmRnd     = 0o20000
	shmRemap   = 0o40000
	shmidDsLen = 112 // struct shmid64_ds on x86-64
	shmMax     = 1 << 32
)

type sysvSeg struct {
	tab     *sysvTab
	id      int
	key     int32
	obj     *shmObj
	size    uint64
	perm    ipcPerm // W52-S02: owners and mode (ipcperm.go)
	cpid    int32
	lpid    int32
	nattch  int
	removed bool
	ctime   time.Time
}

// sysvTab is the system's segments.
type sysvTab struct {
	mu   sync.Mutex
	byID map[int]*sysvSeg
	next int
}

// attach and detach count a process's attachments; the last detach of a
// removed segment frees it. pid is who did it (shm_lpid).
func (g *sysvSeg) attach(pid int32) {
	g.tab.mu.Lock()
	g.nattch++
	g.lpid = pid
	g.tab.mu.Unlock()
}

func (g *sysvSeg) detach(pid int32) {
	g.tab.mu.Lock()
	g.nattch--
	g.lpid = pid
	gone := g.removed && g.nattch == 0
	g.tab.mu.Unlock()
	if gone {
		g.obj.unref()
	}
}

// shmget(key, size, flags).
func sysShmgetFn(p *Process, a [6]uint64) (int64, bool) {
	key, size, flags := int32(a[0]), a[1], a[2]
	c, owner := p.Cred(), p.jail().ipc.owner
	t := &p.jail().ipc.sysv
	t.mu.Lock()
	defer t.mu.Unlock()
	if key != ipcPrivate {
		for _, g := range t.byID {
			if g.key != key || g.removed {
				continue
			}
			switch {
			case flags&ipcCreat != 0 && flags&ipcExcl != 0:
				return ok(-int64(syscall.EEXIST))
			case !g.perm.allows(&c, uint32(flags&0o777), owner):
				return ok(-int64(syscall.EACCES))
			case size > g.size:
				return ok(-int64(syscall.EINVAL))
			}
			return ok(int64(g.id))
		}
		if flags&ipcCreat == 0 {
			return ok(-int64(syscall.ENOENT))
		}
	}
	if size == 0 || size > shmMax {
		return ok(-int64(syscall.EINVAL))
	}
	if t.byID == nil {
		t.byID = map[int]*sysvSeg{}
	}
	t.next++
	o := newShmObj(p.sys.nu, "SYSV", int64(size))
	o.ref() // the segment's own hold, until IPC_RMID and the last detach
	g := &sysvSeg{tab: t, id: t.next, key: key, obj: o, size: size, perm: newIPCPerm(&c, flags),
		cpid: int32(p.PID), ctime: time.Now()}
	t.byID[g.id] = g
	return ok(int64(g.id))
}

func (t *sysvTab) get(id uint64) *sysvSeg {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g := t.byID[int(id)]; g != nil && !(g.removed && g.nattch == 0) {
		return g
	}
	return nil
}

// shmat(id, addr, flags): maps the segment shared at addr or where there
// is room; returns where. What is mapped at addr stays (EINVAL) unless
// SHM_REMAP says to replace it (BUG-0300).
func sysShmatFn(p *Process, a [6]uint64) (int64, bool) {
	g := p.jail().ipc.sysv.get(a[0])
	if g == nil {
		return ok(-int64(syscall.EINVAL))
	}
	addr, flags := a[1], a[2]
	want := uint32(0o666) // read and write; SHM_RDONLY: read
	if flags&shmRdonly != 0 {
		want = 0o444
	}
	c := p.Cred()
	g.tab.mu.Lock()
	allowed := g.perm.allows(&c, want, p.jail().ipc.owner)
	g.tab.mu.Unlock()
	if !allowed {
		return ok(-int64(syscall.EACCES))
	}
	if flags&shmRnd != 0 {
		addr = pageDown(addr)
	}
	if addr == 0 && flags&shmRemap != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	pr := ProtWrite
	if flags&shmRdonly != 0 {
		pr = 0
	}
	p.mem.placing.Lock() // BUG-0264
	defer p.mem.placing.Unlock()
	if addr != 0 && flags&shmRemap == 0 {
		if _, busy := p.mem.busyEnd(addr, pageUp(g.size)); busy {
			return ok(-int64(syscall.EINVAL))
		}
	}
	at0 := uint64(0)
	if addr != 0 {
		at0 = mapFixed
	}
	at := p.mmapObject(g.obj, 0, pageUp(g.size), at0, pr, false, flags&shmRdonly != 0, addr) // BUG-0323: mprotect gives no writing
	if at < 0 {
		return ok(at)
	}
	p.mem.attachSysv(uint64(at), g)
	g.attach(int32(p.PID))
	return ok(at)
}

// shmdt(addr): unmaps the segment attached there.
func sysShmdtFn(p *Process, a [6]uint64) (int64, bool) {
	g := p.mem.detachSysv(a[0])
	if g == nil {
		return ok(-int64(syscall.EINVAL))
	}
	if err := p.mem.Unmap(a[0], pageUp(g.size)); err != nil {
		return ok(errno(err))
	}
	g.detach(int32(p.PID))
	return ok(0)
}

// shmctl(id, cmd, buf): IPC_RMID, IPC_STAT, IPC_SET (accepted).
func sysShmctlFn(p *Process, a [6]uint64) (int64, bool) {
	g := p.jail().ipc.sysv.get(a[0])
	if g == nil {
		return ok(-int64(syscall.EINVAL))
	}
	c, owner := p.Cred(), p.jail().ipc.owner
	switch a[1] &^ 0x100 { // IPC_64
	case ipcRmid:
		g.tab.mu.Lock()
		if !g.perm.mayChange(&c, owner) {
			g.tab.mu.Unlock()
			return ok(-int64(syscall.EPERM))
		}
		first := !g.removed
		g.removed = true
		gone := first && g.nattch == 0
		g.tab.mu.Unlock()
		if gone {
			g.obj.unref()
		}
		return ok(0)
	case ipcStat:
		b, allowed := g.stat(&c, owner)
		if !allowed {
			return ok(-int64(syscall.EACCES))
		}
		for _, at := range []int{80, 84} { // shm_cpid, shm_lpid: the caller's numbers (BUG-0323)
			if pid := binary.LittleEndian.Uint32(b[at:]); pid != 0 {
				binary.LittleEndian.PutUint32(b[at:], uint32(p.out(int(pid))))
			}
		}
		return ok(errno(p.mem.CopyOut(a[2], b)))
	case ipcSet:
		return ok(g.setPerm(p, &c, owner, a[2]))
	}
	return ok(-int64(syscall.EINVAL))
}

// setPerm is IPC_SET from the shmid64_ds at va.
func (g *sysvSeg) setPerm(p *Process, c *Cred, owner *userNS, va uint64) int64 {
	b := make([]byte, 24) // its ipc64_perm's ids and mode
	if err := p.mem.CopyIn(va, b); err != nil {
		return errno(err)
	}
	g.tab.mu.Lock()
	defer g.tab.mu.Unlock()
	if !g.perm.mayChange(c, owner) {
		return -int64(syscall.EPERM)
	}
	g.ctime = time.Now()
	return errno(g.perm.set(b, c))
}

// stat is struct shmid64_ds: ipc64_perm (key, uid, gid, cuid, cgid, mode,
// seq), then size, the times, cpid, lpid and nattch; false when c may
// not read the segment.
func (g *sysvSeg) stat(c *Cred, owner *userNS) ([]byte, bool) {
	g.tab.mu.Lock()
	defer g.tab.mu.Unlock()
	if !g.perm.allows(c, 0o444, owner) {
		return nil, false
	}
	b := make([]byte, shmidDsLen)
	le := binary.LittleEndian
	le.PutUint32(b[0:], uint32(g.key))
	g.perm.put(b, c)
	le.PutUint64(b[48:], g.size)
	le.PutUint64(b[72:], uint64(g.ctime.Unix()))
	le.PutUint32(b[80:], uint32(g.cpid))
	le.PutUint32(b[84:], uint32(g.lpid))
	le.PutUint64(b[88:], uint64(g.nattch))
	return b, true
}

// attachSysv and detachSysv keep a Mem's attachments (fork copies them in
// Clone, Close detaches them).
func (m *Mem) attachSysv(at uint64, g *sysvSeg) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sysv == nil {
		m.sysv = map[uint64]*sysvSeg{}
	}
	m.sysv[at] = g
}

func (m *Mem) detachSysv(at uint64) *sysvSeg {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.sysv[at]
	delete(m.sysv, at)
	return g
}

func init() {
	table[29] = sysShmgetFn
	table[30] = sysShmatFn
	table[31] = sysShmctlFn
	table[67] = sysShmdtFn
}
