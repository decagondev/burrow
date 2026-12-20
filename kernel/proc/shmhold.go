package proc

// shmhold.go - a mapping keeps its shared object (W29-S02, BUG-0039). Until
// now only a mapped page held a shared object, so an object that was
// unlinked and closed before its mapping was touched lost its frames, and
// its contents with them: musl's sem_open writes the semaphore, maps it and
// closes the descriptor, and CPython's fork-method locks unlink the name at
// once, so the first sem_wait found a fresh zero page and waited forever.
// Now an address space holds one reference on every object its areas map,
// whether or not a page is there yet, as a file mapping holds its file;
// holdAreasLocked recomputes the set after any change to the areas.
// BUG-0152: a file mapped from a description open for writing holds that
// file's shared contents (wshare.go) the same way, as one more opener: a
// file closed and then unlinked before its pages were touched had its
// contents let go at the close, so the unlink freed the ext2 blocks under
// the mapping and its first touch was SIGBUS. Held, the unlink reads them
// into memory first, as for an open descriptor.
// BUG-0233: a MAP_PRIVATE mapping of a shared object (a memfd) holds it
// too: its pages fill from the object at first touch, and glycin closes the
// descriptor before reading, which let the frames go and read zeros.
// Never frees a frame itself: unref does, when nothing holds the object.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0039, BUG-0152), WAVE-29-python.md.

// holdAreasLocked makes m hold exactly the shared objects and the written
// files its areas map (m.mu held, or m not yet shared).
func (m *Mem) holdAreasLocked() {
	now := map[*shmObj]bool{}
	files := map[*wfile]bool{}
	for _, a := range m.areas {
		if a.shm != nil {
			now[a.shm] = true
		} else if f, ok := a.file.(*shmFile); ok { // BUG-0233: a private mapping too
			now[f.o] = true
		}
		if w, ok := a.file.(*wfile); ok && w.w != nil {
			files[w] = true
		}
	}
	for o := range now {
		if !m.shmHeld[o] {
			o.ref()
			o.addMapper(m) // BUG-0159 (shmtrunc.go)
		}
	}
	for w := range files {
		if !m.filesHeld[w] {
			w.w.hold(w.c)
		}
	}
	for o := range m.shmHeld {
		if !now[o] {
			o.dropMapper(m)
			o.unref()
		}
	}
	for w := range m.filesHeld {
		if !files[w] {
			w.w.release(w.c)
		}
	}
	m.shmHeld, m.filesHeld = now, files
}

// hold makes a mapping one more sharer of c (BUG-0152); release ends it.
func (w *written) hold(c *contents) {
	w.wmu.Lock()
	c.opens++
	w.wmu.Unlock()
}
