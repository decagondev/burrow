package display

// wires.go - how a monitor is asked for its EDID: over the two wires every
// plug has for it (GMBUS: HDMI, DVI, VGA), or in packets beside the picture
// (DisplayPort's AUX channel, which carries the same questions).

import (
	"time"

	"burrow/kernel/drm"
)

const (
	edidAddress = 0x50
	wireWait    = 50 * time.Millisecond
	pollNap     = 20 * time.Microsecond
)

// The two wires (GMBUS0 to 4, in the board's half of the chip).
const (
	regBusPlug   = 0xC5100
	regBusOrder  = 0xC5104
	regBusState  = 0xC5108
	regBusData   = 0xC510C
	orderClear   = 1 << 31
	orderReady   = 1 << 30
	orderWait    = 1 << 25
	orderIndex   = 2 << 25
	orderStop    = 4 << 25
	orderCount   = 16
	orderAt      = 8
	orderRead    = 1
	busPhase     = 1 << 14
	busReady     = 1 << 11
	busRefused   = 1 << 10
	busActive    = 1 << 9
	plugVGA      = 2
	wireRetries  = 2
	bytesPerWord = 4
	segBlocks    = 2
)

// plugs are the numbers a port's wires may have: one of the boards of
// Haswell's and Skylake's time, or of Coffee Lake's.
var plugs = map[Port][]uint32{1: {5, 1}, 2: {4, 2}, 3: {6, 4}}

// nap waits without giving the processor away for long.
func nap(d time.Duration) { time.Sleep(d) }

// until waits for a bit of off, or for stop's.
func (s *Screen) until(off, bits, stop uint32) bool {
	for end := drm.Now() + wireWait; ; nap(pollNap) {
		v := s.r.R32(off)
		if v&stop != 0 {
			return false
		}
		if v&bits != 0 {
			return true
		}
		if drm.Now() > end {
			return false
		}
	}
}

func (s *Screen) readEDID() []byte {
	p := &s.pipes[0]
	if p.link == linkDP || p.link == linkPanel {
		return edidOf(func(off int, b []byte) bool { return s.auxRead(p.port, off, b) })
	}
	nums := plugs[p.port]
	if p.link == linkVGA {
		nums = []uint32{plugVGA}
	}
	for _, n := range nums {
		e := edidOf(func(off int, b []byte) bool { return s.wireRead(n, off, b) })
		if len(e) > 0 && (len(nums) == 1 || len(edidClocks(e, p.mode)) > 0 || n == nums[len(nums)-1]) {
			return e
		}
	}
	return nil
}

// wireRead is b from byte off on, which starts a block.
func (s *Screen) wireRead(plug uint32, off int, b []byte) bool {
	if off >= segBlocks*edidBlock {
		return false // needs the segment wire write; no monitor here has so much
	}
	for range wireRetries { // some answer only when asked again
		if s.wireTry(plug, off, b) {
			return true
		}
	}
	return false
}

func (s *Screen) wireTry(plug uint32, off int, b []byte) bool {
	s.r.W32(regBusPlug, plug)
	s.r.W32(regBusOrder, orderReady|orderWait|orderIndex|uint32(len(b))<<orderCount|uint32(off)<<orderAt|edidAddress<<1|orderRead)
	ok := true
	for i := 0; i < len(b) && ok; i += bytesPerWord {
		if ok = s.until(regBusState, busReady, busRefused); ok {
			v := s.r.R32(regBusData)
			for j := 0; j < bytesPerWord && i+j < len(b); j++ {
				b[i+j] = byte(v >> (8 * j))
			}
		}
	}
	if ok {
		ok = s.until(regBusState, busPhase, busRefused)
	}
	if ok {
		s.r.W32(regBusOrder, orderStop|orderReady)
	}
	for end := drm.Now() + wireWait; s.r.R32(regBusState)&busActive != 0 && drm.Now() < end; {
		nap(pollNap)
	}
	if !ok { // also what forgets the refusal
		s.r.W32(regBusOrder, orderClear)
		s.r.W32(regBusOrder, 0)
	}
	s.r.W32(regBusPlug, 0)
	return ok
}
