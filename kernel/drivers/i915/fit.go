package i915

// fit.go - where buffers go when the driver has to say (Haswell): all
// programs' are in one set of addresses. A buffer stays where it is, since
// the commands that name it then need no change; when there is no room left,
// those that nobody uses at the moment go.

import (
	"syscall"

	"burrow/kernel/drm"
)

// lowestPlace keeps programs off the first addresses: 0 means "none yet" to
// them, some parts of the chip cannot count below 256 KiB, and gputest has
// its pages there.
const lowestPlace = 16 << 20

// settle gives o a place at a multiple of align, at hint if that is free.
// keep are the buffers that must stay. g.placeMu is held.
func (r *room) settle(o *drm.Object, hint, align uint64, keep map[*drm.Object]bool) (uint64, error) {
	align = max(align, pageBytes)
	for _, p := range boOf(o).places {
		if p.r != r {
			continue
		}
		if p.va%align == 0 {
			return p.va, nil
		}
		if err := p.take(); err != nil {
			return 0, err
		}
		break
	}
	n := uint64(o.Bytes)
	if hint%align == 0 && r.free(hint, n) {
		return hint, r.put(o, hint)
	}
	va, ok := r.gap(n, align)
	if !ok {
		r.evict(keep)
		if va, ok = r.gap(n, align); !ok {
			return 0, r.crowded(keep)
		}
	}
	r.next = va + n
	return va, r.put(o, va)
}

// free says whether nobody is at va.
func (r *room) free(va, n uint64) bool {
	if va < lowestPlace || va >= r.g.size() || n > r.g.size()-va {
		return false
	}
	i := r.from(va)
	return i == len(r.placed) || r.placed[i].va >= va+n
}

// gap finds n free bytes, after the last place given and then from the
// start.
func (r *room) gap(n, align uint64) (uint64, bool) {
	for _, start := range [...]uint64{r.next, lowestPlace} {
		va := (max(start, lowestPlace) + align - 1) &^ (align - 1)
		for i := r.from(va); ; i++ {
			if r.free(va, n) {
				return va, true
			}
			if i >= len(r.placed) {
				break
			}
			va = (r.placed[i].va + r.placed[i].n + align - 1) &^ (align - 1)
		}
	}
	return 0, false
}

// evict takes every place that no work uses.
func (r *room) evict(keep map[*drm.Object]bool) {
	for _, p := range append([]*place(nil), r.placed...) {
		if !keep[p.o] {
			p.take() // errUsed: it stays
		}
	}
}

// crowded is why there is no room: others' work, which ends, or this one's
// own size.
func (r *room) crowded(keep map[*drm.Object]bool) error {
	for _, p := range r.placed {
		if !keep[p.o] {
			if f := p.o.Resv.Fences(true); !drm.Over(f) {
				return errUsed{f}
			}
		}
	}
	return syscall.ENOSPC
}
