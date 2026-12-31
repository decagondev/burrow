// stream.go is one open of /dev/dsp as the mixer sees it (W60-S02): the
// program's samples in a buffer at the program's rate, taken a period at a
// time by mix.go. It knows how much of what was written has been heard. A
// writer waits here while the buffer is full, and can be called away. It
// never touches the card. Everything is guarded by the mixer's mutex.
// Docs: ADR-0022.
package sound

import (
	"syscall"
	"time"
)

const (
	minRate, maxRate = 4000, 192000
	defaultFrag      = 1024                   // frames in a fragment, unless SETFRAGMENT says otherwise
	defaultFrags     = 31                     // what the cards had before they were shared
	minBuffer        = 100 * time.Millisecond // a shorter one breaks up on a busy CPU
	pauseAllowed     = 300 * time.Millisecond // a program quiet for less gets silence
	mostCushion      = 16                     // periods
)

// stream is one program's sound.
type stream struct {
	m        *Mix
	rate     int
	r        resampler
	frag     int // frames in a fragment, and how many of them the buffer has
	frags    int
	own      int  // the buffer of a program that goes by GETOPTR (ALSA's pcm_oss); 0 of others
	draining bool // what is left is played out, though it fills no period
	held     bool // SETTRIGGER keeps what is written until it says so
	written  int  // the program's frames, since the open or the last reset
	heard    int  // of those, the ones known to have been heard
	end      int64
	last     time.Time // when it last gave the mix something
	cushion  int       // periods it is to have before it plays again after a gap
	refill   time.Time // until when it waits for them (zero: it does not)
	changed  chan struct{}
}

// setRate drops what is queued if the rate is another one.
func (s *stream) setRate(hz int) int {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	hz = max(minRate, min(maxRate, hz))
	if hz != s.rate {
		s.rate = hz
		s.r = newResampler(hz, s.m.rate)
		s.written, s.heard, s.end = 0, 0, 0
		s.wake()
	}
	return hz
}

// retune keeps what is queued for a card with another rate.
func (s *stream) retune(card int) {
	left := s.r.hist[s.r.back()*channels:]
	s.r = newResampler(s.rate, card)
	s.r.hist = append(s.r.hist, left...)
}

// speed is the program's rate.
func (s *stream) speed() int { s.m.mu.Lock(); defer s.m.mu.Unlock(); return s.rate }

// setFragments takes the buffer a program asks for, made long enough.
func (s *stream) setFragments(frames, count int) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	least := int(minBuffer) * s.rate / int(time.Second)
	s.frag = max(1, frames)
	s.frags = max(2, count, (least+s.frag-1)/s.frag)
}

func (s *stream) room() int { return max(0, s.frag*s.frags-s.r.queued()) }

// space is the free frames, the fragments there are, and the frames in one.
func (s *stream) space() (free, frags, frag int) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	return s.room(), s.frags, s.frag
}

// write queues frames (interleaved), waiting while the buffer is full, or
// with now only what fits. It returns the frames taken: fewer when the
// caller was called away or the card stopped.
func (s *stream) write(p []int16, now bool, away <-chan struct{}) (n int, err error) {
	for {
		s.m.mu.Lock()
		s.draining = false
		k := min(len(p)/channels, s.room())
		s.r.hist = append(s.r.hist, p[:k*channels]...)
		s.written += k
		p, n = p[k*channels:], n+k
		changed := s.changed
		if s.m.hungry && s.ready(time.Now()) {
			s.m.wake()
		}
		s.m.mu.Unlock()
		if len(p) < channels || now {
			return n, nil
		}
		if err := s.pause(changed, away); err != nil {
			return n, err
		}
	}
}

// pause waits for the mixer to take something: EINTR when called away, EIO
// when the card takes nothing any more.
func (s *stream) pause(changed, away <-chan struct{}) error {
	t := time.NewTimer(stallLimit)
	defer t.Stop()
	select {
	case <-changed:
		return nil
	case <-away:
		return syscall.EINTR
	case <-t.C:
		return syscall.EIO
	}
}

