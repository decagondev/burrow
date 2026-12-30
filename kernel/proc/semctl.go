package proc

// semctl.go - semctl(2) (W23-S06, beside sem.go): a set's removal (its
// waiters get EIDRM), its status as struct semid64_ds, and one or all of
// its values read or set. Never waits. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
	"time"
)

// semctl(id, num, cmd, arg): arg is a value (SETVAL) or an address.
func sysSemctlFn(p *Process, a [6]uint64) (int64, bool) {
	t := &p.jail().ipc.sems
	t.mu.Lock()
	defer t.mu.Unlock()
	id, num, cmd := int(a[0]), int(int32(a[1])), a[2]&^0x100 // IPC_64
	s := t.byID[id]
	if s == nil {
		return ok(-int64(syscall.EINVAL))
	}
	one := func() bool { return num >= 0 && num < len(s.vals) }
	if e := s.mayCtl(p, cmd); e != 0 { // W52-S02 (ipcperm.go)
		return ok(e)
	}
	switch cmd {
	case ipcRmid:
		delete(t.byID, id)
		s.removed = true
		t.notify()
		return ok(0)
	case ipcStat:
		c := p.Cred()
		return ok(errno(p.mem.CopyOut(a[3], s.stat(&c))))
	case ipcSet:
		b := make([]byte, 24) // semid64_ds's ipc64_perm: ids and mode
		if err := p.mem.CopyIn(a[3], b); err != nil {
			return ok(errno(err))
		}
		c := p.Cred()
		s.ctime = time.Now()
		return ok(errno(s.perm.set(b, &c)))
	case getVal, getPID, getNcnt, getZcnt:
		if !one() {
			return ok(-int64(syscall.EINVAL))
		}
		return ok(map[uint64]int64{getVal: int64(s.vals[num]), getPID: int64(p.out(int(s.pids[num])))}[cmd]) // no counts of waiters: 0
	case setVal:
		v := int(int32(a[3]))
		switch {
		case !one():
			return ok(-int64(syscall.EINVAL))
		case v < 0 || v > semVMX:
			return ok(-int64(syscall.ERANGE))
		}
		s.vals[num], s.pids[num], s.ctime = v, int32(p.PID), time.Now()
		p.sys.forgetUndo(id, num)
		t.notify()
		return ok(0)
	case getAll:
		b := make([]byte, 2*len(s.vals))
		for i, v := range s.vals {
			binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
		}
		return ok(errno(p.mem.CopyOut(a[3], b)))
	case setAll:
		return ok(s.setAll(p, a[3], t))
	}
	return ok(-int64(syscall.EINVAL))
}

// setAll reads every value from va (the table's lock held).
func (s *semSet) setAll(p *Process, va uint64, t *semTab) int64 {
	b := make([]byte, 2*len(s.vals))
	if err := p.mem.CopyIn(va, b); err != nil {
		return errno(err)
	}
	for i := range s.vals {
		if v := int(binary.LittleEndian.Uint16(b[2*i:])); v > semVMX {
			return -int64(syscall.ERANGE)
		}
	}
	for i := range s.vals {
		s.vals[i], s.pids[i] = int(binary.LittleEndian.Uint16(b[2*i:])), int32(p.PID)
	}
	s.ctime = time.Now()
	p.sys.forgetUndo(s.id, -1)
	t.notify()
	return 0
}

// forgetUndo clears every process's SEM_UNDO adjustment of semaphore num
// of set id (-1: of all of them), whose value was set (BUG-0323: an exit
// then changed the new value). The table's lock is held.
func (s *System) forgetUndo(id, num int) {
	s.mu.Lock()
	all := make([]*Process, 0, len(s.byPID))
	for _, q := range s.byPID {
		all = append(all, q)
	}
	s.mu.Unlock()
	for _, q := range all {
		q.mu.Lock()
		for k := range q.semAdj {
			if k.id == id && (num < 0 || k.num == num) {
				delete(q.semAdj, k)
			}
		}
		q.mu.Unlock()
	}
}

// mayCtl is 0 when p may run cmd on s, else -EPERM (IPC_SET, IPC_RMID:
// the owner, the creator, CAP_SYS_ADMIN) or -EACCES (reading or altering
// against the mode).
func (s *semSet) mayCtl(p *Process, cmd uint64) int64 {
	c, owner := p.Cred(), p.jail().ipc.owner
	switch cmd {
	case ipcRmid, ipcSet:
		if !s.perm.mayChange(&c, owner) {
			return -int64(syscall.EPERM)
		}
		return 0
	case setVal, setAll:
		if !s.perm.allows(&c, 0o222, owner) {
			return -int64(syscall.EACCES)
		}
		return 0
	}
	if !s.perm.allows(&c, 0o444, owner) {
		return -int64(syscall.EACCES)
	}
	return 0
}

// stat is struct semid64_ds: ipc64_perm (key, the ids as c names them,
// mode), then the last semop's and the last change's times, and the
// number of semaphores.
func (s *semSet) stat(c *Cred) []byte {
	b := make([]byte, semidDsLen)
	le := binary.LittleEndian
	le.PutUint32(b[0:], uint32(s.key))
	s.perm.put(b, c)
	if !s.otime.IsZero() {
		le.PutUint64(b[48:], uint64(s.otime.Unix()))
	}
	le.PutUint64(b[64:], uint64(s.ctime.Unix()))
	le.PutUint64(b[80:], uint64(len(s.vals)))
	return b
}
