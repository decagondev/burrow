package display

// audio.go - sound in the monitor's cable. The samples come from a codec of
// Intel's behind an HD Audio controller (drivers/hda), which is asleep
// until the chip's power is on, and the chip puts them between the rows of
// the picture. Here: the power, and the chip's half (Linux's intel_audio.c,
// hsw_audio_codec_enable).

import (
	"errors"
	"time"
)

const (
	regSoundSet   = 0x65000 // HSW_AUD_CONFIG_A
	regSoundMark  = 0x65028 // HSW_AUD_M_CTS_ENABLE_A
	regSoundPins  = 0x650C0 // HSW_AUD_PIN_ELD_CP_VLD, four bits a timing
	regSoundWake  = 0x65F10 // HSW_AUD_CHICKENBIT
	soundStep     = 0x100
	soundWake     = 1 << 15
	pinOut        = 1 << 2
	pinTold       = 1 << 0
	pinBits       = 4
	setByPort     = 1 << 29 // reckoned for DisplayPort
	setByHand     = 1 << 28
	setNumber     = 0xFF<<20 | 0xFFF<<4
	setClockShift = 16
	setClockMask  = 15
	markIndex     = 1 << 21
	markByHand    = 1 << 20
	powerWait     = 20 * time.Millisecond
	wakeNap       = time.Millisecond
)

// soundClocks are the pixel clocks, in kHz, the chip knows the numbers for;
// it reckons with the second for any other.
var soundClocks = []uint32{25175, 25200, 27000, 27027, 54000, 54054, 74176, 74250, 148352, 148500}

var (
	errNoCable  = errors.New("this cable carries no sound")
	errDVI      = errors.New("the firmware drives the monitor as one without sound (DVI)")
	errNoSpeak  = errors.New("the monitor says it has no sound")
	errNoPower  = errors.New("the chip's audio part gets no power")
	errManyEnds = errors.New("several monitors share the port")
)

// OpenSound readies the chip for sound to the monitor and says what that
// can play. The codec can be found from then on.
func (s *Screen) OpenSound() (Sound, Port, bool, error) {
	p := &s.pipes[0]
	dp := p.link == linkDP
	m, ok := soundOf(s.edid)
	switch {
	case p.link == linkVGA || p.link == linkPanel:
		return m, p.port, dp, errNoCable
	case p.link == linkDPMulti:
		return m, p.port, dp, errManyEnds
	case !ok:
		return m, p.port, dp, errNoSpeak
	case p.link == linkDVI:
		return m, p.port, dp, errDVI
	case !s.power():
		return m, p.port, dp, errNoPower
	}
	s.edit(regSoundPins, 0, pinOut<<(pinBits*p.trans))
	nap(s.period)
	s.edit(regSoundPins, pinTold<<(pinBits*p.trans), 0)
	set := regSoundSet + uint32(p.trans)*soundStep
	if dp {
		s.edit(set, setByHand|setNumber|setClockMask<<setClockShift, setByPort)
		return m, p.port, dp, nil
	}
	clock := uint32(1)
	for i, khz := range soundClocks {
		if khz == s.mode.Clock {
			clock = uint32(i)
		}
	}
	s.edit(set, setByPort|setByHand|setClockMask<<setClockShift, clock<<setClockShift)
	s.edit(regSoundMark+uint32(p.trans)*soundStep, markIndex|markByHand, 0)
	return m, p.port, dp, nil
}

// WakeCodec keeps the codec answering while its controller is started; on
// Haswell the power is enough.
func (s *Screen) WakeCodec(on bool) {
	if s.gen != Gen9 {
		return
	}
	s.edit(regSoundWake, soundWake, 0)
	nap(wakeNap)
	if on {
		s.edit(regSoundWake, 0, soundWake)
		nap(wakeNap)
	}
}

// power asks for the part with the sound in it, in the driver's own name,
// so that it stays whatever the firmware asked for.
func (s *Screen) power() bool {
	s.edit(regPowerOurs, 0, powerAsk)
	for end := time.Now().Add(powerWait); s.r.R32(regPowerOurs)&powerOn == 0; nap(pollNap) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

func (s *Screen) edit(off, clear, set uint32) { s.r.W32(off, s.r.R32(off)&^clear|set) }
