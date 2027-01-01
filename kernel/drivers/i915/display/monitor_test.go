package display

import (
	"bytes"
	"testing"

	"burrow/kernel/drm"
)

// monitor is an EDID of two blocks: a full HD screen with sound.
func monitor(name string, sound bool) []byte {
	b := make([]byte, 2*edidBlock)
	copy(b, edidHead[:])
	b[edidSizeCm], b[edidSizeCm+1], b[edidMore] = 60, 34, 1
	copy(b[edidTimings:], []byte{0x02, 0x3A, 0x80, 0x18, 0x71, 0x38, 0x2D, 0x40, 0x58, 0x2C, 0x45, 0, 0x58, 0x54, 0x21, 0, 0, 0x1E})
	copy(b[edidTimings+edidTiming:], append([]byte{0, 0, 0, edidName, 0}, name+"\n            "...)[:edidTiming])
	c := b[edidBlock:]
	copy(c, []byte{blockCTA, 3, 14, 0, 0x41, 0x90, 0x23, 0x09, 0x07, 0x07, 0x83, 0x01, 0, 0})
	if sound {
		c[3] = ctaBasic
	} else {
		copy(c[6:], []byte{0xA3, 0, 0, 0})
	}
	for _, b := range [][]byte{b[:edidBlock], c} {
		for _, v := range b[:edidSum] {
			b[edidSum] -= v
		}
	}
	return b
}

func TestEDID(t *testing.T) {
	e := monitor("Burrow 27", true)
	for name, l := range map[string]link{"HDMI": linkHDMI, "VGA": linkVGA, "DisplayPort": linkDP, "panel": linkPanel} {
		for _, gen := range []Generation{Haswell, Gen9} {
			port := Port(2)
			if l == linkPanel {
				port = 0
			}
			s, _, _ := take(t, gen, l, port, func(f *fakeChip) {
				f.edid, f.plug, f.refuse, f.defers = e, 4, 1, 2
				if l == linkVGA {
					f.plug = plugVGA
				}
				f.auxPort = regAuxBoard + auxStep
				if gen == Gen9 || l == linkPanel {
					f.auxPort = regAuxA + uint32(port)*auxStep
				}
			})
			if l == linkPanel && gen == Haswell {
				continue // the made-up board wants the second clock
			}
			if !bytes.Equal(s.edid, e) {
				t.Errorf("%s, %d: read %d bytes", name, gen, len(s.edid))
				continue
			}
			if m := s.Monitor(); m.Mm != [2]uint32{600, 340} || m.Modes[0].Hdisplay != 1920 {
				t.Errorf("%s: %v", name, m)
			}
		}
	}
	m := drm.ModeInfo{Hdisplay: 1920, Vdisplay: 1080}
	if c := edidClocks(e, m); len(c) != 1 || c[0] != 148500 {
		t.Errorf("clocks %v", c)
	}
	bad := bytes.Clone(e)
	bad[200]++ // its second block is damaged
	got := edidOf(func(off int, p []byte) bool { copy(p, bad[off:]); return true })
	if len(got) != edidBlock || !blockOK(got, 0) || got[edidMore] != 0 {
		t.Errorf("a damaged block: %d bytes", len(got))
	}
}

// TestClock: the monitor's own number for a clock that was measured.
func TestClock(t *testing.T) {
	p := pipe{src: [2]int{1920, 1080}, mode: drm.ModeInfo{Hdisplay: 1920, Vdisplay: 1080, Htotal: 2200, Vtotal: 1125}}
	if m := p.timing(16668000, monitor("x", true)); m.Clock != 148500 || m.Vrefresh != 60 {
		t.Errorf("%d kHz, %d Hz", m.Clock, m.Vrefresh)
	}
	if m := p.timing(20000000, monitor("x", true)); m.Clock != 123750 || m.Vrefresh != 50 {
		t.Errorf("%d kHz, %d Hz", m.Clock, m.Vrefresh)
	}
	p.src = [2]int{1280, 720}
	if m := p.timing(16668000, nil); m.Hdisplay != 1280 || m.Vrefresh != 60 {
		t.Errorf("scaled: %v", m)
	}
}

func TestSound(t *testing.T) {
	with := func(l link, sound bool) (*Screen, *fakeChip) {
		s, f, _ := take(t, Haswell, l, 2, func(f *fakeChip) {
			f.edid, f.plug, f.auxPort = monitor("Burrow 27", sound), 4, regAuxBoard+auxStep
			f.reg[regSoundSet] = setByHand | setNumber | 3<<setClockShift
			f.reg[regSoundPins] = pinTold
		})
		s.mode.Clock = 148500
		return s, f
	}
	s, f := with(linkHDMI, true)
	m, port, dp, err := s.OpenSound()
	if err != nil || port != 2 || dp || m.Name != "Burrow 27" || len(m.Formats) != 1 || m.Speakers != 1 {
		t.Errorf("%+v on %v: %v", m, port, err)
	}
	if f.reg[regPowerOurs]&powerAsk == 0 || f.reg[regSoundPins] != pinOut || f.reg[regSoundSet] != setNumber|9<<setClockShift {
		t.Errorf("pins %#x, set %#x", f.reg[regSoundPins], f.reg[regSoundSet])
	}
	s, f = with(linkDP, true)
	if _, _, dp, err := s.OpenSound(); err != nil || !dp || f.reg[regSoundSet] != setByPort {
		t.Errorf("DisplayPort: %v, set %#x", err, f.reg[regSoundSet])
	}
	for l, want := range map[link]error{linkDVI: errDVI, linkVGA: errNoCable} {
		s, f := with(l, true)
		s.edid = monitor("x", true)
		if _, _, _, err := s.OpenSound(); err != want || f.reg[regSoundPins] != pinTold {
			t.Errorf("%s: %v", linkNames[l], err)
		}
	}
	if s, _ := with(linkHDMI, false); true {
		if _, _, _, err := s.OpenSound(); err != errNoSpeak {
			t.Errorf("without speakers: %v", err)
		}
	}
}
