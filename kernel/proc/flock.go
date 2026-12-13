package proc

// flock.go - flock(2) with Linux's rules (W43-S02; W29-S01 granted every
// request and kept none). A whole-file lock belongs to an open file
// description: shared beside shared, exclusive alone. fork and dup share
// it, execve keeps it, and LOCK_UN or the description's last close drops it.
// A description holds one lock per file; asking for the other kind converts
// it, not atomically: the old lock goes first, as on Linux, so a refused
// LOCK_NB conversion leaves none. LOCK_NB answers EWOULDBLOCK; a blocked
// caller waits for a change and a signal ends the wait with EINTR, which
// SA_RESTART restarts (restart.go). A file is known by stat's st_dev and
// st_ino (so its hard links are one file); a pipe or socket by its object.
// The locks are apart from fcntl's record locks (locks.go), as on Linux.
// Never detects deadlocks, never changes a file. The extended-attribute
// calls it once refused are xattr.go's since W41-S02.
// Docs: POSIX_COVERAGE.md (Files), WAVE-43-go-toolchain.md.

import (
	"encoding/binary"
	"sync"
	"syscall"
)

const (
	lockSH = 1 // flock's operations
	lockEX = 2
	lockNB = 4
	lockUN = 8
)

// flockKey names a file: its device and inode, or (no path) its object.
type flockKey struct {
	dev, ino uint64
	obj      any
}

// flockTable is the System's flock locks.
type flockTable struct {
	mu      sync.Mutex
	held    map[flockKey]map[*file]bool // the holders of a file's lock: true if exclusive
	keyOf   map[*file]flockKey          // the file a description holds a lock on
	changed chan struct{}               // closed and replaced when a lock goes
}

// conflictLocked says whether a lock of f's on k (ex: exclusive) waits.
func (ft *flockTable) conflictLocked(k flockKey, f *file, ex bool) bool {
	for g, gex := range ft.held[k] {
		if g != f && (ex || gex) {
			return true
		}
	}
	return false
}

// releaseLocked drops f's lock, if it holds one, and wakes the waiters.
func (ft *flockTable) releaseLocked(f *file) {
	k, has := ft.keyOf[f]
	if !has {
		return
	}
	delete(ft.keyOf, f)
	if delete(ft.held[k], f); len(ft.held[k]) == 0 {
		delete(ft.held, k)
	}
	if ft.changed != nil {
		close(ft.changed)
		ft.changed = nil
	}
}

// release is the description's last close (files.go).
func (ft *flockTable) release(f *file) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.releaseLocked(f)
}

// flockKeyOf names f's file.
func (p *Process) flockKeyOf(f *file) (flockKey, int64) {
	if f.getPath() == "" && f.console == nil {
		return flockKey{obj: f.f}, 0
	}
	st, e := p.fileStat(f)
	if e < 0 {
		return flockKey{}, e
	}
	return flockKey{dev: binary.LittleEndian.Uint64(st[0:]), ino: binary.LittleEndian.Uint64(st[8:])}, 0
}

// flock(fd, operation).
func sysFlockThreadFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.flock(a[0], a[1]))
}

func (t *Thread) flock(fd, op uint64) int64 {
	p := t.p
	f := p.fds.get(fd)
	if f == nil || f.flags&oPath != 0 {
		return -int64(syscall.EBADF)
	}
	nb, op := op&lockNB != 0, op&^lockNB
	if op != lockSH && op != lockEX && op != lockUN {
		return -int64(syscall.EINVAL)
	}
	ft := &p.sys.flocks
	if op == lockUN {
		ft.release(f)
		return 0
	}
	k, e := p.flockKeyOf(f)
	if e < 0 {
		return e
	}
	ex := op == lockEX
	for {
		ft.mu.Lock()
		if cur, has := ft.held[k][f]; has && cur == ex {
			ft.mu.Unlock()
			return 0
		}
		ft.releaseLocked(f) // a conversion drops the old lock first
		if !ft.conflictLocked(k, f, ex) {
			if ft.held == nil {
				ft.held, ft.keyOf = map[flockKey]map[*file]bool{}, map[*file]flockKey{}
			}
			if ft.held[k] == nil {
				ft.held[k] = map[*file]bool{}
			}
			ft.held[k][f], ft.keyOf[f] = ex, k
			f.flocked.Store(ft)
			ft.mu.Unlock()
			return 0
		}
		if ft.changed == nil {
			ft.changed = make(chan struct{})
		}
		ch := ft.changed
		ft.mu.Unlock()
		if nb {
			return -int64(syscall.EWOULDBLOCK)
		}
		select {
		case <-ch:
		case <-t.cancel():
			return -int64(syscall.EINTR)
		}
	}
}

func init() {
	ttable[73] = sysFlockThreadFn
}
