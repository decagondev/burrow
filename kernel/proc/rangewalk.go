package proc

// rangewalk.go - walks of an address range that cost what is mapped in it,
// not its size (W44-S03): .NET reserves hundreds of GiB and HotSpot its
// heap and class space with PROT_NONE, then commits, decommits and unmaps
// pieces of them, and a walk of every page address of a 256 GiB range is
// 64 million map lookups. Areas are sorted and disjoint (area.go); backed
// pages are a map, walked by key when the range has more pages than the map.
// Every function here wants m.mu held and never changes m.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S03).

import "sort"

// pagesIn is every backed page in [lo, hi), in ascending order.
func (m *Mem) pagesIn(lo, hi uint64) []uint64 {
	if hi > UserTop || hi < lo {
		hi = UserTop
	}
	lo = pageDown(lo)
	if lo >= hi {
		return nil
	}
	var out []uint64
	if (hi-lo)/PageSize <= uint64(len(m.pages)) {
		for p := lo; p < hi; p += PageSize {
			if _, ok := m.pages[p]; ok {
				out = append(out, p)
			}
		}
		return out
	}
	for p := range m.pages {
		if p >= lo && p < hi {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// coveredLocked: every page of [lo, hi) is in an area or backed; an area
// is stepped over whole.
func (m *Mem) coveredLocked(lo, hi uint64) bool {
	if hi > UserTop || hi < lo {
		return false
	}
	for p := pageDown(lo); p < hi; {
		if a, in := m.areaAt(p); in {
			p = a.end
			continue
		}
		if _, ok := m.pages[p]; !ok {
			return false
		}
		p += PageSize
	}
	return true
}

// emptyLocked: no area and no backed page in [lo, hi).
func (m *Mem) emptyLocked(lo, hi uint64) bool {
	if hi > UserTop || hi < lo {
		return false
	}
	i := sort.Search(len(m.areas), func(i int) bool { return m.areas[i].end > lo })
	if i < len(m.areas) && m.areas[i].start < hi {
		return false
	}
	return len(m.pagesIn(lo, hi)) == 0
}
