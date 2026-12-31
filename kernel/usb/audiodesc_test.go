package usb

// audiodesc_test.go - W60-S06: what the driver makes of real devices'
// descriptors (testdata/*.hex, from published lsusb -v dumps by
// scripts/lsusb2desc.py): a class 1.0 headset, and class 2.0 devices with
// clock selectors, feedback endpoints and many channels.

import (
	"encoding/hex"
	"os"
	"reflect"
	"strings"
	"testing"
)

func realConfig(t testing.TB, name string) Config {
	t.Helper()
	text, err := os.ReadFile("testdata/" + name + ".hex")
	if err != nil {
		t.Fatal(err)
	}
	b, err := hex.DecodeString(strings.Join(strings.Fields(string(text)), ""))
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func realAudio(t testing.TB, name string) audioFunction {
	t.Helper()
	c := realConfig(t, name)
	for _, ifc := range c.Interfaces {
		if ifc.Class == ClassAudio && ifc.SubClass == subclassAudioCtl {
			return parseAudio(c, ifc)
		}
	}
	t.Fatalf("%s: no audio control interface", name)
	return audioFunction{}
}

// picked is a choice in short: interface, setting, endpoint, channels, bytes.
func picked(s *audioSetting) [5]int {
	if s == nil {
		return [5]int{}
	}
	return [5]int{int(s.ifc), int(s.alt), int(s.data.Address), s.channels, s.bytes}
}

func TestAudioRealDevices(t *testing.T) {
	for _, c := range []struct {
		name             string
		play, record     [5]int
		playPath, recPat []uint8
		feedback         uint8
		clock            uint8
	}{
		{"razer-headset", [5]int{2, 2, 0x02, 2, 2}, [5]int{1, 1, 0x81, 1, 2}, []uint8{5, 2, 1}, []uint8{7, 3, 6}, 0, 0},
		{"khadas-tone2", [5]int{1, 1, 0x01, 2, 4}, [5]int{}, []uint8{20, 2}, nil, 0x81, 41},
		{"focusrite-8201", [5]int{1, 3, 0x01, 10, 4}, [5]int{2, 3, 0x82, 10, 4}, []uint8{20, 2}, []uint8{22, 11, 1}, 0x81, 41},
	} {
		f := realAudio(t, c.name)
		play, record := f.choose(true), f.choose(false)
		if picked(play) != c.play || picked(record) != c.record {
			t.Errorf("%s: plays with %v, records with %v; want %v and %v", c.name, picked(play), picked(record), c.play, c.record)
			continue
		}
		if p := f.path(play); !reflect.DeepEqual(p, c.playPath) {
			t.Errorf("%s: plays through %v, want %v", c.name, p, c.playPath)
		}
		if record != nil {
			if p := f.path(record); !reflect.DeepEqual(p, c.recPat) {
				t.Errorf("%s: records through %v, want %v", c.name, p, c.recPat)
			}
		}
		if fb := play.feedback; fb == nil && c.feedback != 0 || fb != nil && fb.Address != c.feedback {
			t.Errorf("%s: feedback %+v, want %#x", c.name, fb, c.feedback)
		}
		if f.v2 {
			if source, pins := f.clockOf(play); source != c.clock || pins[40] != 1 {
				t.Errorf("%s: clock %d by %v, want %d by selector 40's pin 1", c.name, source, pins, c.clock)
			}
		}
	}
}

func TestAudioRazerControls(t *testing.T) {
	f := realAudio(t, "razer-headset")
	if c := f.units[2].controls; !reflect.DeepEqual(c, []uint8{canMute, canVolume, canVolume}) {
		t.Errorf("speakers' controls %v", c)
	}
	if c := f.units[3].controls; !reflect.DeepEqual(c, []uint8{canMute | canVolume, 0}) {
		t.Errorf("microphone's controls %v", c)
	}
	if s := f.choose(true); s.rate() != 48000 || !s.rateCtl {
		t.Errorf("rate %d, settable %v", s.rate(), s.rateCtl)
	}
}

func TestAudioCMediaHasBoth(t *testing.T) {
	f := realAudio(t, "cmedia-0304")
	play, record := f.choose(true), f.choose(false)
	if play == nil || record == nil {
		t.Fatalf("plays with %v, records with %v", picked(play), picked(record))
	}
	if play.channels != 2 || record.channels > 2 {
		t.Errorf("%d and %d channels", play.channels, record.channels)
	}
}

func TestNearestRate(t *testing.T) {
	for _, c := range []struct {
		rates  []int
		ranged bool
		want   int
	}{
		{[]int{8000, 16000, 48000, 96000}, false, 48000},
		{[]int{44100, 96000, 88200}, false, 88200},
		{[]int{8000, 16000}, false, 16000},
		{[]int{8000, 96000}, true, 48000},
		{[]int{16000, 16000, 44100, 44100}, true, 44100},
		{nil, false, 0},
	} {
		if got := nearestRate(c.rates, c.ranged); got != c.want {
			t.Errorf("%v: %d, want %d", c.rates, got, c.want)
		}
	}
}

// Whatever a device sends, the parser answers.
func FuzzAudio(f *testing.F) {
	for _, n := range []string{"razer-headset", "khadas-tone2"} {
		text, _ := os.ReadFile("testdata/" + n + ".hex")
		b, _ := hex.DecodeString(strings.Join(strings.Fields(string(text)), ""))
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := ParseConfig(b)
		if err != nil {
			return
		}
		for _, ifc := range c.Interfaces {
			a := parseAudio(c, ifc)
			for _, out := range []bool{true, false} {
				if s := a.choose(out); s != nil {
					a.clockOf(s)
					a.pins(a.path(s), unitSelector)
				}
			}
		}
	})
}
