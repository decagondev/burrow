// audiochoose.go picks how an audio function is used (W60-S06): the
// alternate setting that plays and the one that records, their rate, and
// the units between the stream and the speakers or the microphone, whose
// switches the driver sets (audioctl.go). The mixer behind /dev/dsp works
// with 48000 Hz, 16-bit stereo, so what is nearest to that wins. Pure.
package usb

import "cmp"

const (
	wantedRate   = 48000
	mostChannels = 32
)

// choose is the best setting that plays (out) or records, nil if none.
func (f *audioFunction) choose(out bool) *audioSetting {
	var best *audioSetting
	for i := range f.settings {
		s := &f.settings[i]
		if s.out() != out || s.channels > mostChannels || f.path(s) == nil {
			continue
		}
		if best == nil || s.better(best) {
			best = s
		}
	}
	return best
}

func (s *audioSetting) better(than *audioSetting) bool {
	rank := func(s *audioSetting) (rate, channels, bytes int) {
		if len(s.rates) > 0 && s.rate() != wantedRate {
			rate = -1
		}
		channels = -s.channels
		if s.out() && s.channels == 1 {
			channels = -mostChannels - 1
		}
		return rate, channels, -s.bytes
	}
	r1, c1, b1 := rank(s)
	r2, c2, b2 := rank(than)
	return cmp.Or(cmp.Compare(r1, r2), cmp.Compare(c1, c2), cmp.Compare(b1, b2)) > 0
}

// rate is the one of a 1.0 setting's rates to use.
func (s *audioSetting) rate() int { return nearestRate(s.rates, s.ranged) }

// nearestRate is 48000 if it is there, else the lowest above, else the
// highest. ranged: rates is pairs of a lowest and a highest.
func nearestRate(rates []int, ranged bool) int {
	best := 0
	for i := range rates {
		r := rates[i]
		if ranged && i%2 == 0 && i+1 < len(rates) && r <= wantedRate && wantedRate <= rates[i+1] {
			return wantedRate
		}
		if best == 0 || best < wantedRate && r > best || r >= wantedRate && r < best {
			best = r
		}
	}
	return best
}

// path is the units a setting's sound goes through, from the speakers back
// to its terminal, or from its terminal back to the microphone; both ends
// too. nil: there is no way.
func (f *audioFunction) path(s *audioSetting) []uint8 {
	if !s.out() {
		for _, high := range []uint16{terminalInput, terminalBoth, 0} { // 0: whatever there is
			if p := f.back(s.terminal, func(_ uint8, u audioUnit) bool {
				t := u.terminal >> 8
				return u.kind == unitInput && t != terminalUSB && (high == 0 || t == high)
			}); p != nil {
				return p
			}
		}
		return nil
	}
	var best []uint8
	for id := range f.units {
		if u := f.units[id]; u.kind != unitOutput || u.terminal>>8 == terminalUSB {
			continue
		}
		p := f.back(id, func(id uint8, _ audioUnit) bool { return id == s.terminal })
		if p != nil && (best == nil || len(p) < len(best) || len(p) == len(best) && id < best[0]) {
			best = p
		}
	}
	return best
}

// back walks from unit id against the sound until a unit is end. It looks at
// each unit once, however a device ties them together.
func (f *audioFunction) back(id uint8, end func(uint8, audioUnit) bool) []uint8 {
	return f.backFrom(id, end, map[uint8]bool{})
}

func (f *audioFunction) backFrom(id uint8, end func(uint8, audioUnit) bool, seen map[uint8]bool) []uint8 {
	u, ok := f.units[id]
	if !ok || seen[id] {
		return nil
	}
	seen[id] = true
	if end(id, u) {
		return []uint8{id}
	}
	for _, from := range u.sources {
		if p := f.backFrom(from, end, seen); p != nil {
			return append([]uint8{id}, p...)
		}
	}
	return nil
}

// clockOf is the clock source of a 2.0 setting's terminal, and the clock
// selectors on the way with the pin (from 1) to take; 0 if there is none.
func (f *audioFunction) clockOf(s *audioSetting) (source uint8, selectors map[uint8]uint8) {
	p := f.back(f.units[s.terminal].clock, func(_ uint8, u audioUnit) bool { return u.kind == unitClock })
	if p == nil {
		return 0, nil
	}
	return p[len(p)-1], f.pins(p, unitClockSelector)
}

// pins is, for each selector of that kind on a path, the pin the path takes.
func (f *audioFunction) pins(path []uint8, kind unitKind) map[uint8]uint8 {
	out := map[uint8]uint8{}
	for i, id := range path[:len(path)-1] {
		if u := f.units[id]; u.kind == kind {
			for pin, from := range u.sources {
				if from == path[i+1] {
					out[id] = uint8(pin + 1)
					break
				}
			}
		}
	}
	return out
}
