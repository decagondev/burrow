package sound

import (
	"slices"
	"testing"
	"time"
)

// gaps counts the silent stretches in the middle of what was played.
func gaps(v []int16) (n int) {
	for i := 1; i < len(v); i++ {
		if v[i] == 0 && v[i-1] != 0 && slices.ContainsFunc(v[i:], func(x int16) bool { return x != 0 }) {
			n++
		}
	}
	return n
}

// realTime plays a second: every 10 ms the card plays a period and each
// program writes one, but not in the ticks it is late, whose sound it writes
// with its next.
func realTime(m *Mix, c *fakeCard, writers []*handle, late func(w, tick int) bool) {
	owed := make([]int, len(writers))
	now := time.Now()
	loud := pcm(slices.Repeat([]int16{5000}, 2*fakePeriod))
	for tick := range 100 {
		for w, h := range writers {
			owed[w]++
			if late(w, tick) {
				continue
			}
			for ; owed[w] > 0; owed[w]-- {
				h.WriteNow(loud)
			}
		}
		m.fill(now)
		c.play(fakePeriod)
		now = now.Add(10 * time.Millisecond)
	}
}

// W60-S02 (86box-smoke on one CPU): a program that writes its sound as it
// makes it, and is late in every third period by up to two, has a few gaps
// while its cushion grows, not one each time.
func TestLateProgramGetsACushion(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	realTime(m, c, []*handle{h}, func(_, tick int) bool { return tick%6 == 4 || tick%6 == 5 || tick%3 == 0 })
	if n := gaps(c.left()); n < 1 || n > 3 {
		t.Errorf("%d gaps", n)
	}
}

// A second program that is late by a period costs neither a gap while the
// card has sound left, and one that stopped does not hold up the other.
func TestLateBesideAnother(t *testing.T) {
	c := newCard()
	m := newMix(c)
	a, b := opened(t, m, AFMT_S16_LE, 2, 48000), opened(t, m, AFMT_S16_LE, 2, 48000)
	b.Write(pcm(slices.Repeat([]int16{5000}, 3*2*fakePeriod))) // both have a little in hand
	a.Write(pcm(slices.Repeat([]int16{5000}, 3*2*fakePeriod)))
	realTime(m, c, []*handle{a, b}, func(w, tick int) bool { return w == 1 && (tick%4 == 0 || tick > 50) })
	v := c.left()
	if gaps(v) != 0 {
		t.Errorf("%d gaps in the program that was never late", gaps(v))
	}
	for i, x := range v[:48*fakePeriod] {
		if x < 9000 {
			t.Fatalf("only one of the two at frame %d: %d", i, x)
		}
	}
	if len(v) < 95*fakePeriod {
		t.Errorf("played %d periods of 100", len(v)/fakePeriod)
	}
}

// BUG-0335: a program that goes by GETOPTR writes no further ahead of what
// was heard than its own buffer, here 43 ms (Firefox's through ALSA). A
// cushion larger than that never came, and every gap lasted until the mixer
// had waited long enough: on one CPU a fifth of the sound was left.
func TestBUG0335CushionFitsTheProgramsBuffer(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 4<<16|11) // 4 of 512 frames
	const ring = 2048
	now := time.Now()
	for tick := range 300 {
		h.optr()
		if tick%50 < 45 { // late by five periods, twice a second
			_, left := h.s.played()
			h.WriteNow(pcm(slices.Repeat([]int16{5000}, 2*max(0, ring-left))))
		}
		m.fill(now)
		c.play(fakePeriod)
		now = now.Add(10 * time.Millisecond)
	}
	silent := 0
	for _, v := range c.left() {
		if v == 0 {
			silent++
		}
	}
	// six times late, five periods each: a few more until it has its cushion
	if most := 6 * 5 * fakePeriod; silent > most {
		t.Errorf("%d periods silent in 300, want at most %d", silent/fakePeriod, most/fakePeriod)
	}
}
