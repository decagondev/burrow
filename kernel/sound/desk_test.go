package sound

// desk_test.go - W60-S06: a plugged-in card takes over from the built-in one
// and gives back, without the programs noticing more than a gap.

import (
	"io/fs"
	"testing"
	"time"

	"burrow/kernel/fs/devfs"
)

// devs is a Registrar.
type devs map[string]devfs.Device

func (d devs) Register(name string, dev devfs.Device, _ fs.FileMode) error {
	if d[name] != nil {
		return fs.ErrExist
	}
	d[name] = dev
	return nil
}

func (d devs) open(t *testing.T, name string) *handle {
	t.Helper()
	dev, err := d[name].(*DSP).Open()
	if err != nil {
		t.Fatal(err)
	}
	h := dev.(*handle)
	ioctlInt(t, h, SNDCTL_DSP_SETFMT, AFMT_S16_LE)
	ioctlInt(t, h, SNDCTL_DSP_CHANNELS, 2)
	ioctlInt(t, h, SNDCTL_DSP_SPEED, 48000)
	return h
}

func steady(v int16, frames int) []byte {
	s := make([]int16, 2*frames)
	for i := range s {
		s[i] = v
	}
	return pcm(s)
}

// loud counts the samples of the left channel that are not silence.
func (c *fakeCard) loud() (n int) {
	for _, v := range c.left() {
		if v != 0 {
			n++
		}
	}
	return n
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

func TestDeskPluggedInCardPlaysAndGivesBack(t *testing.T) {
	var d Desk
	built, headset, dev := newCard(), newCard(), devs{}
	headset.rate = 44100 // another rate than the built-in card's
	built.playing(t)
	headset.playing(t)
	if name, err := d.install(dev, "AC97", built, nil); name != "dsp" || err != nil {
		t.Fatal(name, err)
	}
	h := dev.open(t, "dsp")
	play := func(c *fakeCard, what string) {
		t.Helper()
		was := c.loud()
		if _, err := h.Write(steady(1000, 9600)); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		until(t, what, func() bool { return c.loud() > was+4000 })
	}
	play(built, "the built-in card plays")
	unplug, err := d.plugIn(dev, "USB", headset, nil)
	if err != nil {
		t.Fatal(err)
	}
	play(headset, "the headset plays")
	was := built.loud()
	play(headset, "the headset plays on")
	if built.loud() != was {
		t.Error("the built-in card plays beside the headset")
	}
	unplug()
	unplug()
	play(built, "the built-in card plays again")
	if err := h.Close(); err != nil {
		t.Error(err)
	}
}

func TestDeskDrainEndsWhenTheCardIsPulledOut(t *testing.T) {
	var d Desk
	built, headset, dev := newCard(), newCard(), devs{}
	built.playing(t)
	d.install(dev, "AC97", built, nil)
	unplug, _ := d.plugIn(dev, "USB", headset, nil) // which plays nothing
	h := dev.open(t, "dsp")
	h.Write(steady(1000, 960))
	closed := make(chan struct{})
	go func() { h.Close(); close(closed) }()
	until(t, "the headset has it", func() bool { return headset.loud() > 0 })
	unplug()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("close waits for a card that is gone")
	}
}

func TestDeskWithoutACard(t *testing.T) {
	var d Desk
	headset, dev := newCard(), devs{}
	headset.playing(t)
	in := &fakeMic{rate: 48000}
	unplug, err := d.plugIn(dev, "USB", headset, in)
	if err != nil {
		t.Fatal(err)
	}
	h := dev.open(t, "dsp")
	h.Write(steady(1000, 4800))
	until(t, "the headset plays", func() bool { return headset.loud() > 4000 })
	if _, err := h.listening(); err != nil {
		t.Fatalf("the headset's microphone: %v", err)
	}
	unplug()
	start := time.Now()
	if _, err := h.Write(steady(1000, 48000)); err != nil { // at a real card's pace
		t.Errorf("write with no card: %v", err)
	}
	if took := time.Since(start); took < 200*time.Millisecond {
		t.Errorf("a second of sound was taken in %v", took)
	}
	b := steady(7, 480)
	if n, err := h.Read(b); n != len(b) || err != nil {
		t.Errorf("read with no microphone: %d, %v, want silence for who was listening", n, err)
	}
	if h2 := dev.open(t, "dsp"); h2 != nil {
		if _, err := h2.listening(); err == nil {
			t.Error("a program that comes now is given a microphone")
		}
	}
}

func TestDeskWhichMicrophone(t *testing.T) {
	var d Desk
	dev := devs{}
	built, webcam, headset := &fakeMic{rate: 1}, &fakeMic{rate: 2}, &fakeMic{rate: 3}
	d.install(dev, "AC97", newCard(), built)
	step := func(what string, want Input) {
		t.Helper()
		if got := d.mic.in; got != want {
			t.Errorf("%s: the wrong microphone", what)
		}
	}
	step("built in", built)
	noHeadset, _ := d.plugIn(dev, "headset", newCard(), headset)
	step("headset", headset)
	noWebcam, _ := d.plugIn(dev, "webcam", nil, webcam)
	step("headset and webcam", headset)
	noHeadset()
	step("webcam", webcam)
	noWebcam()
	step("built in again", built)
}

func TestDeskSecondBuiltInCard(t *testing.T) {
	var d Desk
	dev := devs{}
	d.install(dev, "AC97", newCard(), nil)
	if name, err := d.install(dev, "HDA", newCard(), nil); name != "dsp1" || err != nil || dev["mixer1"] == nil {
		t.Errorf("%s, %v", name, err)
	}
}
