package i915

// params.go - what the chip is and can do, as programs ask (Linux's
// i915_getparam.c and i915_query.c). A program gets the same answers here
// as on Linux on the same chip, but for what this driver does not do.

import (
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

// The questions of GETPARAM.
const (
	askChip             = 4
	askFences           = 6
	askOverlay          = 7
	askVideo            = 10
	askCopy             = 11
	askSharedCache      = 17
	askOwnAddresses     = 18
	askSemaphores       = 20
	askVideoEnhance     = 22
	askSecure           = 23
	askPinned           = 24
	askWriteThrough     = 27
	askChecker          = 28
	askVideo2           = 31
	askRevision         = 32
	askSubslices        = 33
	askUnits            = 34
	askReset            = 35
	askStreamer         = 36
	askPooled           = 38
	askUnitsInPool      = 39
	askMapVersion       = 40
	askScheduler        = 41
	askVideoFirmware    = 42
	askSliceMask        = 46
	askSubsliceMask     = 47
	askIsolation        = 50
	askTicks            = 51
	askApertureCoherent = 52

	allOwnAddresses = 2 // each context has its own
	resetsEngines   = 2
	mapsByOffset    = 4
	checkerVersion  = 10
)

// answers are those that are the same on every chip this driver knows. The
// ones are requests and flags that are there.
var answers = map[int32]int32{
	5: 1, 8: 1, 9: 1, 12: 1, 13: 1, 15: 1, 16: 1, 19: 1, 21: 1, 25: 1, 26: 1, 29: 1, 30: 1, 37: 1, 43: 1, 44: 1, 45: 1, 48: 1, 49: 1, 56: 1,
	askFences: 0, askOverlay: 0, askVideo: 0, askCopy: 0, askSemaphores: 0, askVideoEnhance: 0, askSecure: 0, askPinned: 1, askWriteThrough: 0,
	askVideo2: 0, askStreamer: 0, askPooled: 0, askUnitsInPool: 0, askScheduler: 0, askVideoFirmware: 0,
	askSharedCache: 1, askOwnAddresses: allOwnAddresses, askChecker: checkerVersion, askReset: resetsEngines,
	askMapVersion: mapsByOffset, askIsolation: 1 << classRender, askApertureCoherent: 1,
}

func (s *session) getparam(_ *drm.Client, q *getparam, u devfs.Caller) error {
	g := s.g
	v, known := answers[q.Param]
	switch q.Param {
	case askChip:
		v = int32(g.opts.ID)
	case askRevision:
		v = int32(g.opts.Revision)
	case askSubslices:
		v = int32(g.Shape.subslices())
	case askUnits:
		v = int32(g.Shape.Total())
	case askSliceMask:
		v = int32(g.Shape.Slices)
	case askSubsliceMask:
		v = int32(g.Shape.Subslices)
	case askTicks:
		v = int32(g.ticks)
	default:
		if !known {
			return syscall.EINVAL
		}
	}
	return u.Out(q.Value, le.AppendUint32(nil, uint32(v)))
}

// ticks is how fast regTime counts.
func ticks(r Regs) uint32 {
	src := r.R32(regTimeSource)
	if src&timeDivided == 0 {
		return timeCrystal >> (timeShiftLength - src>>timeShift&timeShiftMask)
	}
	d := r.R32(regTimeDivider)
	return (d&timeWholeMask+1)*1e6 + 1e6/(d>>timeFracShift&timeFracMask+1)
}

// readRegister is for the one register programs may read, the time.
func (s *session) readRegister(_ *drm.Client, q *readRegister, _ devfs.Caller) error {
	const halves = 1
	if q.Offset&^halves != regTime {
		return syscall.EINVAL
	}
	s.g.clock.rouse()
	r := s.g.regs
	for hi := r.R32(regTime + 4); ; {
		lo, again := r.R32(regTime), r.R32(regTime+4)
		if again == hi {
			q.Value = uint64(hi)<<32 | uint64(lo)
			return nil
		}
		hi = again
	}
}

const (
	queryTopology = 1
	queryEngines  = 2
	maxQueries    = 64
)

// query answers several questions; each has an error of its own.
func (s *session) query(_ *drm.Client, q *query, u devfs.Caller) error {
	if q.Flags != 0 {
		return syscall.EINVAL
	}
	const each, lengthAt = 24, 8
	items, err := drm.InSlice[queryItem](u, q.Items, q.Count, maxQueries)
	if err != nil {
		return err
	}
	for i, x := range items {
		var said []byte
		switch x.ID {
		case queryTopology:
			said = s.g.Shape.topology()
		case queryEngines:
			said = enginesInfo()
		}
		n := int32(len(said))
		switch {
		case said == nil || x.Flags != 0 || x.Length != 0 && x.Length < n:
			n = -int32(syscall.EINVAL)
		case x.Length != 0:
			if u.Out(x.Data, said) != nil {
				n = -int32(syscall.EFAULT)
			}
		}
		if err := u.Out(q.Items+uint64(i)*each+lengthAt, le.AppendUint32(nil, uint32(n))); err != nil {
			return err
		}
	}
	return nil
}

// topology is a struct drm_i915_query_topology_info: which slices,
// subslices and units there are, as bytes of bits.
func (s Shape) topology() []byte {
	const subslicesAt, unitsAt = 1, 1 + maxSlices
	var b []byte
	for _, v := range [...]uint16{0, maxSlices, maxSubslices, maxUnits, subslicesAt, 1, unitsAt, 1} {
		b = le.AppendUint16(b, v)
	}
	b = append(b, byte(s.Slices))
	for i := range maxSlices {
		b = append(b, byte(s.Subslices*(s.Slices>>i&1)))
	}
	for i := range maxSlices {
		for j := range maxSubslices {
			b = append(b, byte(s.Units[i][j]))
		}
	}
	return b
}

// enginesInfo is a struct drm_i915_query_engine_info of the render engine.
func enginesInfo() []byte {
	const head, each, hasLogical = 16, 56, 1
	b := make([]byte, head+each)
	le.PutUint32(b, 1)
	le.PutUint16(b[head:], classRender)
	le.PutUint64(b[head+8:], hasLogical)
	return b
}
