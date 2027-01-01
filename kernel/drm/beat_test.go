package drm

import (
	"sync/atomic"
	"testing"
	"time"
)

// beating is a card whose screen says when its pictures begin.
type beating struct {
	*fakeDriver
	start, period time.Duration
	late          atomic.Int32 // questions it answers with "not yet"
}

func (b *beating) Outputs() []Output { return []Output{b} }
func (b *beating) Beat() (last, period time.Duration) {
	return b.start + (Now()-b.start)/b.period*b.period, b.period
}
func (b *beating) Seen() bool { return b.late.Add(-1) < 0 }

// TestBeat: changes end with the screen's own pictures, and not before the
// screen reads the new buffer; one that never says so holds nobody up.
func TestBeat(t *testing.T) {
	_, drv, p, held := newCard(t)
	b := &beating{fakeDriver: drv, start: Now() - 3*time.Millisecond, period: 20 * time.Millisecond}
	d := New(b, 0, func(h bool) { *held = append(*held, h) })
	c := d.open(false)
	one, _ := p.picture(c, 640, 480)
	two, _ := p.picture(c, 640, 480)
	p.light(c, one)
	flip := func(fb uint32, late int32) (pictures float64) {
		b.late.Store(late)
		start := Now()
		must(p, c, ioModePageFlip, ModePageFlip{Crtc_id: d.kms.outs[0].crtc, Fb_id: fb, Flags: ModePageFlipEvent})
		event(t, c)
		end := Now()
		if off := (end - b.start) % b.period; off > b.period*3/4 {
			t.Errorf("the change ended %v into a picture", off)
		}
		return float64(end-start) / float64(b.period)
	}
	if n := flip(two, 0); n > 2 {
		t.Errorf("a change took %.1f pictures", n)
	}
	if n := flip(one, 2); n < 2 || n > 4.5 {
		t.Errorf("one the screen was two pictures late with took %.1f", n)
	}
	if n := flip(two, 1000); n < seenLate || n > seenLate+3 {
		t.Errorf("one it never saw took %.1f", n)
	}
}

// TestTickerSet: the count goes on when the beat is corrected.
func TestTickerSet(t *testing.T) {
	k := ticker{base: 5, epoch: 100, period: 10}
	k.set(131, 11)
	if k.at(131) != 8 || k.at(142) != 9 || k.when(8) != 131 {
		t.Errorf("%+v", k)
	}
	k.set(200, 0)
	if k.period != 11 {
		t.Error("no period is none")
	}
}
