package proc

// pin.go - a program's own pages lent to a device (W61-S07: a buffer of
// the graphics chip's made of memory the program has already). The device
// is one more owner of each frame, as a forked child would be, so the frame
// outlives the mapping. A page shared with a child by fork is copied first:
// the device and the program see one page. After a later fork the program's
// next write to it gets a copy, and the device no longer sees what it
// writes; Linux copies for the child instead. Never pins device memory.

import "burrow/kernel/fs/devfs"

// Pin is devfs.Caller's.
func (c *deviceCaller) Pin(va, n uint64, write bool) ([]uint64, func(), error) {
	return c.t.p.mem.Pin(va, n, write)
}

var _ devfs.Caller = (*deviceCaller)(nil)

// pinned is one page of it: how its frame is given back.
type pinned struct {
	pa  uint64
	shm *shmObj
}

// Pin takes the pages of [va, va+n), whole ones, giving each a frame now.
func (m *Mem) Pin(va, n uint64, write bool) ([]uint64, func(), error) {
	if va%PageSize != 0 || n == 0 || n%PageSize != 0 || va >= UserTop || n > UserTop-va {
		return nil, nil, ErrFault
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var held []pinned
	release := func() {
		for _, h := range held {
			if h.shm != nil {
				h.shm.unref()
			} else if m.refs.release(h.pa) {
				m.nu.PageFree(h.pa)
			}
		}
	}
	frames := make([]uint64, 0, n/PageSize)
	for at := va; at < va+n; at += PageSize {
		pg, err := m.pinLocked(at, write)
		if err != nil {
			release()
			return nil, nil, err
		}
		if pg.shm != nil {
			pg.shm.ref()
		} else {
			m.refs.share(pg.pa)
		}
		held = append(held, pinned{pg.pa, pg.shm})
		frames = append(frames, pg.pa)
	}
	return frames, release, nil
}

// pinLocked is the page at va, this process's own. m.mu is held.
func (m *Mem) pinLocked(va uint64, write bool) (page, error) {
	need := Prot(0)
	if write {
		need = ProtWrite
	}
	pg, ok := m.pages[va]
	if !ok {
		a, inArea := m.areaAt(va)
		if !inArea || a.none || a.prot&need != need {
			return page{}, ErrFault
		}
		var err error
		if pg, err = m.fillLocked(va, a); err != nil {
			return page{}, err
		}
	}
	if pg.device || pg.none || pg.prot&need != need {
		return page{}, ErrFault
	}
	if pg.cow {
		return m.breakLocked(va, pg)
	}
	return pg, nil
}
