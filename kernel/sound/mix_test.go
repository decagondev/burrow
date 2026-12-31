package sound

// mix_test.go - the mixer's arithmetic and its queue (W60-S02, ADR-0022):
// the card's clock is the test's, so nothing here depends on the host's.

import (
	"math"
	"slices"
	"syscall"
	"testing"
	"time"
)

// tone is n mono frames of hz at rate, as loud as amp.
func tone(hz, rate, n int, amp float64) []int16 {
	v := make([]int16, n)
	for i := range v {
		v[i] = int16(math.Round(amp * math.Sin(2*math.Pi*float64(hz)*float64(i)/float64(rate))))
	}
	return v
}

// strength is how much of hz there is in v (its amplitude), at 48 kHz.
func strength(v []int16, hz float64) float64 {
	var re, im, sum float64
	for i, s := range v {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(v))) // Hann
		a := 2 * math.Pi * hz * float64(i) / 48000
		re, im, sum = re+w*float64(s)*math.Cos(a), im+w*float64(s)*math.Sin(a), sum+w
	}
	return 2 * math.Hypot(re, im) / sum
}

// run plays periods with the test's clock.
func run(m *Mix, c *fakeCard, periods int) {
	now := time.Unix(1000, 0)
	for i := range periods {
		m.fill(now.Add(time.Duration(i) * 10 * time.Millisecond))
		c.play(fakePeriod)
	}
}

func TestOneProgramAtTheCardsRateIsBitForBit(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	want := make([]int16, 2*10*fakePeriod)
	for i := range want {
		want[i] = int16(i*7919 + 13)
	}
	if n, err := h.Write(pcm(want)); n != 2*len(want) || err != nil {
		t.Fatal(n, err)
	}
	run(m, c, 10)
	if !slices.Equal(c.got[:len(want)], want) {
		t.Fatal("the card's samples are not the program's")
	}
}

// Two programs at other rates: both tones there, each as loud as written,
// and nothing else within 60 dB: no images of the slower rate, no clicks.
func TestTwoProgramsAreBothHeard(t *testing.T) {
	c := newCard()
	m := newMix(c)
	a := opened(t, m, AFMT_S16_LE, 1, 44100)
	b := opened(t, m, AFMT_S16_LE, 1, 8000)
	a.Write(pcm(tone(440, 44100, 30000, 10000)))
	b.Write(pcm(tone(1000, 8000, 6000, 8000)))
	run(m, c, 60)
	v := c.left()[4800 : 4800+19200]
	if s := strength(v, 440); math.Abs(s-10000) > 50 {
		t.Errorf("440 Hz at %.0f, want 10000", s)
	}
	if s := strength(v, 1000); math.Abs(s-8000) > 50 {
		t.Errorf("1000 Hz at %.0f, want 8000", s)
	}
	for hz := 100.0; hz < 24000; hz += 50 {
		if math.Abs(hz-440) < 60 || math.Abs(hz-1000) < 60 {
			continue
		}
		if s := strength(v, hz); s > 10 {
			t.Errorf("%.0f Hz at %.1f that nobody played", hz, s)
		}
	}
}

// A tone above what the card can play must not come back as another one.
func TestFasterProgramHasNoAliases(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 1, 96000)
	h.Write(pcm(tone(33000, 96000, 30000, 10000)))
	run(m, c, 30)
	if s := strength(c.left()[2400:12000], 15000); s > 100 {
		t.Errorf("33 kHz comes back as 15 kHz at %.0f", s)
	}
}

// Two programs at full scale: the mix is turned down, not cut off.
func TestLimiter(t *testing.T) {
	c := newCard()
	m := newMix(c)
	for range 2 {
		h := opened(t, m, AFMT_S16_LE, 1, 48000)
		h.Write(pcm(tone(500, 48000, 24000, 32000)))
	}
	run(m, c, 45)
	v := c.left()
	flat := 0
	for i, s := range v[fakePeriod:] {
		if s == v[fakePeriod+i-1] && (s > 32000 || s < -32000) {
			flat++
		}
	}
	if flat > 0 {
		t.Errorf("%d samples cut off at full scale", flat)
	}
	if s := strength(v[4800:9600], 500); s < 31000 {
		t.Errorf("the mix is at %.0f, want it near full scale", s)
	}
	if s := strength(v[4800:9600], 1500); s > 100 {
		t.Errorf("distorted: 1500 Hz at %.0f", s)
	}
}

