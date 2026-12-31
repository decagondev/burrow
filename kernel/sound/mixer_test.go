package sound

// mixer_test.go - /dev/mixer's ioctls as FreeRDP's OSS sound and Linux's
// OSS emulation use them (W49-S03).

import (
	"encoding/binary"
	"syscall"
	"testing"
)

// mixerCall runs one ioctl with v as the int (or buffer) at arg; it returns
// the result and the bytes written back.
func mixerCall(t *testing.T, m *Mixer, req uint64, in []byte) (int64, []byte, error) {
	t.Helper()
	var out []byte
	r, err := m.Ioctl(req, 0x1000, func(va uint64, b []byte) error {
		copy(b, in)
		return nil
	}, func(va uint64, b []byte) error {
		out = append([]byte(nil), b...)
		return nil
	})
	return r, out, err
}

func le32(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }

func TestMixerDevmaskAndVolume(t *testing.T) {
	m := NewMixer("AC97", newMix(newCard()), nil)
	_, out, err := mixerCall(t, m, SOUND_MIXER_READ_DEVMASK, nil)
	if err != nil || binary.LittleEndian.Uint32(out)&(1<<soundMixerVolume) == 0 {
		t.Fatalf("devmask = %x, %v; want the volume channel", out, err)
	}
	_, out, _ = mixerCall(t, m, mixerRead(soundMixerVolume), nil)
	if got := binary.LittleEndian.Uint32(out); got != 100|100<<8 {
		t.Fatalf("volume = %#x, want 100 both sides", got)
	}
	_, out, _ = mixerCall(t, m, mixerWrite(soundMixerVolume), le32(150|30<<8))
	if got := binary.LittleEndian.Uint32(out); got != 100|30<<8 {
		t.Fatalf("written volume answers %#x, want it clamped to 100|30<<8", got)
	}
	_, out, _ = mixerCall(t, m, mixerRead(soundMixerVolume), nil)
	if got := binary.LittleEndian.Uint32(out); got != 100|30<<8 {
		t.Fatalf("volume after the write = %#x", got)
	}
}

func TestMixerInfoAndUnknown(t *testing.T) {
	m := NewMixer("AC97", newMix(newCard()), nil)
	_, out, err := mixerCall(t, m, SOUND_MIXER_INFO, nil)
	if err != nil || len(out) != 92 || string(out[:6]) != "burrow" || string(out[16:20]) != "AC97" {
		t.Fatalf("mixer info = %q, %v", out, err)
	}
	if _, _, err := mixerCall(t, m, mixerRead(10), nil); err != syscall.EINVAL {
		t.Fatalf("a channel there is not: %v, want EINVAL", err)
	}
	if _, _, err := mixerCall(t, m, 0x5000, nil); err != syscall.EINVAL {
		t.Fatalf("a dsp request on the mixer: %v, want EINVAL", err)
	}
}