// ready: a whole period is there (after a gap, the cushion too, or it was
// waited for long enough), or what is left is to be played out.
func (s *stream) ready(now time.Time) bool {
	q := s.r.queued()
	switch {
	case s.held:
		return false
	case s.draining:
		return q > 0
	case s.refill.IsZero() || now.After(s.refill):
		return q >= s.r.needs(s.m.period)
	}
	most := s.frag * s.frags
	if s.own > 0 { // it writes no more ahead than that (BUG-0335)
		most = s.own
	}
	return q >= min(s.r.needs(s.cushion*s.m.period), most*3/4)
}

// playing: it gave the mix something a moment ago and is not at its end.
func (s *stream) playing(now time.Time) bool {
	return !s.draining && !s.held && !s.last.IsZero() && now.Sub(s.last) < pauseAllowed
}

// ranDry: the program did not write in time, so there is a gap. It plays on
// once it is a little ahead, more so each time: a program that is late
// again and again has one longer gap and not one for every period.
func (s *stream) ranDry(now time.Time) {
	if s.refill.IsZero() {
		s.cushion = min(2*max(1, s.cushion), mostCushion)
		s.refill = now.Add(time.Duration(s.cushion*s.m.period) * time.Second / time.Duration(s.m.rate))
	}
}

// mix adds the stream's next period to acc, which the card will have
// finished with at frame end of what it is given.
func (s *stream) mix(acc []float32, end int64, now time.Time) {
	s.r.add(acc)
	s.end, s.last, s.refill = end, now, time.Time{}
	s.wake()
}

// delay is the program's frames written and not yet heard. What was heard
// only grows, whatever the filter's phase does to the sum (BUG-0244's
// pointer must never go back).
func (s *stream) delay() int {
	left := max(0, s.end-s.m.playedLocked())
	d := s.r.queued() + int((left*int64(s.rate)+int64(s.m.rate)-1)/int64(s.m.rate))
	s.heard = max(s.heard, s.written-d)
	return s.written - s.heard
}

// played is the program's frames heard, and those still to come.
func (s *stream) played() (heard, left int) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	left = s.delay()
	return s.heard, left
}

// pointer is the frames heard, for a program that takes its room from them
// and has a buffer of own frames.
func (s *stream) pointer(own int) int {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.own = own
	s.delay()
	return s.heard
}

// drain returns when everything written was heard.
func (s *stream) drain(away <-chan struct{}) error {
	for {
		s.m.mu.Lock()
		s.draining, s.held = true, false
		changed := s.m.card.Changed() // before the look, so nothing is missed
		left := s.delay()
		if s.m.hungry && s.ready(time.Now()) {
			s.m.wake()
		}
		if left == 0 {
			s.draining, s.last = false, time.Time{}
		}
		s.m.mu.Unlock()
		if left == 0 {
			return nil
		}
		if err := s.pause(changed, away); err != nil {
			return err
		}
	}
}

// reset drops what the mixer has not taken yet.
func (s *stream) reset() {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.r.clear()
	s.written, s.heard, s.end, s.last = 0, 0, 0, time.Time{}
	s.cushion, s.refill = 0, time.Time{}
	s.wake()
}

// hold keeps what is written, or lets it be played.
func (s *stream) hold(on bool) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.held = on
	if s.m.hungry && s.ready(time.Now()) {
		s.m.wake()
	}
}

// poke wakes the pollers: the program's other side has news.
func (s *stream) poke() { s.m.mu.Lock(); defer s.m.mu.Unlock(); s.wake() }

func (s *stream) isHeld() bool { s.m.mu.Lock(); defer s.m.mu.Unlock(); return s.held }

// wake tells writers and pollers that there is room. Caller holds the mutex.
func (s *stream) wake() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// writable says whether a fragment fits, and the channel that closes when
// that may have changed. A program that goes by GETOPTR (BUG-0334) has room
// when a fragment was heard, not when the mixer took one.
func (s *stream) writable() (bool, <-chan struct{}) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if s.own > 0 {
		changed := s.m.card.Changed() // before the look
		return s.room() >= s.frag && s.delay() <= max(0, s.own-s.frag), changed
	}
	return s.room() >= min(s.frag, s.frag*s.frags/2), s.changed
}

func (s *stream) close() {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	delete(s.m.streams, s)
}
