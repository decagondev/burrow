// mixer.go - /dev/mixer (W49-S03): the OSS mixer's ioctls that programs ask
// before they play, as Linux's OSS emulation answers them for a card with a
// master volume and a PCM level. FreeRDP's OSS sound plays nothing unless
// /dev/mixer opens and answers SOUND_MIXER_READ_DEVMASK. The levels are
// kept and read back, never applied to the card: /dev/dsp plays at full
// level whatever they say. Any number of openers share one set of levels.
// Never touches the card.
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

	SOUND_MIXER_READ_DEVMASK    = 0x80044dfe
	SOUND_MIXER_READ_STEREODEVS = 0x80044dfb
	SOUND_MIXER_READ_RECMASK    = 0x80044dfd
	SOUND_MIXER_READ_CAPS       = 0x80044dfc
	SOUND_MIXER_READ_RECSRC     = 0x80044dff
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
	mu       sync.Mutex
	levels   map[int]uint32 // left | right<<8, each 0..100
	modified int32
}

// NewMixer makes a card's mixer; name is the card's (mixer_info's name).
func NewMixer(name string) *Mixer {
	return &Mixer{name: name, levels: map[int]uint32{
		soundMixerVolume: fullLevel | fullLevel<<8,
		soundMixerPCM:    fullLevel | fullLevel<<8,
	}}
}

func (m *Mixer) Read([]byte) (int, error)  { return 0, io.EOF }
func (m *Mixer) Write([]byte) (int, error) { return 0, syscall.EINVAL }

func (m *Mixer) mask() uint32 { return 1<<soundMixerVolume | 1<<soundMixerPCM }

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
	case SOUND_MIXER_READ_RECMASK, SOUND_MIXER_READ_CAPS, SOUND_MIXER_READ_RECSRC:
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
	}
	return putInt(m.levels[ch])
}
