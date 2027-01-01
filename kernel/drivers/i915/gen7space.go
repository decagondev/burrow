package i915

// gen7space.go - Haswell's addresses for programs: 2 GiB, one set for all
// of them, as under Linux, which found the chip's way of changing from one
// set to another not to be trusted (i915_pci.c: INTEL_PPGTT_ALIASING). So
// one program can read and write another's buffers here if it finds their
// addresses; docs/06-guides/REAL_HARDWARE.md says so. The kernel's own
// memory is not among them. All tables are made at the start, as the chip
// remembers where they are; what is not mapped leads to a page of nobody's.

import "sync"

const (
	flatBits    = 31
	flatTables  = 512
	flatEntries = pageBytes / entryBytes7
	dirAlign    = 16
)

type flatSpace struct {
	mu     sync.Mutex
	tables [flatTables]page
	none   uint32 // the entry of nobody's page
	dir    uint32 // what an engine is told
}

func entry7(pa uint64) uint32 {
	return uint32(pa) | uint32(pa>>highShift)&entryHighBits | entryShared | entryPresent
}

func newFlatSpace(p *pages, t *table) (*flatSpace, error) {
	s := &flatSpace{}
	junk, err := p.take()
	if err != nil {
		return nil, err
	}
	s.none = entry7(junk.pa)
	at, err := t.room(flatTables, dirAlign)
	if err != nil {
		return nil, err
	}
	for i := range s.tables {
		pg, err := p.take()
		if err != nil {
			return nil, err
		}
		for w := range flatEntries {
			storeWord(pg.mem[w*entryBytes7:], s.none)
		}
		s.tables[i] = pg
		// The tables' places are themselves entries of the global table.
		t.entry(at+uint32(i)*pageBytes, uint64(uint32(pg.pa)|uint32(pg.pa>>highShift)&dirHighBits|entryPresent))
	}
	t.flush()
	s.dir = at / pageBytes * entryBytes7 << 10
	return s, nil
}

func (s *flatSpace) set(va uint64, e uint32) {
	n := va / pageBytes
	storeWord(s.tables[n/flatEntries].mem[n%flatEntries*entryBytes7:], e)
}

func badFlat(va uint64, n int) bool {
	return va%pageBytes != 0 || va>>flatBits != 0 || uint64(n) > (1<<flatBits-va)/pageBytes
}

// Map puts frames at va. The chip may always write them: it has no way to
// say otherwise.
func (s *flatSpace) Map(va uint64, frames []uint64, _ bool) error {
	if badFlat(va, len(frames)) {
		return errAddress
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, pa := range frames {
		s.set(va+uint64(i)*pageBytes, entry7(pa))
	}
	return nil
}

func (s *flatSpace) Unmap(va uint64, n int) error {
	if badFlat(va, n) {
		return errAddress
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range n {
		s.set(va+uint64(i)*pageBytes, s.none)
	}
	return nil
}

// Close: it is everybody's, and stays.
func (*flatSpace) Close() {}
