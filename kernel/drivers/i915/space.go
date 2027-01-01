package i915

// space.go - a context's own addresses: 48 bits through four levels of
// tables, as the processor's own are. What is not mapped leads to a page of
// zeros that cannot be written, and no entry may ever be empty: a Gen9 chip
// sends an address without one out as it is, to whatever memory has that
// number (PIT-234, seen on the chip). The page also serves the command
// reader, which looks a little past a batch's end.

import (
	"errors"
	"sync"
)

const (
	spaceBits   = 48
	levels      = 4
	levelBits   = 9
	levelSize   = 1 << levelBits
	entryAddr   = (1<<48 - 1) &^ (pageBytes - 1)
	tablePages  = entryPresent | entryWrite // a table of a table
	lowestLevel = levels - 1
)

var errAddress = errors.New("i915: no such address")

// node is one table, and the tables it leads to.
type node struct {
	page
	next [levelSize]*node
}

// deepSpace is a Gen9 set of addresses.
type deepSpace struct {
	pages *pages
	none  *nowhere

	mu  sync.Mutex
	top *node
}

// nowhere is what an address that is not mapped leads to, at each level.
type nowhere struct{ entry [levels]uint64 }

// newNowhere makes the page of zeros and a table for each level above it.
func newNowhere(p *pages) (*nowhere, error) {
	n := &nowhere{}
	zeros, err := p.take()
	if err != nil {
		return nil, err
	}
	n.entry[lowestLevel] = zeros.pa | entryPresent | entryCached
	for l := lowestLevel - 1; l >= 0; l-- {
		t, err := p.take()
		if err != nil {
			return nil, err
		}
		fill(t, n.entry[l+1])
		n.entry[l] = t.pa | tablePages
	}
	return n, nil
}

func fill(t page, entry uint64) {
	for i := range levelSize {
		le.PutUint64(t.mem[i*entryBytes:], entry)
	}
}

func newSpace(p *pages, none *nowhere) (*deepSpace, error) {
	s := &deepSpace{pages: p, none: none}
	var err error
	s.top, err = s.node(0)
	return s, err
}

// node is an empty table of a level: 0 is the top.
func (s *deepSpace) node(level int) (*node, error) {
	pg, err := s.pages.take()
	if err != nil {
		return nil, err
	}
	fill(pg, s.none.entry[level])
	return &node{page: pg}, nil
}

func index(va uint64, level int) int {
	return int(va>>(12+levelBits*(lowestLevel-level))) & (levelSize - 1)
}

// lowest is the table with va's entry; nil when there is none and make is
// false.
func (s *deepSpace) lowest(va uint64, make bool) (*node, error) {
	n := s.top
	for l := range lowestLevel {
		i := index(va, l)
		if n.next[i] == nil {
			if !make {
				return nil, nil
			}
			t, err := s.node(l + 1)
			if err != nil {
				return nil, err
			}
			n.next[i] = t
			le.PutUint64(n.mem[i*entryBytes:], t.pa|tablePages)
		}
		n = n.next[i]
	}
	return n, nil
}

func badRange(va uint64, n int) bool {
	return va%pageBytes != 0 || va>>spaceBits != 0 || uint64(n) > (1<<spaceBits-va)/pageBytes
}

// Map puts frames at va; write says whether the chip may write them.
func (s *deepSpace) Map(va uint64, frames []uint64, write bool) error {
	if badRange(va, len(frames)) {
		return errAddress
	}
	flags := uint64(entryPresent | entryCached)
	if write {
		flags |= entryWrite
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, pa := range frames {
		at := va + uint64(i)*pageBytes
		t, err := s.lowest(at, true)
		if err != nil {
			return err
		}
		le.PutUint64(t.mem[index(at, lowestLevel)*entryBytes:], pa&entryAddr|flags)
	}
	return nil
}

// Unmap takes n pages at va away. Work that uses them must be over; the
// next piece of work forgets what the chip remembers of them.
func (s *deepSpace) Unmap(va uint64, n int) error {
	if badRange(va, n) {
		return errAddress
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range n {
		at := va + uint64(i)*pageBytes
		if t, _ := s.lowest(at, false); t != nil {
			le.PutUint64(t.mem[index(at, lowestLevel)*entryBytes:], s.none.entry[lowestLevel])
		}
	}
	return nil
}

// root is the top table's address, which a context image names.
func (s *deepSpace) root() uint64 { return s.top.pa }

// Close gives the tables back; the pages mapped are their owner's.
func (s *deepSpace) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.top != nil {
		s.release(s.top)
		s.top = nil
	}
}

func (s *deepSpace) release(n *node) {
	for _, t := range n.next {
		if t != nil {
			s.release(t)
		}
	}
	s.pages.give(n.page)
}
