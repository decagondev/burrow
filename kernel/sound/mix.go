// mix.go adds the programs' sound together (W60-S02, ADR-0022): a goroutine
// for each card hands it periods (10 ms, one of the card's buffers), every
// open stream's next period in each, brought to the card's rate
// (resample.go), at /dev/mixer's level and below full scale. The card's
// queue is kept short, so what is written now is heard soon; when it runs
// dry although programs had something to say, it is made longer. The
// goroutine sleeps while nothing plays.
package sound

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

const (
	cardRate   = 48000
	baseQueue  = 4 // periods the card is kept ahead
	mostQueue  = 16
	stallLimit = 5 * time.Second
	fullScale  = math.MaxInt16
	letGo      = 1.002 // how fast the limiter lets go: 0.2 % a period
	glide      = 48    // frames in which the level goes to its new value: no click
)

// Mix is one card's mixer.
type Mix struct {
	mu      sync.Mutex
	card    Output
	rate    int // the card's
	period  int // frames
	streams map[*stream]struct{}
	acc     []float32
	out     []byte
	given   int64             // frames the card was given
	target  int               // periods it is kept ahead
	dry     int               // times it ran dry in mid-sound
	hungry  bool              // no stream had a period when it last looked
	level   [channels]float32 // /dev/mixer's, 1 for as loud as it is
	limit   float32           // the limiter's, 1 for untouched
	gain    [channels]float32 // both, as the last period ended
	kick    chan struct{}
}

// NewMix makes card's mixer and starts its goroutine.
func NewMix(card Output) *Mix {
	m := newMix(card)
	go m.run()
	return m
}

func newMix(card Output) *Mix {
	rate := card.SetRate(cardRate)
	_, _, size := card.Space()
	n := size / CardFrameBytes
	return &Mix{card: card, rate: rate, period: n, streams: map[*stream]struct{}{},
		acc: make([]float32, n*channels), out: make([]byte, 0, n*CardFrameBytes),
		target: baseQueue, hungry: true, level: [channels]float32{1, 1}, limit: 1,
		gain: [channels]float32{1, 1}, kick: make(chan struct{}, 1)}
}

// use has another card play from now on (W60-S06). What the old one had not
// played yet is lost, and counts as heard; what the programs wrote and the
// mixer has not taken is played by the new one.
func (m *Mix) use(card Output) {
	rate := card.SetRate(cardRate)
	_, _, size := card.Space()
	m.mu.Lock()
	old := m.card
	if old == card {
		m.mu.Unlock()
		return
	}
	m.card, m.given = card, 0
	m.period = size / CardFrameBytes
	m.acc = make([]float32, m.period*channels)
	m.target, m.hungry = baseQueue, true
	for s := range m.streams {
		s.end = 0
		if rate != m.rate {
			s.retune(rate)
		}
		s.wake()
	}
	m.rate = rate
	m.mu.Unlock()
	old.Reset() // wakes who waits for it
	m.wake()
}

// open is a new stream at OSS's rate.
func (m *Mix) open() *stream {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.streams) == 0 {
		m.target = baseQueue
	}
	s := &stream{m: m, rate: defaultRate, r: newResampler(defaultRate, m.rate),
		frag: defaultFrag, frags: defaultFrags, changed: make(chan struct{})}
	m.streams[s] = struct{}{}
	return s
}

// setLevel is how loud the mix is, left and right, 0 to 1.
func (m *Mix) setLevel(left, right float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.level = [channels]float32{left, right}
}

// wake has the goroutine look again. Caller holds the mutex or not.
func (m *Mix) wake() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

func (m *Mix) run() {
	for {
		m.mu.Lock()
		changed := m.card.Changed() // before the look, so nothing is missed
		m.fill(time.Now())
		m.mu.Unlock()
		select {
		case <-changed:
		case <-m.kick:
		}
	}
}

// aheadLocked is the frames the card has and did not play yet.
func (m *Mix) aheadLocked() int { return m.card.Delay() / CardFrameBytes }

func (m *Mix) playedLocked() int64 { return m.given - int64(m.aheadLocked()) }

// fill hands the card periods until it is target of them ahead.
func (m *Mix) fill(now time.Time) {
	ahead := m.aheadLocked()
	if ahead == 0 && !m.hungry { // it was given all it wanted, and yet it is dry
		m.dry++
		m.target = min(2*m.target, mostQueue)
	}
	for ; ahead <= (m.target-1)*m.period; ahead += m.period {
		last := ahead <= m.period // the card is in the last one it has
		if m.waits(now, last) {
			m.hungry = true
			return
		}
		clear(m.acc)
		m.hungry = !m.gather(now)
		if m.hungry && !(last && m.paused(now)) {
			return
		}
		if _, err := m.card.Write(m.finish()); err != nil {
			m.hungry = true // a card that stopped: the next writer tries again
			return
		}
	}
}

// waits: a program that is playing has not written its next period yet, and
// there is time for it: the card has more, or it gave its last only now.
func (m *Mix) waits(now time.Time, last bool) bool {
	for s := range m.streams {
		if s.playing(now) && s.refill.IsZero() && !s.ready(now) && (!last || !now.After(s.last)) {
			return true
		}
	}
	return false
}

// gather adds each ready stream's next period; false if none was ready. One
// that is late now has a gap, and is given a cushion.
func (m *Mix) gather(now time.Time) bool {
	any := false
	for s := range m.streams {
		if s.ready(now) {
			s.mix(m.acc, m.given+int64(m.period), now)
			any = true
		} else if s.playing(now) {
			s.ranDry(now)
		}
	}
	return any
}

// paused: a program that was playing a moment ago has nothing ready. It gets
// silence, so that the card need not stop and start.
func (m *Mix) paused(now time.Time) bool {
	for s := range m.streams {
		if s.playing(now) {
			return true
		}
	}
	return false
}

// finish turns the sum into the card's bytes. The limiter goes down for
// this period's loudest sample before it is heard, and comes back slowly.
func (m *Mix) finish() []byte {
	peak := float32(0)
	for i, v := range m.acc {
		v *= m.level[i%channels]
		peak = max(peak, v, -v)
	}
	m.limit = min(1, m.limit*letGo)
	if loud := peak * m.limit; loud > fullScale {
		m.limit *= fullScale / loud
	}
	from := m.gain
	for ch := range m.gain {
		m.gain[ch] = m.level[ch] * m.limit
	}
	m.out = m.out[:0]
	for i, v := range m.acc {
		g := m.gain[i%channels]
		if k := i / channels; k < glide {
			g = from[i%channels] + (g-from[i%channels])*float32(k)/glide
		}
		x := math.RoundToEven(float64(v * g))
		m.out = binary.LittleEndian.AppendUint16(m.out, uint16(int16(max(-fullScale-1, min(fullScale, x)))))
	}
	m.given += int64(m.period)
	return m.out
}
