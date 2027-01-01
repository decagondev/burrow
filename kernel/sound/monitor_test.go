package sound

import "testing"

// TestSpare: a monitor is /dev/dsp1, and /dev/dsp while it stands in.
func TestSpare(t *testing.T) {
	d, board, mon, headset, dev := &Desk{}, newCard(), newCard(), newCard(), devs{}
	for _, c := range []*fakeCard{board, mon, headset} {
		c.playing(t)
	}
	if _, err := d.install(dev, "HDA", board, nil); err != nil {
		t.Fatal(err)
	}
	s, name, err := d.spare(dev, "monitor", mon)
	if err != nil || name != "dsp1" {
		t.Fatal(name, err)
	}
	play := func(file string, c *fakeCard, what string) {
		t.Helper()
		was := c.loud()
		if _, err := dev.open(t, file).Write(steady(900, 9600)); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		until(t, what, func() bool { return c.loud() > was+4000 })
	}
	play("dsp1", mon, "the monitor by its own name")
	play("dsp", board, "the board")
	s.standIn(d, true)
	s.standIn(d, true)
	play("dsp", mon, "the monitor for the board")
	unplug, err := d.plugIn(dev, "USB", headset, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.standIn(d, false)
	s.standIn(d, true)
	play("dsp", headset, "a headset comes before the monitor")
	unplug()
	play("dsp", mon, "the monitor again")
	s.standIn(d, false)
	play("dsp", board, "the board again")
	play("dsp1", mon, "the monitor by its own name again")

	only, dev := &Desk{}, devs{}
	s, name, err = only.spare(dev, "monitor", newCard())
	if err != nil || name != "dsp" {
		t.Errorf("the only card is %q: %v", name, err)
	}
	s.standIn(only, true) // nothing to do
}
