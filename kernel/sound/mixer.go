// mixer.go - /dev/mixer (W49-S03): the OSS mixer's ioctls that programs ask
// before they play, as Linux's OSS emulation answers them for a card with a
// master volume and a PCM level. FreeRDP's OSS sound plays nothing unless
// /dev/mixer opens and answers SOUND_MIXER_READ_DEVMASK. The levels are
// the mix's (W60-S02, ADR-0022): volume times PCM, each squared, so that
// half way sounds about half as loud. Any number of openers share them.
// A card that records has a microphone level as well (W60-S04), squared too,
// and is always listening to that one source. Never touches the card.
// Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03), BUG-0215.
package sound

import (
	"encoding/binary"
	"io"
	"sync"
	"syscall"
)

// OSS mixer requests (<linux/soundcard.h>): MIXER_READ(n) is _IOR('M', n,
// int), MIXER_WRITE(n) _IOWR('M', n, int).
const (
	soundMixerVolume = 0
	soundMixerPCM    = 4
	soundMixerMic    = 7

	SOUND_MIXER_READ_DEVMASK    = 0x80044dfe
	SOUND_MIXER_READ_STEREODEVS = 0x80044dfb
	SOUND_MIXER_READ_RECMASK    = 0x80044dfd
	SOUND_MIXER_READ_CAPS       = 0x80044dfc
	SOUND_MIXER_READ_RECSRC     = 0x80044dff
	SOUND_MIXER_WRITE_RECSRC    = 0xc0044dff
	SOUND_MIXER_INFO            = 0x805c4d65 // struct mixer_info, 92 bytes
	OSS_GETVERSION              = 0x80044d76

	ossVersion   = 0x030802 // Linux's SOUND_VERSION
	mixerInfoLen = 92       // id[16], name[32], modify_counter, fillers[10]
	fullLevel    = 100
)

func mixerRead(ch int) uint64  { return 0x80044d00 | uint64(ch) }
func mixerWrite(ch int) uint64 { return 0xc0044d00 | uint64(ch) }

// Mixer is the /dev/mixer device of one card.
type Mixer struct {
	name     string
	mix      *Mix
	mic      *Mic // nil: the card only plays
	mu       sync.Mutex
	levels   map[int]uint32 // left | right<<8, each 0..100
	modified int32
}

// NewMixer makes the mixer device of mix and mic; name is the card's (mixer_info's name).
func NewMixer(name string, mix *Mix, mic *Mic) *Mixer {
	m := &Mixer{name: name, mix: mix, mic: mic, levels: map[int]uint32{
		soundMixerVolume: fullLevel | fullLevel<<8,
		soundMixerPCM:    fullLevel | fullLevel<<8,
	}}
	if mic != nil {
		m.levels[soundMixerMic] = fullLevel | fullLevel<<8
	}
	return m
}

func (m *Mixer) Read([]byte) (int, error)  { return 0, io.EOF }
func (m *Mixer) Write([]byte) (int, error) { return 0, syscall.EINVAL }

// gain is what the levels make of one side (its shift in a level).
func (m *Mixer) gain(side int) float32 {
	v := float32(m.levels[soundMixerVolume]>>side&0xff) / fullLevel
	p := float32(m.levels[soundMixerPCM]>>side&0xff) / fullLevel
	return v * v * p * p
}

// hears is how loud one side of the microphone is.
func (m *Mixer) hears(side int) float32 {
	v := float32(m.levels[soundMixerMic]>>side&0xff) / fullLevel
	return v * v
}

func (m *Mixer) mask() uint32 { return 1<<soundMixerVolume | 1<<soundMixerPCM | m.sources() }

// sources is what there is to record from.
func (m *Mixer) sources() uint32 {
	if !m.mic.present() {
		return 0
	}
	return 1 << soundMixerMic
}

// Ioctl answers the mixer's requests (proc.Ioctler).
func (m *Mixer) Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	putInt := func(v uint32) (int64, error) {
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, v)
		return 0, out(arg, b)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch req {
	case SOUND_MIXER_READ_DEVMASK, SOUND_MIXER_READ_STEREODEVS:
		return putInt(m.mask())
	case SOUND_MIXER_READ_RECMASK, SOUND_MIXER_READ_RECSRC, SOUND_MIXER_WRITE_RECSRC:
		return putInt(m.sources()) // the one there is, whatever was asked for
	case SOUND_MIXER_READ_CAPS:
		return putInt(0)
	case OSS_GETVERSION:
		return putInt(ossVersion)
	case SOUND_MIXER_INFO:
		b := make([]byte, mixerInfoLen)
		copy(b[:15], "burrow")
		copy(b[16:47], m.name)
		binary.LittleEndian.PutUint32(b[48:], uint32(m.modified))
		return 0, out(arg, b)
	}
	ch := int(req & 0xff)
	if _, ok := m.levels[ch]; !ok || req&^0xff != mixerRead(0) && req&^0xff != mixerWrite(0) {
		return 0, syscall.EINVAL
	}
	if req&^0xff == mixerWrite(0) {
		b := make([]byte, 4)
		if err := in(arg, b); err != nil {
			return 0, err
		}
		v := binary.LittleEndian.Uint32(b)
		m.levels[ch] = min(v&0xff, fullLevel) | min(v>>8&0xff, fullLevel)<<8
		m.modified++
		m.mix.setLevel(m.gain(0), m.gain(8))
		if m.mic != nil {
			m.mic.setLevel(m.hears(0), m.hears(8))
		}
	}
	return putInt(m.levels[ch])
}
