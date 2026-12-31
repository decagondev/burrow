// audiodesc.go reads what an audio function says of itself (W60-S06; USB
// Audio 1.0 §4 and 2.0 §4): its units and terminals, a graph from the USB
// stream to the speakers and from the microphone to the USB stream, and
// each alternate setting's format. Both versions end in the same types. It
// never trusts a length or an id: what is too short is left out. Pure:
// nothing here talks to the device. Docs:
// docs/04-plan/waves/WAVE-60-chat-and-calls.md (S06).
package usb

import "encoding/binary"

// Audio interfaces (audio 1.0 §A.1, §A.2; 2.0 §A.6).
const (
	ClassAudio       = 1
	subclassAudioCtl = 1
	subclassStream   = 2
	audioProtocol2   = 0x20 // audio 2.0; 1.0 has 0
)

// What a unit of the graph does, in one numbering for both versions.
type unitKind int

const (
	unitOther unitKind = iota
	unitInput
	unitOutput
	unitMixer
	unitSelector
	unitFeature
	unitClock
	unitClockSelector
	unitClockMultiplier
)

// Controls of a feature unit that the driver can set.
const (
	canMute   = 1 << 0
	canVolume = 1 << 1
)

const (
	terminalUSB   = 0x01 // a terminal type's high byte
	terminalInput = 0x02 // microphones
	terminalBoth  = 0x04 // headsets
)

// audioUnit is a unit, a terminal or a clock.
type audioUnit struct {
	kind     unitKind
	terminal uint16  // its type, of a terminal
	sources  []uint8 // where its sound (a clock's: its clock) comes from
	clock    uint8   // a 2.0 terminal's
	controls []uint8 // canMute and canVolume of all channels together, then of each
}

// audioSetting is an alternate setting of a streaming interface.
type audioSetting struct {
	ifc, alt uint8
	terminal uint8
	channels int
	bytes    int      // of a sample
	rates    []int    // 1.0's list, or its lowest and highest with ranged
	ranged   bool     //
	rateCtl  bool     // 1.0: the endpoint takes a rate
	data     Endpoint // the sound
	feedback *Endpoint
}

func (s *audioSetting) out() bool { return !s.data.In() }

// audioFunction is an audio control interface with its streams.
type audioFunction struct {
	v2       bool
	ctl      uint8
	units    map[uint8]audioUnit
	settings []audioSetting
}

// parseAudio reads the function whose control interface is ctl.
func parseAudio(cfg Config, ctl Interface) audioFunction {
	f := audioFunction{v2: ctl.Protocol == audioProtocol2, ctl: ctl.Number, units: map[uint8]audioUnit{}}
	mine := map[uint8]bool{}
	for _, x := range ctl.Extra {
		if len(x) < 5 {
			continue
		}
		if x[1] == 1 { // HEADER; 1.0's lists the streaming interfaces
			if !f.v2 && len(x) > 7 {
				for _, n := range x[7:min(len(x), 7+int(x[6]))] {
					mine[n] = true
				}
			}
			continue
		}
		f.units[x[2]] = f.unit(x)
	}
	for _, ifc := range cfg.Interfaces {
		if ifc.Class != ClassAudio || ifc.SubClass != subclassStream || ifc.Protocol != ctl.Protocol || len(mine) > 0 && !mine[ifc.Number] {
			continue
		}
		for _, alt := range append([]Interface{ifc}, ifc.Alts...) {
			if s, ok := f.setting(alt); ok {
				f.settings = append(f.settings, s)
			}
		}
	}
	return f
}

// kinds are the descriptor subtypes from 2 on, of 1.0 and of 2.0.
var (
	kinds1 = []unitKind{2: unitInput, unitOutput, unitMixer, unitSelector, unitFeature, unitOther, unitOther}
	kinds2 = []unitKind{2: unitInput, unitOutput, unitMixer, unitSelector, unitFeature, unitOther, unitOther, unitOther,
		unitClock, unitClockSelector, unitClockMultiplier}
)

