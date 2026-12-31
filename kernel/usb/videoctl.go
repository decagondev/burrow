// videoctl.go asks and tells a webcam (W60-S07): the format, size and rate
// it is to send (probe and commit, USB video class §4.3.1.1) and the
// settings of its processing unit (§4.2.2.3), which V4L2 calls controls.
// Docs: docs/man/man4/video.4.
package usb

import (
	"encoding/binary"
	"fmt"

	"burrow/kernel/v4l2"
)

const (
	uvcSetCur = 0x01
	uvcGetCur = 0x81
	uvcGetMin = 0x82
	uvcGetMax = 0x83
	uvcGetRes = 0x84
	uvcGetDef = 0x87

	vsProbe  = 1
	vsCommit = 2

	hintInterval = 1 // bmHint: the rate is what is wished for, the rest may give
)

// videoRequest is a class request about entity (0: the interface itself).
func videoRequest(d Device, req, entity, ifc, selector uint8, data []byte) error {
	kind := uint8(TypeClass | RecipInterface)
	if req&DirIn != 0 {
		kind |= DirIn
	}
	n, err := d.Control(Setup{RequestType: kind, Request: req, Value: uint16(selector) << 8,
		Index: uint16(entity)<<8 | uint16(ifc), Length: uint16(len(data))}, data)
	if err == nil && n < len(data) && req&DirIn != 0 {
		clear(data[n:])
	}
	return err
}

// probeBytes is how long the probe structure is; it grew twice.
func (f *videoFunction) probeBytes() int {
	switch {
	case f.uvc < 0x0110:
		return 26
	case f.uvc < 0x0150:
		return 34
	}
	return 48
}

// agree settles a format, size and rate with the camera and has it get
// ready. payload is the most it sends in one transfer.
func (f *videoFunction) agree(d Device, vf videoFormat, size int, every uint32) (payload int, err error) {
	le, ifc := binary.LittleEndian, vf.ifc.Number
	p := make([]byte, f.probeBytes())
	p[0], p[2], p[3] = hintInterval, vf.index, vf.frames[size]
	le.PutUint32(p[4:], every)
	if err := videoRequest(d, uvcSetCur, 0, ifc, vsProbe, p); err != nil {
		return 0, fmt.Errorf("probe: %w", err)
	}
	if err := videoRequest(d, uvcGetCur, 0, ifc, vsProbe, p); err != nil {
		return 0, fmt.Errorf("probe: %w", err)
	}
	if p[2] != vf.index || p[3] != vf.frames[size] {
		return 0, fmt.Errorf("the camera offers format %d, size %d instead of %d and %d", p[2], p[3], vf.index, vf.frames[size])
	}
	if err := videoRequest(d, uvcSetCur, 0, ifc, vsCommit, p); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}
	return int(le.Uint32(p[22:])), nil
}

// videoSetting is a setting of the processing unit.
type videoSetting struct {
	bit      int // in bmControls
	selector uint8
	bytes    int
	signed   bool
	v4l2.Control
}

var videoSettings = []videoSetting{
	{0, 0x02, 2, true, v4l2.Control{ID: v4l2.Brightness, Name: "Brightness"}},
	{1, 0x03, 2, false, v4l2.Control{ID: v4l2.Contrast, Name: "Contrast"}},
	{3, 0x07, 2, false, v4l2.Control{ID: v4l2.Saturation, Name: "Saturation"}},
	{2, 0x06, 2, true, v4l2.Control{ID: v4l2.Hue, Name: "Hue"}},
	{12, 0x0B, 1, false, v4l2.Control{ID: v4l2.AutoWhiteBalance, Name: "White Balance, Automatic", Boolean: true}},
	{5, 0x09, 2, false, v4l2.Control{ID: v4l2.Gamma, Name: "Gamma"}},
	{9, 0x04, 2, false, v4l2.Control{ID: v4l2.Gain, Name: "Gain"}},
	{10, 0x05, 1, false, v4l2.Control{ID: v4l2.PowerLine, Name: "Power Line Frequency",
		Menu: []string{"Disabled", "50 Hz", "60 Hz", "Auto"}}},
	{6, 0x0A, 2, false, v4l2.Control{ID: v4l2.WhiteBalance, Name: "White Balance Temperature"}},
	{4, 0x08, 2, false, v4l2.Control{ID: v4l2.Sharpness, Name: "Sharpness"}},
	{8, 0x01, 2, false, v4l2.Control{ID: v4l2.Backlight, Name: "Backlight Compensation"}},
}

// ask reads one of a setting's numbers.
func (f *videoFunction) ask(d Device, s videoSetting, req uint8) (int32, error) {
	b := make([]byte, s.bytes)
	if err := videoRequest(d, req, f.unit, f.ctl, s.selector, b); err != nil {
		return 0, err
	}
	switch {
	case s.bytes == 1:
		return int32(b[0]), nil
	case s.signed:
		return int32(int16(binary.LittleEndian.Uint16(b))), nil
	}
	return int32(binary.LittleEndian.Uint16(b)), nil
}

// tell sets it.
func (f *videoFunction) tell(d Device, s videoSetting, v int32) error {
	b := binary.LittleEndian.AppendUint16(nil, uint16(v))[:s.bytes]
	return videoRequest(d, uvcSetCur, f.unit, f.ctl, s.selector, b)
}

// findSettings asks the camera about every setting it says it has; one it
// then will not speak of is left out.
func (f *videoFunction) findSettings(d Device) []videoSetting {
	var out []videoSetting
	for _, s := range videoSettings {
		if f.unit == 0 || f.settings>>s.bit&1 == 0 {
			continue
		}
		def, err := f.ask(d, s, uvcGetDef)
		if err != nil {
			continue
		}
		s.Default, s.Max, s.Step = def, 1, 1
		switch {
		case s.Menu != nil:
			s.Max = 2
			if f.uvc >= 0x0150 {
				s.Max = 3
			}
		case !s.Boolean:
			lo, err1 := f.ask(d, s, uvcGetMin)
			hi, err2 := f.ask(d, s, uvcGetMax)
			if err1 != nil || err2 != nil || lo >= hi {
				continue
			}
			s.Min, s.Max = lo, hi
			if step, err := f.ask(d, s, uvcGetRes); err == nil && step > 0 {
				s.Step = step
			}
		}
		out = append(out, s)
	}
	return out
}
