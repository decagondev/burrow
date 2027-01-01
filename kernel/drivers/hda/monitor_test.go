package hda

import (
	"slices"
	"strings"
	"testing"

	"burrow/kernel/sound"
)

// withMonitor says for one test that there is a monitor.
func withMonitor(t *testing.T, m *sound.Monitor) {
	sound.SetMonitor(m)
	t.Cleanup(func() { sound.SetMonitor(nil) })
}

// TestMonitorPlays: on a controller of its own, as Haswell's is, and as the
// second stream beside a board's codec.
func TestMonitorPlays(t *testing.T) {
	for n, dp := range []bool{false, true} {
		f, c, codec := realCodec(t, "haswell-hdmi")
		if _, _, err := NewCard(c, f.page); err == nil {
			t.Fatal("a monitor's codec is a card by itself")
		}
		withMonitor(t, &sound.Monitor{Name: "TV", Port: 2, DisplayPort: dp})
		s, what, why := findMonitor(c, n, []*Codec{codec}, f.page)
		if s == nil || why != "" || !strings.Contains(what, "Haswell") || !strings.Contains(what, "TV") {
			t.Fatalf("%q: %q", what, why)
		}
		if s.base != c.OutputBase(n) || s.tag() != n+streamTag {
			t.Errorf("stream %d at %#x has number %d", n, s.base, s.tag())
		}
		pin, dac := f.sent(6), f.sent(2)
		if !slices.Contains(f.sent(8), verbSetMaker|makerAllPins|makerDP12) {
			t.Error("the codec shows one plug only")
		}
		if v, _ := last(dac, verbSetStream); v != uint32(s.tag())<<4 {
			t.Errorf("the converter takes stream %#x", v)
		}
		if !slices.Contains(dac, verbSetDigital|digitalOn) || !slices.Contains(dac, verbChannels|1) {
			t.Error("the converter is not digital, or not stereo")
		}
		for _, other := range []int{5, 7} {
			if v, ok := last(f.sent(other), verbSetSelect); !ok || v == 0 {
				t.Errorf("plug %d shares the converter", other)
			}
		}
		if v, _ := last(pin, verbSetPinCtl); v&pinCtlOut == 0 {
			t.Error("the plug is off")
		}
		checkNote(t, pin, dp)
		s.Write(make([]byte, 2*BufferBytes))
		if !f.running(s.base) {
			t.Error("it does not play")
		}
	}
}

// checkNote reads back what the pin is to send: whole, and its bytes sum
// to nothing on HDMI.
func checkNote(t *testing.T, pin []uint32, dp bool) {
	t.Helper()
	var bytes []uint32
	for _, v := range pin {
		if v&0xFFF00 == verbNoteByte {
			bytes = append(bytes, v&0xFF)
		}
	}
	if v, _ := last(pin, verbNoteSend); v != noteAlways || len(bytes) != noteBytes || bytes[0] != 0x84 {
		t.Fatalf("note %x, sent %#x", bytes, v)
	}
	sum := uint32(0)
	for _, b := range bytes {
		sum += b
	}
	if !dp && (sum&0xFF != 0 || bytes[4] != 1) || dp && (bytes[1] != 0x1B || bytes[3] != 1) {
		t.Errorf("note %x", bytes)
	}
}

func TestMonitorThatCannotPlay(t *testing.T) {
	f, c, codec := realCodec(t, "haswell-hdmi")
	if s, _, why := findMonitor(c, 0, []*Codec{codec}, f.page); s != nil || why != "" {
		t.Errorf("no monitor: %q", why)
	}
	withMonitor(t, &sound.Monitor{Port: 4})
	if s, _, why := findMonitor(c, 0, []*Codec{codec}, f.page); s != nil || !strings.Contains(why, errNoPlug.Error()) {
		t.Errorf("port D: %q", why)
	}
}

// TestUnheard: only a card whose every way out is a socket known to be
// empty gives its place to the monitor.
func TestUnheard(t *testing.T) {
	card := &Card{all: []Path{{Nodes: []int{0x14}}, {Nodes: []int{0x1B}}}, jacks: Jacks{0x14: false, 0x1B: false}}
	if !card.Unheard() {
		t.Error("both are empty")
	}
	card.jacks[0x1B] = true
	if card.Unheard() {
		t.Error("something is plugged in")
	}
	delete(card.jacks, 0x1B)
	if card.Unheard() {
		t.Error("one may be a speaker")
	}
}
