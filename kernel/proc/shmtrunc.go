package proc

// shmtrunc.go - BUG-0159: a shared object cut shorter takes its pages past
// the new end away from every mapping, so the next access faults and gets
// SIGBUS, as Linux's truncate does (unmap_mapping_range): a MAP_SHARED file
// rewritten with O_TRUNC under a reader, a memfd or /dev/shm object cut
// with ftruncate. HotSpot turns that SIGBUS in Unsafe's copies into an
// InternalError (OpenJDK's InternalErrorTest); before, the pages stayed
// mapped and read on. An object knows the address spaces that hold it
// (mappers, kept with their holds in holdAreasLocked); truncate only notes
// how far it shrank, because its callers hold a file's locks, which come
// after a Mem's; each caller calls zapPastEnd once those are released and
// before its system call returns. Must never hold o.mu while taking m.mu.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0159).

// addMapper and dropMapper keep the address spaces holding o (m.mu held).
func (o *shmObj) addMapper(m *Mem) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.mappers == nil {
		o.mappers = map[*Mem]bool{}
	}
	o.mappers[m] = true
}

func (o *shmObj) dropMapper(m *Mem) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.mappers, m)
}

// noteShrunkLocked records that pages from page index `from` on are past
// the end (o.mu held): zapPastEnd takes them from the mappings.
func (o *shmObj) noteShrunkLocked(from int64) {
	if !o.zapPending || from < o.zapFrom {
		o.zapFrom = from
	}
	o.zapPending = true
}

// zapPastEnd unmaps, in every address space mapping o, the pages past its
// end that a truncate left; called with no lock held.
func (o *shmObj) zapPastEnd() {
	o.mu.Lock()
	if !o.zapPending {
		o.mu.Unlock()
		return
	}
	from := o.zapFrom
	o.zapPending = false
	ms := make([]*Mem, 0, len(o.mappers))
	for m := range o.mappers {
		ms = append(ms, m)
	}
	o.mu.Unlock()
	for _, m := range ms {
		m.zapShm(o, from)
	}
}

// zapAfter is zapPastEnd for an object that may be nil (a file not mapped).
func (o *shmObj) zapAfter() {
	if o != nil {
		o.zapPastEnd()
	}
}

// zapShm unmaps the pages of o's areas in m whose object page is from or
// later; they fault again, and past the end that is SIGBUS (fillLocked).
func (m *Mem) zapShm(o *shmObj, from int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.areas {
		if a.shm != o {
			continue
		}
		for _, p := range m.pagesIn(a.start, a.end) {
			pg, ok := m.pages[p]
			if !ok || pg.shm != o || (a.off+int64(p-a.start))/PageSize < from {
				continue
			}
			if m.unmapPageLocked(p, pg) == nil {
				m.releaseLocked(pg)
				delete(m.pages, p)
			}
		}
	}
}

// pastEnd says whether object page idx lies wholly past o's end (a fault
// there is SIGBUS, as Linux's past a shared file's or shmem's size).
func (o *shmObj) pastEnd(idx int64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return idx*PageSize >= pageUpInt(o.size)
}

func pageUpInt(n int64) int64 { return (n + PageSize - 1) &^ (PageSize - 1) }
