package proc

// personality.go - personality(2) (W35-S05): a process's execution domain
// and flags, as gdb reads and sets them around each program it starts
// (ADDR_NO_RANDOMIZE, its `set disable-randomization`). 0xFFFFFFFF reads
// the value; any other sets it, and either way the old one is the answer.
// Inherited by fork and clone, kept by execve, except that a set-id execve
// clears Linux's PER_CLEAR_ON_SETID flags. Burrow runs Linux's domain only
// (PER_LINUX, 0) and places nothing at random, so the value changes nothing
// a program sees but itself read back: it must never be taken as making
// addresses fixed or random. Docs: docs/02-architecture/POSIX_COVERAGE.md.

const (
	personaQuery = 0xFFFFFFFF
	// PER_CLEAR_ON_SETID: READ_IMPLIES_EXEC, ADDR_NO_RANDOMIZE,
	// ADDR_COMPAT_LAYOUT and MMAP_PAGE_ZERO.
	personaClearOnSetID = 0x0400000 | 0x0040000 | 0x0200000 | 0x0100000
	personaNoRandomize  = 0x0040000 // ADDR_NO_RANDOMIZE (W38-S05): execve keeps the fixed layout
)

func sysPersonalityFn(p *Process, a [6]uint64) (int64, bool) {
	want := uint32(a[0])
	p.mu.Lock()
	defer p.mu.Unlock()
	old := p.persona
	if want != personaQuery {
		p.persona = want
	}
	return ok(int64(old))
}

func init() { table[135] = sysPersonalityFn }
