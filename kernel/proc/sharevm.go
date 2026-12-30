package proc

// sharevm.go - clone's process shape with CLONE_VM, CLONE_FILES and
// CLONE_VFORK as Linux gives them (W41-S09): the child runs in its
// parent's address space (one Mem, counted) and with its descriptor table
// (one fdTable, counted), and with CLONE_VFORK the parent's clone returns
// only once the child has execed (its own memory now) or exited. pasta does
// its namespace work this way and reads what the child wrote into their
// shared memory and table; glibc's posix_spawn reports a failed exec so.
// Until W41-S09 each was copied, as fork. execve gives up a shared table
// first, as Linux's unshare_files. Never frees memory or closes
// descriptors another process still uses.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S09).

// Share is m for one more process (CLONE_VM).
func (m *Mem) Share() *Mem {
	m.sharers.Add(1)
	m.askForFutexes(false) // W55-S03: who looks at one process's calls is not asked of two
	return m
}

// Shared says whether another process also runs in m.
func (m *Mem) Shared() bool { return m.sharers.Load() > 0 }

// share is t for one more process (CLONE_FILES).
func (t *fdTable) share() *fdTable {
	t.sharers.Add(1)
	return t
}

// release is a process letting go of t: its descriptors close when no
// other process shares it.
func (t *fdTable) release() {
	if t.sharers.Add(-1) >= 0 {
		return
	}
	t.sharers.Store(0)
	t.closeAll()
}

// forkShares are a new process's memory and table: shared or copied as
// clone's flags say.
func (p *Process) forkShares(share uint64) (*Mem, *fdTable, error) {
	var mem *Mem
	if share&cloneVM != 0 {
		mem = p.mem.Share()
	} else {
		var err error
		if mem, err = p.mem.Clone(); err != nil {
			return nil, nil, err
		}
	}
	if share&cloneFiles != 0 {
		return mem, p.fds.share(), nil
	}
	return mem, p.fds.clone(), nil
}

// unshareFiles gives p a table of its own when it shares one (execve).
func (p *Process) unshareFiles() {
	if p.fds.sharers.Load() == 0 {
		return
	}
	old := p.fds
	own := old.clone()
	own.onClose, own.owner = p.lockCloser(), p.PID
	p.fds = own
	old.release()
}

// tellClearTID writes 0 at the word set_tid_address or
// CLONE_CHILD_CLEARTID named and wakes who waits on it, once.
func (t *Thread) tellClearTID() {
	p := t.p
	p.mu.Lock()
	va := t.clearTID
	t.clearTID = 0
	p.mu.Unlock()
	if va != 0 && p.mem.CopyOut(va, []byte{0, 0, 0, 0}) == nil {
		p.sys.futexWake(p.mem, va, 1, ^uint32(0), false) // a shared futex, as Linux wakes clear_child_tid
	}
}

// clearChildTID is tellClearTID for a whole process that ends or becomes
// another program: only when others still run in its memory, as Linux's
// mm_release (BUG-0318).
func (t *Thread) clearChildTID() {
	if t.p.mem.Shared() {
		t.tellClearTID()
	}
}

// waitVfork waits for a vfork child to exec or exit.
func (p *Process) waitVfork() {
	if p.vforkDone != nil {
		<-p.vforkDone
	}
}

// endVfork lets a vfork parent run on (execve, exit); once.
func (p *Process) endVfork() {
	p.vforkOnce.Do(func() {
		if p.vforkDone != nil {
			close(p.vforkDone)
		}
	})
}
