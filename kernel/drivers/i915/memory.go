package i915

// memory.go - pages the chip reads and writes, and the one address table
// every engine and the screen share ("global"). Rings, context images and
// status pages live there, at addresses this driver gives out from the top:
// the firmware's own entries, the text console's picture among them, are at
// the bottom and stay as they are. After each stretch comes an entry for a
// page of zeros, since the command reader looks ahead.

import (
	"encoding/binary"
	"errors"
	"sync"
)

const (
	pageBytes    = 4096
	entryPresent = 1 << 0
	entryWrite   = 1 << 1
	entryCached  = 1 << 7 // the PAT's fourth entry: written back, all caches
	entryBytes   = 8
)

var le = binary.LittleEndian

// DMAPage hands out one zeroed DMA page (driver.Env.DMAPage).
type DMAPage func() (pa uint64, mem []byte, err error)

// page is one page of memory: where the chip sees it, and its bytes.
type page struct {
	pa  uint64
	mem []byte
}

// pages keeps the pages given back, as the kernel takes none.
type pages struct {
	more DMAPage
	mu   sync.Mutex
	free []page
}

func (p *pages) take() (page, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n := len(p.free); n > 0 {
		pg := p.free[n-1]
		p.free = p.free[:n-1]
		clear(pg.mem)
		return pg, nil
	}
	pa, mem, err := p.more()
	return page{pa, mem}, err
}

func (p *pages) give(pg page) { p.mu.Lock(); p.free = append(p.free, pg); p.mu.Unlock() }

// buffer is memory at a global address.
type buffer struct {
	at uint32
	pg []page
}

func (b *buffer) bytes() int { return len(b.pg) * pageBytes }

func (b *buffer) word(off int) []byte { return b.pg[off/pageBytes].mem[off%pageBytes:] }

func (b *buffer) put(off int, v uint32) { storeWord(b.word(off), v) }
func (b *buffer) get(off int) uint32    { return loadWord(b.word(off)) }

// copyOut is the buffer's content, copyIn sets it.
func (b *buffer) copyOut() []byte {
	out := make([]byte, 0, b.bytes())
	for _, p := range b.pg {
		out = append(out, p.mem...)
	}
	return out
}

func (b *buffer) copyIn(from []byte) {
	for i, p := range b.pg {
		copy(p.mem, from[i*pageBytes:])
	}
}

// table is the global address table.
type table struct {
	regs  Regs
	pages *pages
	form  tableForm
	zeros page

	mu   sync.Mutex
	next uint32 // below it nothing is ours
	low  uint32
	end  uint64           // the last address and one
	free map[int][]uint32 // stretches given back, by their pages
}

var errTableFull = errors.New("i915: no global addresses left")

// lowestOurs keeps the driver out of what the processor can see of the
// global addresses through BAR 2, where the firmware's picture is.
const lowestOurs = 256 << 20

// newTable takes the table of count entries.
func newTable(r Regs, p *pages, form tableForm, count int) (*table, error) {
	zeros, err := p.take()
	if err != nil {
		return nil, err
	}
	end := uint64(count) * pageBytes
	if end <= lowestOurs {
		return nil, errTableFull
	}
	// one page below the end stays out of use: the reader looks ahead
	return &table{regs: r, pages: p, form: form, zeros: zeros, next: uint32(end - pageBytes), low: lowestOurs, end: end, free: map[int][]uint32{}}, nil
}

// size is how many bytes the table can name.
func (t *table) size() uint64 { return t.end }

func (t *table) set(at uint32, pa uint64) {
	t.entry(at, t.form.encode(pa))
}

// entry writes one as it is.
func (t *table) entry(at uint32, v uint64) {
	off := t.form.base + at/pageBytes*t.form.entry
	if t.form.entry == entryBytes {
		t.regs.W64(off, v)
		return
	}
	t.regs.W32(off, uint32(v))
}

// flush has the chip forget what it read of the table.
func (t *table) flush() { t.regs.W32(regTableFlush, tableFlush) }

// make is n pages of zeros at a global address.
func (t *table) make(n int) (*buffer, error) {
	b := &buffer{}
	for range n {
		pg, err := t.pages.take()
		if err != nil {
			t.back(b)
			return nil, err
		}
		b.pg = append(b.pg, pg)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if l := t.free[n]; len(l) > 0 {
		b.at, t.free[n] = l[len(l)-1], l[:len(l)-1]
	} else {
		size := uint32(n+1) * pageBytes
		if t.next-t.low < size {
			t.back(b)
			return nil, errTableFull
		}
		t.next -= size
		b.at = t.next
	}
	for i, p := range b.pg {
		t.set(b.at+uint32(i)*pageBytes, p.pa)
	}
	t.set(b.at+uint32(n)*pageBytes, t.zeros.pa)
	t.flush()
	return b, nil
}

// room is n entries for other than pages, their first at a multiple of
// align; they are never given back.
func (t *table) room(n, align uint32) (uint32, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.next-t.low < (n+align)*pageBytes {
		return 0, errTableFull
	}
	t.next = (t.next - n*pageBytes) &^ (align*pageBytes - 1)
	return t.next, nil
}

// drop takes b back: the chip must be done with it.
func (t *table) drop(b *buffer) {
	t.mu.Lock()
	for i := range b.pg {
		t.set(b.at+uint32(i)*pageBytes, t.zeros.pa)
	}
	t.flush()
	t.free[len(b.pg)] = append(t.free[len(b.pg)], b.at)
	t.mu.Unlock()
	t.back(b)
}

func (t *table) back(b *buffer) {
	for _, p := range b.pg {
		t.pages.give(p)
	}
	b.pg = nil
}
