package proc

// quickfault.go - a first touch of anonymous memory answered on the
// dispatcher (W36-S02, BUG-0104), as quick.go answers calls that never
// block: W36-S01 measured 8-9 us of a fault's 15-17 in Go under KVM on four
// CPUs, most of it the goroutine started for it and handed between threads
// (27.5 us on one CPU). A fault qualifies only when the process's Mem lock
// is free at once (Mem's lock is held across file reads, fillLocked, so the
// dispatcher only tries it and never waits for it) and it is either a first
// touch of a page in a plain anonymous area (no file, no shared object, not
// a program's segment) that allows the access, or (W36-S03, BUG-0105) a
// write to a copy-on-write page, which only copies memory already there.
// BUG-0275: so does a file's page the page cache already holds, if the file
// system can say so at once. Anything else (a busy lock, a file page to read,
// a shared page's first touch, a refused access, no frame left) is declined and handled by its own
// goroutine as before, which decides the outcome again from the start. Docs:
// docs/04-plan/waves/WAVE-36-bare-metal-speed.md.

// quickFault serves r, a fault request, on the dispatcher and says whether
// it did; its answer (resume) is left in *owed like quick's.
func (s *System) quickFault(r Request, owed *reply) bool {
	if r.Vector() != 14 || r.Args[2]&pfPresent != 0 && r.Args[2]&pfWrite == 0 {
		return false // not a page fault, or a read of a present page: SIGSEGV's path
	}
	s.mu.Lock()
	t := s.byTID[r.TID]
	s.mu.Unlock()
	if t == nil || t.p.dumping.Load() || !t.p.mem.quickFill(r.Args[0], r.Args[2]&pfWrite != 0) {
		return false
	}
	if owed.tid != 0 {
		s.nu.Reply(owed.tid, owed.res)
	}
	*owed = reply{t.nt, 0}
	return true
}

// quickFill gives va's page a zeroed frame if it can without waiting: the
// lock taken only if free, the page in a plain anonymous area that allows
// the access. It says whether the page now has a frame (false: nothing
// changed, or the page was filled anyway by another thread and the slow
// path will find it so).
func (m *Mem) quickFill(va uint64, write bool) bool {
	if va >= UserTop || !m.mu.TryLock() {
		return false
	}
	defer m.mu.Unlock()
	p := pageDown(va)
	if pg, backed := m.pages[p]; backed {
		switch {
		case pg.none:
			return false // W38-S05: PROT_NONE, SIGSEGV from the goroutine
		case !write:
			return true // BUG-0027: filled meanwhile
		case pg.prot&ProtWrite == 0:
			return false // a protection fault: SIGSEGV from the goroutine
		case pg.cow: // W36-S03: a copy-on-write break, a window when sequential
			return m.breakAroundLocked(p, pg) == nil
		}
		return true
	}
	a, ok := m.areaAt(va)
	if !ok || a.none || write && a.prot&ProtWrite == 0 {
		return false
	}
	if a.file != nil { // BUG-0275: a page the page cache has already (cachemap.go)
		return m.mapPresentLocked(p, a, false)
	}
	if !a.plainAnon() {
		return false
	}
	return m.fillAnonLocked(p, a) == nil // anonaround.go: a window when sequential
}
