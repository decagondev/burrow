package hda

import (
	"strings"
	"testing"
)

// TestRealCodecsPlaces: where real codecs are heard and what they record
// from, with nothing plugged in, with headphones, and with a plugged
// microphone (W61-S01).
func TestRealCodecsPlaces(t *testing.T) {
	for _, c := range []struct {
		codec               string
		phones, mic         int // the pins of the sockets
		idle, plugged       string
		hears, hearsPlugged string
	}{
		{"alc3266-alienware", 0x21, 0x1a,
			"pin 23 (speaker) <- mixer 12 <- dac 2", "pin 33 (headphones) <- mixer 12 <- dac 2",
			"pin 18 (built-in microphone) -> adc 9", "pin 26 (microphone) -> adc 8"},
		{"alc892-desktop", 0x1b, 0x19, // both sockets empty: both play
			"pin 20 (line out) <- mixer 12 <- dac 2 + pin 27 (headphones) <- mixer 12 <- dac 2", "pin 27 (headphones) <- mixer 12 <- dac 2",
			"pin 24 (microphone) -> adc 8", "pin 25 (microphone) -> adc 8"},
		{"ad1984-thinkpad", 0x11, 0x14, // each through its own DAC
			"pin 18 (speaker) <- mixer 10 <- dac 4", "pin 17 (headphones) <- mixer 7 <- selector 34 <- dac 3",
			"pin 21 (built-in microphone) -> adc 8", "pin 20 (microphone) -> adc 8"},
		{"stac9228-xps", 0x0a, 0x0e, // its firmware calls the speakers sockets
			"pin 13 (speaker) <- dac 2 + pin 14 (speaker) <- dac 4 + pin 15 (speaker) <- dac 5 + pin 17 (speaker) <- dac 3",
			"pin 10 (headphones) <- dac 2", "pin 19 (built-in microphone) -> adc 7", ""},
	} {
		f, ctl, codec := realCodec(t, c.codec)
		at := func() (string, string) {
			t.Helper()
			jacks, err := codec.Sense(ctl)
			if err != nil {
				t.Fatal(err)
			}
			all, err := codec.OutputPaths()
			if err != nil {
				t.Fatal(err)
			}
			in, err := codec.InputPath(jacks)
			if err != nil {
				t.Fatal(err)
			}
			return codec.Names(codec.Heard(all, jacks)), codec.InputString(in)
		}
		if out, in := at(); out != c.idle || in != c.hears {
			t.Errorf("%s, nothing plugged in: plays %q, records %q", c.codec, out, in)
		}
		f.nodes[c.phones].sense = senseHere
		if c.hearsPlugged != "" {
			f.nodes[c.mic].sense = senseHere
		} else {
			c.hearsPlugged = c.hears
		}
		if out, in := at(); out != c.plugged || in != c.hearsPlugged {
			t.Errorf("%s, plugged in: plays %q, records %q", c.codec, out, in)
		}
	}
}

// TestBug0345CableOnlyIsPassedOver: a codec that only feeds a monitor's
// cable, and a controller nobody answers on, are errors that say so; the
// driver goes on to the PC's next controller.
func TestBug0345CableOnlyIsPassedOver(t *testing.T) {
	f, c, _ := realCodec(t, "intel-hdmi")
	card, codecs, err := NewCard(c, f.page)
	if card != nil || err == nil || !strings.Contains(err.Error(), "80862804") {
		t.Errorf("card %v, %v", card, err)
	}
	if len(codecs) != 1 || len(codecs[0].Graph(c)) < 3 {
		t.Error("the codec that cannot be heard is not in the report")
	}
	dead := newFakeHDA(nil)
	dead.absent = true
	if _, err := NewController(dead, dead.page); err != errNoCodec {
		t.Errorf("nobody on the link: %v", err)
	}
}

func newCard(t *testing.T, name string) (*fakeHDA, *Card) {
	t.Helper()
	f, c, _ := realCodec(t, name)
	card, _, err := NewCard(c, f.page)
	if err != nil {
		t.Fatal(err)
	}
	if said := card.openMicrophone(c, f.page); strings.Contains(said, "nothing") {
		t.Fatal(said)
	}
	return f, card
}

func last(verbs []uint32, verb uint32) (uint32, bool) {
	for i := len(verbs) - 1; i >= 0; i-- {
		if verbs[i]&0xFFF00 == verb {
			return verbs[i] & 0xFF, true
		}
	}
	return 0, false
}

// TestPluggingInMovesTheSound: two looks agree before anything moves; then
// the speakers go off, the headphones on, and back; what is queued plays on.
func TestPluggingInMovesTheSound(t *testing.T) {
	f, card := newCard(t, "ad1984-thinkpad")
	card.out.Write(make([]byte, 4*BufferBytes))
	pin := func(nid int) uint32 { v, _ := last(f.sent(nid), verbSetPinCtl); return v }
	stream := func(dac int) uint32 { v, _ := last(f.sent(dac), verbSetStream); return v }
	if pin(0x12) != pinCtlOut || stream(4) != streamTag<<4 {
		t.Fatalf("speaker %#x, its DAC %#x", pin(0x12), stream(4))
	}
	if s := card.Look(); s != "" {
		t.Fatalf("nothing changed: %q", s)
	}
	f.nodes[0x11].sense = senseHere
	if s := card.Look(); s != "" {
		t.Fatalf("after one look: %q", s)
	}
	if s := card.Look(); !strings.HasPrefix(s, "plays pin 17 (headphones)") {
		t.Fatalf("%q", s)
	}
	if pin(0x12) != 0 || pin(0x11) != pinCtlOut|pinCtlHP || stream(4) != 0 || stream(3) != streamTag<<4 {
		t.Errorf("speaker %#x headphones %#x DACs %#x %#x", pin(0x12), pin(0x11), stream(4), stream(3))
	}
	if !f.running(card.out.base) || card.out.queued != 4 {
		t.Errorf("the stream stopped, %d queued", card.out.queued)
	}
	f.nodes[0x11].sense = 0
	card.Look()
	if s := card.Look(); !strings.HasPrefix(s, "plays pin 18 (speaker)") || pin(0x12) != pinCtlOut || pin(0x11) != 0 {
		t.Errorf("pulled out: %q, speaker %#x headphones %#x", s, pin(0x12), pin(0x11))
	}
	f.silent = true // a codec that stops answering changes nothing
	old := verbWait
	verbWait = 0
	defer func() { verbWait = old }()
	if s := card.Look(); s != "" {
		t.Errorf("silent codec: %q", s)
	}
}

// TestPluggedMicrophoneIsTaken: who listens goes on listening.
func TestPluggedMicrophoneIsTaken(t *testing.T) {
	f, card := newCard(t, "alc3266-alienware")
	if _, err := card.in.Start(func([]byte) {}); err != nil {
		t.Fatal(err)
	}
	f.nodes[0x1a].sense = senseHere
	card.Look()
	if s := card.Look(); !strings.Contains(s, "records pin 26 (microphone) -> adc 8") {
		t.Fatalf("%q", s)
	}
	if v, _ := last(f.sent(9), verbSetStream); v != 0 {
		t.Errorf("the built-in microphone's ADC still on stream %#x", v)
	}
	if v, _ := last(f.sent(8), verbSetStream); v != captureTag<<4 || !f.running(streamBase) {
		t.Errorf("the new ADC on stream %#x, running %v", v, f.running(streamBase))
	}
}
