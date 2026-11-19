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
// Never frees a frame itself: unref does, when nothing holds the object.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0039), WAVE-29-python.md.

// holdAreasLocked makes m hold exactly the shared objects its areas map
// (m.mu held, or m not yet shared).
func (m *Mem) holdAreasLocked() {
	now := map[*shmObj]bool{}
	for _, a := range m.areas {
		if a.shm != nil {
			now[a.shm] = true
		}
	}
	for o := range now {
		if !m.shmHeld[o] {
			o.ref()
		}
	}
	for o := range m.shmHeld {
		if !now[o] {
			o.unref()
		}
	}
	m.shmHeld = now
}
