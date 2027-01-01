package i915

// shape.go - how much of the chip there is: Intel sells one design with
// slices, subslices and execution units left out, and fuses say which.

import (
	"fmt"
	"math/bits"
)

const (
	maxSlices    = 3
	maxSubslices = 4
	maxUnits     = 8 // execution units in a subslice
)

// Shape is which parts are there, as masks.
type Shape struct {
	Slices    uint32
	Subslices uint32 // of every slice
	Units     [maxSlices][maxSubslices]uint32
	most      most
}

// most is how many of each part the design has room for.
type most struct{ slices, subslices, units int }

func readShape(r Regs) Shape {
	fuse := r.R32(regFuse2)
	s := Shape{most: most{maxSlices, maxSubslices, maxUnits}, Slices: fuse >> fuseSliceShift & fuseSliceMask,
		Subslices: ^(fuse >> fuseSubsliceOff) & fuseSubsliceMask & (1<<maxSubslices - 1)}
	for i := range maxSlices {
		if s.Slices>>i&1 == 0 {
			continue
		}
		off := r.R32(regEUDisable + uint32(i)*4)
		for j := range maxSubslices {
			if s.Subslices>>j&1 != 0 {
				s.Units[i][j] = ^(off >> (j * maxUnits)) & (1<<maxUnits - 1)
			}
		}
	}
	return s
}

func (s Shape) subslices() int { return bits.OnesCount32(s.Slices) * bits.OnesCount32(s.Subslices) }

// Total is the count of execution units.
func (s Shape) Total() int {
	n := 0
	for _, sl := range s.Units {
		for _, u := range sl {
			n += bits.OnesCount32(u)
		}
	}
	return n
}

// perSubslice is the units a subslice has, when none of its own is missing.
func (s Shape) perSubslice() int {
	n := s.subslices()
	if n == 0 {
		return 0
	}
	return (s.Total() + n - 1) / n
}

// power is the register that asks for all of it: after a rest the chip may
// otherwise come back with a part switched off.
func (s Shape) power() uint32 {
	const (
		enable       = 1 << 31
		sliceEnable  = 1 << 18
		slicesShift  = 15
		unitMaxShift = 4
		needPairs    = 2
	)
	var v uint32
	if n := bits.OnesCount32(s.Slices); n > 1 {
		v |= enable | sliceEnable | uint32(n)<<slicesShift
	}
	if s.perSubslice() > needPairs {
		v |= enable | maxUnits | maxUnits<<unitMaxShift
	}
	return v
}

func (s Shape) String() string {
	return fmt.Sprintf("%d execution units in %d subslices", s.Total(), s.subslices())
}
