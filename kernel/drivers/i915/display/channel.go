package display

// channel.go - DisplayPort's side channel: packets of up to 16 bytes, here with
// the questions of the two wires in them (DisplayPort 1.2, 2.7). Linux's
// intel_dp_aux.c.

import "time"

const (
	regAuxA      = 0x64010 // DPA_AUX_CH_CTL; on Gen9 the others follow
	regAuxBoard  = 0xE4110 // Haswell's B and on are in the board's half
	auxStep      = 0x100
	auxData      = 4 // five registers behind the control
	auxBusy      = 1 << 31
	auxDone      = 1 << 30
	auxLate      = 1 << 28
	auxBad       = 1 << 25
	auxWaitMost  = 3 << 26
	auxSize      = 20
	auxSizeMask  = 0x1F
	auxPrecharge = 3 << 16
	auxPulses    = (18-1)<<5 | (32 - 1)
	auxClockA    = 225 // 450 MHz, halved to 2 MHz
	auxTries     = 5
	auxDefers    = 32
	auxPacket    = 16

	askWrite   = 0
	askRead    = 1
	askGoOn    = 4    // the same talk goes on
	answerMask = 0xF0 // 0: taken
	answerBusy = 0x20 | 0x80
	auxPause   = 400 * time.Microsecond
)

// auxClocks are tried in turn: Linux found two that some boards need.
var auxClocks = []uint32{63, 72}

// auxCtl is the channel's register and what it is told, without a size.
func (s *Screen) auxCtl(p Port) (reg uint32, tell []uint32) {
	const common = auxBusy | auxDone | auxLate | auxBad
	if s.gen == Gen9 {
		return regAuxA + uint32(p)*auxStep, []uint32{common | auxWaitMost | auxPulses}
	}
	if p == 0 {
		return regAuxA, []uint32{common | auxPrecharge | auxClockA}
	}
	for _, c := range auxClocks {
		tell = append(tell, common|auxPrecharge|c)
	}
	return regAuxBoard + uint32(p-1)*auxStep, tell
}

// auxSend sends m and is the answer; nil: there was none.
func (s *Screen) auxSend(p Port, m []byte) []byte {
	reg, tell := s.auxCtl(p)
	for _, t := range tell {
		for range auxTries {
			for i := 0; i < len(m); i += 4 {
				var v uint32
				for j := range 4 {
					if i+j < len(m) {
						v |= uint32(m[i+j]) << (24 - 8*j)
					}
				}
				s.r.W32(reg+auxData+uint32(i), v)
			}
			s.r.W32(reg, t|uint32(len(m))<<auxSize)
			s.until(reg, auxDone|auxLate|auxBad, 0)
			st := s.r.R32(reg)
			s.r.W32(reg, st&^auxBusy|auxDone|auxLate|auxBad)
			if st&auxBusy != 0 || st&(auxLate|auxBad) != 0 || st&auxDone == 0 {
				nap(auxPause)
				continue
			}
			n := int(st >> auxSize & auxSizeMask)
			if n == 0 || n > auxPacket+1 {
				continue
			}
			out := make([]byte, n)
			for i := range out {
				out[i] = byte(s.r.R32(reg+auxData+uint32(i&^3)) >> (24 - 8*(i&3)))
			}
			return out
		}
	}
	return nil
}

// auxAsk is one packet of the talk with the EDID: n bytes wanted, or data
// to write.
func (s *Screen) auxAsk(p Port, kind byte, data []byte, n int) ([]byte, bool) {
	m := []byte{kind << 4, 0, edidAddress}
	if n > 0 {
		m = append(m, byte(n-1))
	} else if len(data) > 0 {
		m = append(append(m, byte(len(data)-1)), data...)
	}
	for range auxDefers {
		a := s.auxSend(p, m)
		switch {
		case a == nil:
			return nil, false
		case a[0]&answerBusy != 0:
			nap(auxPause)
		case a[0]&answerMask != 0:
			return nil, false
		default:
			return a[1:], true
		}
	}
	return nil, false
}

func (s *Screen) auxRead(p Port, off int, b []byte) bool {
	if off >= segBlocks*edidBlock {
		return false
	}
	if _, ok := s.auxAsk(p, askWrite|askGoOn, []byte{byte(off)}, 0); !ok {
		return false
	}
	for got := 0; got < len(b); {
		a, ok := s.auxAsk(p, askRead|askGoOn, nil, min(auxPacket, len(b)-got))
		if !ok || len(a) == 0 {
			return false
		}
		got += copy(b[got:], a)
	}
	s.auxAsk(p, askRead, nil, 0) // the talk is over
	return true
}
