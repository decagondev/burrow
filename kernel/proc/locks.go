package proc

// locks.go - record locks (W29-S03; BUG-0048): fcntl's F_GETLK, F_SETLK
// and F_SETLKW, and the open file description locks F_OFD_GETLK,
// F_OFD_SETLK, F_OFD_SETLKW, with Linux's rules. A read lock on a byte
// range conflicts with another owner's write lock, a write lock with any
// other owner's lock. A process's (POSIX) locks belong to it: closing any
// of its descriptors of the file drops them all, and so do execve's
// close-on-exec and exit; a fork's child has none. A description's (OFD)
// locks go with its last close. F_SETLKW waits until the range is free (a
// signal: EINTR). Until W29 every lock was granted and none kept, so two
// sqlite processes wrote the same database at once. A file is known by its
// device and inode, so its hard links are one file and a rename or an
// unlink changes nothing (BUG-0321; by its path until W58), and one without
// a path by its object. Never detects deadlocks. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io"
	"math"
	"sync"
	"syscall"
)

const (
	fRdlck     = 0
	fWrlck     = 1
	fOfdGetlk  = 36
	fOfdSetlk  = 37
	fOfdSetlkw = 38
	flockBytes = 32 // struct flock {short type, whence; off_t start, len; pid_t pid}
)

// rlock is one owner's lock on [start, end) of a file.
type rlock struct {
	owner      any // the pid (int) or the description (*file, OFD)
	pid        int // F_GETLK's l_pid (-1 for an OFD lock)
	start, end int64
	write      bool
}

// lockTable is the System's locks by file.
type lockTable struct {
	mu      sync.Mutex
	byFile  map[flockKey][]rlock
	changed chan struct{} // closed and replaced when a lock goes
}

// conflict is the first lock on k another owner holds that [start,
// end) with write would conflict with (nil: none).
func (lt *lockTable) conflict(k flockKey, owner any, start, end int64, write bool) *rlock {
	for i, l := range lt.byFile[k] {
		if l.owner != owner && l.start < end && start < l.end && (write || l.write) {
			return &lt.byFile[k][i]
		}
	}
	return nil
}

// setLocked gives owner a lock of typ (F_UNLCK removes) on [start, end),
// replacing what it held there (lt.mu held).
func (lt *lockTable) setLocked(k flockKey, owner any, pid int, start, end int64, typ int16) {
	var kept []rlock
	for _, l := range lt.byFile[k] {
		if l.owner != owner || l.end <= start || end <= l.start {
			kept = append(kept, l)
			continue
		}
		if l.start < start { // the part before stays
			kept = append(kept, rlock{l.owner, l.pid, l.start, start, l.write})
		}
		if end < l.end { // and the part after
			kept = append(kept, rlock{l.owner, l.pid, end, l.end, l.write})
		}
	}
	if typ != fUnlck {
		kept = append(kept, rlock{owner, pid, start, end, typ == fWrlck})
	}
	if lt.byFile == nil {
		lt.byFile = map[flockKey][]rlock{}
	}
	lt.byFile[k] = kept
	lt.wakeLocked()
}

func (lt *lockTable) wakeLocked() {
	if lt.changed != nil {
		close(lt.changed)
	}
	lt.changed = make(chan struct{})
}

// holds says whether owner has any lock.
func (lt *lockTable) holds(owner any) bool {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for _, ls := range lt.byFile {
		for _, l := range ls {
			if l.owner == owner {
				return true
			}
		}
	}
	return false
}

// drop removes owner's locks (on one file only, unless it is nil).
func (lt *lockTable) drop(owner any, only *flockKey) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for k, ls := range lt.byFile {
		if only != nil && k != *only {
			continue
		}
		kept := ls[:0]
		for _, l := range ls {
			if l.owner != owner {
				kept = append(kept, l)
			}
		}
		if len(kept) == 0 {
			delete(lt.byFile, k)
		} else {
			lt.byFile[k] = kept
		}
	}
	lt.wakeLocked()
}

// lockKeyOf names f's file for the record locks: its identity as found when
// it was opened for writing or first asked for, which a rename or an unlink
// leaves alone; its path when the file system numbers no files; its object
// when it has no path.
func (p *Process) lockKeyOf(f *file) flockKey {
	if s, isShm := f.f.(*shmFile); isShm {
		return flockKey{obj: s.o}
	}
	if f.getPath() == "" {
		return flockKey{obj: f.f}
	}
	id := fileID{}
	if w, isW := f.f.(*wfile); isW && w.w != nil {
		w.w.wmu.Lock()
		id = w.c.id
		w.w.wmu.Unlock()
	}
	if id == (fileID{}) {
		id = p.ownID(f)
	}
	if id == (fileID{}) {
		return flockKey{obj: f.getPath()}
	}
	return flockKey{dev: id.dev, ino: id.ino}
}

