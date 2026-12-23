package proc

// areaedit.go - the one place that changes a process's list of areas
// (BUG-0274). Until W54 every mmap, munmap, mprotect and madvise built the
// whole list again, sorted it and recounted every object it holds: rustc,
// whose allocator maps and unmaps small blocks all the time, had thousands of
// areas, and building ripgrep spent more of four CPUs on collecting the old
// lists than on compiling. Now a change finds its place by binary search and
// is spliced in, neighbouring anonymous areas alike in everything become one,
// as Linux merges VMAs, and the objects are recounted only when an area that
// can hold one came or went. Areas stay sorted and disjoint. m.mu is held in
// every function here. Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0274).

import (
	"slices"
	"sort"
)

// replaceAreasLocked makes with (sorted, disjoint, inside [lo, hi)) the only
// areas in [lo, hi), splitting the ones that cross its edges.
func (m *Mem) replaceAreasLocked(lo, hi uint64, with ...area) {
	if m.spliceAreasLocked(lo, hi, with...) {
		m.holdAreasLocked()
	}
}

// spliceAreasLocked is replaceAreasLocked without the recount; it says
// whether one is due. A caller changing two ranges recounts once, after
// both: an object only the parts under way map would be let go in between
// (BUG-0199).
func (m *Mem) spliceAreasLocked(lo, hi uint64, with ...area) (recount bool) {
	m.quickCutLocked(lo, hi) // W55-S02: what the nucleus may fill follows the areas
	for _, a := range with {
		m.quickAllowLocked(a)
	}
	i := m.firstAreaLocked(lo)
	j := i
	for ; j < len(m.areas) && m.areas[j].start < hi; j++ {
		recount = recount || m.areas[j].mayHold()
	}
	var few [8]area
	parts := few[:0]
	if i < j && m.areas[i].start < lo {
		parts = append(parts, m.areas[i].slice(m.areas[i].start, lo))
	}
	for _, a := range with {
		recount = recount || a.mayHold()
		parts = appendMerged(parts, a)
	}
	if i < j && m.areas[j-1].end > hi {
		parts = appendMerged(parts, m.areas[j-1].slice(hi, m.areas[j-1].end))
	}
	if len(parts) > 0 { // the neighbours outside the range may join the ends
		if i > 0 && m.areas[i-1].joins(parts[0]) {
			i--
			parts[0].start = m.areas[i].start
		}
		if last := len(parts) - 1; j < len(m.areas) && parts[last].joins(m.areas[j]) {
			parts[last].end = m.areas[j].end
			j++
		}
	}
	m.areas = slices.Replace(m.areas, i, j, parts...)
	return recount
}

// firstAreaLocked is the index of the first area that ends after va.
func (m *Mem) firstAreaLocked(va uint64) int {
	return sort.Search(len(m.areas), func(i int) bool { return m.areas[i].end > va })
}

// areaPartsLocked is a copy of what the areas have inside [lo, hi), cut at
// its edges.
func (m *Mem) areaPartsLocked(lo, hi uint64) []area {
	var parts []area
	for i := m.firstAreaLocked(lo); i < len(m.areas) && m.areas[i].start < hi; i++ {
		a := m.areas[i]
		parts = append(parts, a.slice(max(a.start, lo), min(a.end, hi)))
	}
	return parts
}

// changeAreasLocked applies set to the areas inside [lo, hi), splitting at
// the edges.
func (m *Mem) changeAreasLocked(lo, hi uint64, set func(*area)) {
	parts := m.areaPartsLocked(lo, hi)
	for i := range parts {
		set(&parts[i])
	}
	m.replaceAreasLocked(lo, hi, parts...)
}

func appendMerged(parts []area, a area) []area {
	if last := len(parts) - 1; last >= 0 && parts[last].joins(a) {
		parts[last].end = a.end
		return parts
	}
	return append(parts, a)
}

// joins says whether b starts where a ends and the two are anonymous memory
// alike in everything else (an anonymous area's off means nothing).
func (a area) joins(b area) bool {
	if a.end != b.start || a.file != nil || b.file != nil || a.shm != nil || b.shm != nil {
		return false
	}
	a.start, a.end, a.off = 0, 0, 0
	b.start, b.end, b.off = 0, 0, 0
	return a == b
}

// mayHold says whether holdAreasLocked counts anything for a.
func (a area) mayHold() bool { return a.shm != nil || a.file != nil }
