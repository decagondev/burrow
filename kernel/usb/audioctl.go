// audioctl.go sets an audio function's switches (W60-S06): mutes off,
// levels where they can be heard, selectors to the microphone, clocks and
// rates. The programs' own levels are /dev/mixer's, so the device's are set
// once. A device may refuse any of it and still play, so only a rate that
// cannot be set is an error. Audio 1.0 §5.2, 2.0 §5.2.
package usb

import (
	"encoding/binary"
	"fmt"
)

// Requests and control selectors.
const (
	audioCur    = 0x01 // 1.0: SET_CUR, and GET_CUR with audioGet
	audioRange  = 0x02 // 2.0
	audioGet    = 0x80
	audioGetMin = 0x82 // 1.0
	audioGetMax = 0x83

	selMute     = 0x01 // of a feature unit
	selVolume   = 0x02
	selSelector = 0x01 // of a 2.0 selector or clock selector
	selRate     = 0x01 // of a 2.0 clock, a 1.0 endpoint

	decibel   = 256 // a level's unit is 1/256 dB
	quietest  = 20  // dB below its loudest that speakers may start at
	mostRange = 32  // rates a 2.0 clock is asked for
)

// audioDevice is an audio function on its device.
type audioDevice struct {
	IsoDevice
	f audioFunction
}

// ask reads n bytes of a unit's control.
func (a *audioDevice) ask(req, sel, ch, unit uint8, n int) ([]byte, error) {
	b := make([]byte, n)
	got, err := a.Control(Setup{RequestType: DirIn | TypeClass | RecipInterface, Request: req,
		Value: uint16(sel)<<8 | uint16(ch), Index: uint16(unit)<<8 | uint16(a.f.ctl), Length: uint16(n)}, b)
	return b[:got], err
}

func (a *audioDevice) tell(sel, ch, unit uint8, b []byte) error {
	_, err := a.Control(Setup{RequestType: TypeClass | RecipInterface, Request: audioCur,
		Value: uint16(sel)<<8 | uint16(ch), Index: uint16(unit)<<8 | uint16(a.f.ctl), Length: uint16(len(b))}, b)
	return err
}

// openWay sets every unit on a setting's path so that it lets sound through.
func (a *audioDevice) openWay(s *audioSetting) {
	path := a.f.path(s)
	for unit, pin := range a.f.pins(path, unitSelector) {
		if a.f.v2 {
			a.tell(selSelector, 0, unit, []byte{pin})
		} else {
			a.tell(0, 0, unit, []byte{pin}) // 1.0's has no control selector
		}
	}
	for _, id := range path {
		for ch, can := range a.f.units[id].controls {
			if can&canMute != 0 {
				a.tell(selMute, uint8(ch), id, []byte{0})
			}
			if can&canVolume != 0 {
				a.raise(id, uint8(ch), s.out())
			}
		}
	}
}

// raise brings a level up if it is too low: a microphone's to 0 dB (or its
// loudest, if that is less), speakers' to not far below their loudest.
func (a *audioDevice) raise(unit, ch uint8, out bool) {
	lowest, loudest, ok := a.levels(unit, ch)
	if !ok || loudest <= lowest {
		return
	}
	req := uint8(audioCur | audioGet)
	if a.f.v2 {
		req = audioCur
	}
	b, err := a.ask(req, selVolume, ch, unit, 2)
	if err != nil || len(b) < 2 {
		return
	}
	want := min(loudest, max(lowest, 0))
	if out {
		want = max(lowest, loudest-quietest*decibel)
	}
	if now := int(int16(binary.LittleEndian.Uint16(b))); now < want {
		a.tell(selVolume, ch, unit, binary.LittleEndian.AppendUint16(nil, uint16(int16(want))))
	}
}

// levels is a level's lowest and highest.
func (a *audioDevice) levels(unit, ch uint8) (lowest, loudest int, ok bool) {
	var b []byte
	if a.f.v2 { // a count, then lowest, highest and step
		r, err := a.ask(audioRange, selVolume, ch, unit, 8)
		if err != nil || len(r) < 6 {
			return 0, 0, false
		}
		b = r[2:6]
	} else {
		lo, err1 := a.ask(audioGetMin, selVolume, ch, unit, 2)
		hi, err2 := a.ask(audioGetMax, selVolume, ch, unit, 2)
		if err1 != nil || err2 != nil || len(lo)+len(hi) != 4 {
			return 0, 0, false
		}
		b = append(lo, hi...)
	}
	return int(int16(binary.LittleEndian.Uint16(b))), int(int16(binary.LittleEndian.Uint16(b[2:]))), true
}

// setClock has a 2.0 setting's clock run at the best rate it has; a 1.0
// setting's rate is only chosen: startRate sets it.
func (a *audioDevice) setClock(s *audioSetting) (int, error) {
	if !a.f.v2 {
		return s.rate(), nil
	}
	clock, pins := a.f.clockOf(s)
	if clock == 0 {
		return 0, fmt.Errorf("no clock")
	}
	for unit, pin := range pins {
		a.tell(selSelector, 0, unit, []byte{pin})
	}
	rate := a.clockRate(clock)
	now, err := a.ask(audioCur, selRate, 0, clock, 4)
	if err == nil && len(now) == 4 {
		is := int(binary.LittleEndian.Uint32(now))
		if rate == 0 || is == rate { // the other direction may be running on it
			return is, nil
		}
	}
	if rate == 0 {
		return 0, fmt.Errorf("clock %d says no rate", clock)
	}
	if err := a.tell(selRate, 0, clock, binary.LittleEndian.AppendUint32(nil, uint32(rate))); err != nil {
		return 0, fmt.Errorf("%d Hz: %w", rate, err)
	}
	return rate, nil
}

// clockRate is the best of the rates a clock offers, 0 if it does not say.
func (a *audioDevice) clockRate(clock uint8) int {
	b, err := a.ask(audioRange, selRate, 0, clock, 2)
	if err != nil || len(b) < 2 {
		return 0
	}
	n := min(int(binary.LittleEndian.Uint16(b)), mostRange)
	if b, err = a.ask(audioRange, selRate, 0, clock, 2+12*n); err != nil {
		return 0
	}
	var rates []int
	for i := 2; i+12 <= len(b); i += 12 {
		rates = append(rates, int(binary.LittleEndian.Uint32(b[i:])), int(binary.LittleEndian.Uint32(b[i+4:])))
	}
	return nearestRate(rates, true)
}

// start chooses the setting on the bus, and a 1.0 endpoint's rate, which it
// takes only then.
func (a *audioDevice) start(s *audioSetting, rate int) error {
	if err := SetInterface(a, s.ifc, s.alt); err != nil {
		return err
	}
	if !s.rateCtl {
		return nil
	}
	_, err := a.Control(Setup{RequestType: TypeClass | recipEndpoint, Request: audioCur, Value: selRate << 8,
		Index: uint16(s.data.Address), Length: 3}, []byte{byte(rate), byte(rate >> 8), byte(rate >> 16)})
	if err != nil && len(s.rates) > 1 {
		return fmt.Errorf("%d Hz: %w", rate, err)
	}
	return nil
}

func (a *audioDevice) stop(s *audioSetting) { SetInterface(a, s.ifc, 0) }