// lockRange is struct flock's range on f: [start, end), end MaxInt64 for
// "to the end, however far".
func lockRange(f *file, whence int16, start, n int64) (int64, int64, int64) {
	switch whence {
	case 1: // SEEK_CUR
		if s, isS := f.f.(io.Seeker); isS {
			cur, _ := s.Seek(0, io.SeekCurrent)
			start += cur
		}
	case 2: // SEEK_END
		if info, err := f.f.Stat(); err == nil {
			start += info.Size()
		}
	case 0:
	default:
		return 0, 0, -int64(syscall.EINVAL)
	}
	end := int64(math.MaxInt64)
	switch {
	case n > 0:
		end = start + n
	case n < 0:
		start, end = start+n, start
	}
	if start < 0 {
		return 0, 0, -int64(syscall.EINVAL)
	}
	return start, end, 0
}

// fcntlLock serves the lock commands of fcntl(fd, cmd, struct flock *).
func (t *Thread) fcntlLock(f *file, cmd, va uint64) int64 {
	p := t.p
	var b [flockBytes]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return errno(err)
	}
	typ, whence := int16(binary.LittleEndian.Uint16(b[0:])), int16(binary.LittleEndian.Uint16(b[2:]))
	ofd := cmd == fOfdGetlk || cmd == fOfdSetlk || cmd == fOfdSetlkw
	if ofd && binary.LittleEndian.Uint32(b[24:]) != 0 {
		return -int64(syscall.EINVAL) // l_pid must be 0
	}
	start, end, e := lockRange(f, whence, int64(binary.LittleEndian.Uint64(b[8:])), int64(binary.LittleEndian.Uint64(b[16:])))
	if e < 0 {
		return e
	}
	var owner any = p.fds.owner // BUG-0251: the table's, as Linux's, whoever shares it
	pid := p.PID
	if ofd {
		owner, pid = f, -1
	}
	if typ != fRdlck && typ != fWrlck && typ != fUnlck {
		return -int64(syscall.EINVAL)
	}
	lt, k := &p.sys.locks, p.lockKeyOf(f)
	if cmd == fGetlk || cmd == fOfdGetlk {
		lt.mu.Lock()
		c := lt.conflict(k, owner, start, end, typ == fWrlck)
		lt.mu.Unlock()
		return p.putFlock(va, c)
	}
	acc := f.flags & oAccMode
	if typ == fRdlck && acc == oWRONLY || typ == fWrlck && acc == oRDONLY {
		return -int64(syscall.EBADF)
	}
	if ofd {
		f.locked.Store(lt)
	}
	for {
		lt.mu.Lock()
		if typ == fUnlck || lt.conflict(k, owner, start, end, typ == fWrlck) == nil {
			lt.setLocked(k, owner, pid, start, end, typ)
			lt.mu.Unlock()
			return 0
		}
		if lt.changed == nil {
			lt.changed = make(chan struct{})
		}
		ch := lt.changed
		lt.mu.Unlock()
		if cmd != fSetlkw && cmd != fOfdSetlkw {
			return -int64(syscall.EAGAIN)
		}
		select {
		case <-ch:
		case <-t.cancel():
			return -int64(syscall.EINTR)
		}
	}
}

// putFlock writes F_GETLK's answer: the conflicting lock, or F_UNLCK.
func (p *Process) putFlock(va uint64, c *rlock) int64 {
	var b [flockBytes]byte
	if c == nil { // only l_type changes, as on Linux
		binary.LittleEndian.PutUint16(b[0:], fUnlck)
		return errno(p.mem.CopyOut(va, b[:2]))
	}
	typ := uint16(fRdlck)
	if c.write {
		typ = fWrlck
	}
	n := c.end - c.start
	if c.end == math.MaxInt64 {
		n = 0
	}
	binary.LittleEndian.PutUint16(b[0:], typ)
	binary.LittleEndian.PutUint64(b[8:], uint64(c.start))
	binary.LittleEndian.PutUint64(b[16:], uint64(n))
	binary.LittleEndian.PutUint32(b[24:], uint32(int32(c.pid)))
	return errno(p.mem.CopyOut(va, b[:]))
}