// The mixer's levels are heard, each side its own.
func TestLevels(t *testing.T) {
	c := newCard()
	m := newMix(c)
	mixer := NewMixer("test", m, nil)
	mixerCall(t, mixer, mixerWrite(soundMixerPCM), le32(50|100<<8))
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	v := make([]int16, 2*4800)
	for i := range v {
		v[i] = 10000
	}
	h.Write(pcm(v))
	run(m, c, 5)
	if l, r := c.got[4000], c.got[4001]; l != 2500 || r != 10000 {
		t.Errorf("left %d, right %d: want 2500 and 10000", l, r)
	}
}

// The card is kept a few periods ahead and no more; one that ran dry in
// mid-sound is kept further ahead, until nobody plays.
func TestQueueIsShortAndLearns(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	h.Write(make([]byte, 4*20000))
	m.fill(time.Now())
	if c.ahead != baseQueue*fakePeriod*CardFrameBytes {
		t.Fatalf("%d bytes ahead", c.ahead)
	}
	c.play(baseQueue * fakePeriod) // nobody looked in time
	m.fill(time.Now())
	if m.dry != 1 || c.ahead != 2*baseQueue*fakePeriod*CardFrameBytes {
		t.Fatalf("dry %d times, %d bytes ahead", m.dry, c.ahead)
	}
	h.s.close()
	opened(t, m, AFMT_S16_LE, 2, 48000)
	if m.target != baseQueue {
		t.Errorf("target %d after everybody left", m.target)
	}
}

// A program that is late for a moment gets silence and the card goes on; one
// that stays away lets it stop. Neither counts as the mixer's fault.
func TestLateProgram(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	h.Write(make([]byte, 4*4*fakePeriod))
	now := time.Now()
	for range 10 {
		m.fill(now)
		c.play(fakePeriod)
		now = now.Add(10 * time.Millisecond)
	}
	if c.Delay() == 0 {
		t.Error("the card stopped 60 ms after the program's last word")
	}
	for range 50 {
		m.fill(now)
		c.play(fakePeriod)
		now = now.Add(10 * time.Millisecond)
	}
	if c.Delay() != 0 {
		t.Error("the card plays silence for ever")
	}
	if m.dry != 0 {
		t.Errorf("dry %d times", m.dry)
	}
}

// What was heard counts up to exactly what was written, never back, at a
// rate where neither goes into the other (BUG-0244's pointer).
func TestHeardOnlyGrows(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 1, 11025)
	const frames = 9000
	h.Write(make([]byte, 2*frames))
	h.s.draining = true
	last := 0
	now := time.Now()
	for range 4000 {
		m.fill(now)
		c.play(37)
		heard, left := h.s.played()
		if heard < last || heard+left != frames {
			t.Fatalf("heard %d after %d, %d left", heard, last, left)
		}
		last = heard
	}
	if last != frames {
		t.Errorf("heard %d of %d", last, frames)
	}
}

// O_NONBLOCK takes what fits; a waiting writer goes when called away.
func TestWriteNowAndCalledAway(t *testing.T) {
	m := newMix(newCard()) // nobody plays: the buffer stays full
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 8<<16|12)
	const holds = 8 * 4096
	if n, err := h.WriteNow(make([]byte, holds+1000)); n != holds || err != nil {
		t.Fatalf("WriteNow: %d %v, want %d", n, err, holds)
	}
	if n, err := h.WriteNow(make([]byte, 1000)); n != 0 || err != syscall.EAGAIN {
		t.Fatalf("WriteNow into a full buffer: %d %v", n, err)
	}
	if rev, _ := h.Poll(); rev != 0 {
		t.Errorf("Poll says %#x of a full buffer", rev)
	}
	away := make(chan struct{})
	time.AfterFunc(10*time.Millisecond, func() { close(away) })
	if n, err := h.WriteCancel(make([]byte, 1000), away); n != 0 || err != syscall.EINTR {
		t.Fatalf("called away: %d %v", n, err)
	}
}

// Programs that write as they are played, with the real goroutine: nothing
// is lost and Close plays the end.
func TestMixGoroutine(t *testing.T) {
	c := newCard()
	c.playing(t)
	m := NewMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	want := make([]int16, 2*100000)
	for i := range want {
		want[i] = int16(i%30000 + 1)
	}
	if n, err := h.Write(pcm(want)); n != 2*len(want) || err != nil {
		t.Fatal(n, err)
	}
	h.Close()
	c.mu.Lock()
	got := slices.DeleteFunc(slices.Clone(c.got), func(v int16) bool { return v == 0 })
	c.mu.Unlock() // before the mixer's: the mixer takes the card's under its own
	if !slices.Equal(got, want) {
		t.Fatalf("the card got %d samples that are no silence, want %d", len(got), len(want))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.streams) != 0 {
		t.Error("the stream is still there after Close")
	}
}