// unit reads a unit's descriptor (type byte first, at least 5 bytes).
func (f *audioFunction) unit(x []byte) audioUnit {
	kinds := kinds1
	if f.v2 {
		kinds = kinds2
	}
	u := audioUnit{}
	if int(x[1]) < len(kinds) {
		u.kind = kinds[x[1]]
	}
	at := func(i int) uint8 {
		if i < len(x) {
			return x[i]
		}
		return 0
	}
	list := func(i int) []uint8 { return x[min(len(x), i+1):min(len(x), i+1+int(at(i)))] }
	switch u.kind {
	case unitInput:
		u.terminal, u.clock = binary.LittleEndian.Uint16(x[3:]), at(6)
	case unitOutput:
		u.terminal, u.sources, u.clock = binary.LittleEndian.Uint16(x[3:]), []uint8{at(6)}, at(7)
	case unitMixer, unitSelector, unitClockSelector:
		u.sources = list(3)
	case unitFeature:
		u.sources = []uint8{x[3]}
		u.controls = f.controls(x)
	case unitClockMultiplier:
		u.sources = []uint8{x[3]}
	case unitOther: // effects, processing and extension units
		u.sources = list(5)
		if f.v2 && x[1] == 7 { // an effect has one source and no count
			u.sources = []uint8{at(5)}
		}
	}
	return u
}

// controls reads a feature unit's bitmaps.
func (f *audioFunction) controls(x []byte) (out []uint8) {
	if !f.v2 { // a size, then that many bytes a channel; the last byte is a string
		for i, n := 5, max(1, int(x[4])); i+n < len(x); i += n {
			out = append(out, x[i]&(canMute|canVolume))
		}
		return out
	}
	for i := 4; i+4 < len(x); i += 4 { // two bits a control: 3 is one that can be set
		c := uint8(0)
		if x[i]&3 == 3 {
			c |= canMute
		}
		if x[i]>>2&3 == 3 {
			c |= canVolume
		}
		out = append(out, c)
	}
	return out
}

const formatPCM = 1 // 1.0's wFormatTag, 2.0's bit in bmFormats

// setting reads an alternate setting; not ok if it has no PCM stream.
func (f *audioFunction) setting(ifc Interface) (audioSetting, bool) {
	s := audioSetting{ifc: ifc.Number, alt: ifc.AltSetting}
	pcm := false
	for _, x := range ifc.Extra {
		switch {
		case f.v2 && len(x) >= 10 && x[1] == 1: // AS_GENERAL
			s.terminal, s.channels = x[2], int(x[9])
			pcm = x[4] == 1 && binary.LittleEndian.Uint32(x[5:])&formatPCM != 0
		case f.v2 && len(x) >= 5 && x[1] == 2: // FORMAT_TYPE
			s.bytes = int(x[3])
		case !f.v2 && len(x) >= 6 && x[1] == 1:
			s.terminal = x[2]
			pcm = binary.LittleEndian.Uint16(x[4:]) == formatPCM
		case !f.v2 && len(x) >= 7 && x[1] == 2:
			s.channels, s.bytes = int(x[3]), int(x[4])
			n := int(x[6])
			if n == 0 {
				s.ranged, n = true, 2
			}
			for i := 7; i+3 <= len(x) && n > 0; i, n = i+3, n-1 {
				s.rates = append(s.rates, int(x[i])|int(x[i+1])<<8|int(x[i+2])<<16)
			}
		}
	}
	return s, f.endpoints(&s, ifc) && pcm && s.channels > 0 && s.bytes >= 2 && s.bytes <= 4 && (f.v2 || len(s.rates) > 0)
}

// endpoints finds the data endpoint and, beside a playing one, the one that
// brings the device's clock (1.0's often does not say that is what it is).
func (f *audioFunction) endpoints(s *audioSetting, ifc Interface) bool {
	found := false
	for i, ep := range ifc.Endpoints {
		if ep.Type() != XferIso || ep.Feedback() || found && ep.In() {
			if ep.Type() == XferIso && ep.In() && found && !s.data.In() {
				s.feedback = &ifc.Endpoints[i]
			}
			continue
		}
		s.data, found = ep, true
	}
	s.rateCtl = !f.v2 && len(s.data.Class) >= 3 && s.data.Class[2]&1 != 0
	return found
}
