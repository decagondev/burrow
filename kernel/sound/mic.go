// mic.go is the recording side (W60-S04): what a card's microphone hears,
// given to every program that listens, each at its own rate and in its own
// format. The card records only while somebody listens. A program that does
// not read in time loses the oldest sound, never the newest, and never
// holds up the others. The card is an Input; nothing here touches it
// directly. Docs: ADR-0022, docs/man/man4/dsp.4.
package sound

import (
	"encoding/binary"
	"math"
	"sync"
	"syscall"
	"time"
)

// Input is a card's recording side.
type Input interface {
	// Start has the card record and give got its frames (16-bit stereo) as
	// they come, a period at a time, until Stop; it returns the rate.
	Start(got func(frames []byte)) (hz int, err error)
	Stop()
}

// Mic is one card's microphone.
type Mic struct {
	mu     sync.Mutex // the ears and their buffers
	in     Input
	absent bool // no microphone: in is silence for who was listening when it went
	rate   int
	ears   map[*ear]struct{}
	level  [channels]float32 // /dev/mixer's
	starts sync.Mutex        // one Start or Stop at a time; taken before mu
}

// NewMic is the recording side of a card.
func NewMic(in Input) *Mic {
	return &Mic{in: in, ears: map[*ear]struct{}{}, level: [channels]float32{1, 1}}
}

func (m *Mic) setLevel(left, right float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.level = [channels]float32{left, right}
}

// ear is one program listening.
type ear struct {
	m       *Mic
	rate    int    // the program's
	poke    func() // tells the program's pollers that there is more
	r       resampler
	acc     []float32
	buf     []int16 // interleaved, at the program's rate
	most    int     // frames buf may hold
	taken   int     // frames there have been
	lost    int     // of those, dropped unread
	over    bool    // closed
	changed chan struct{}
}

// listen starts a program's ear at rate, with room for most frames, and
// the card if this is the first. poke is called whenever there is more.
func (m *Mic) listen(rate, most int, poke func()) (*ear, error) {
	m.starts.Lock()
	defer m.starts.Unlock()
	if m.absent {
		return nil, syscall.EINVAL
	}
	if len(m.ears) == 0 {
		hz, err := m.in.Start(m.heard)
		if err != nil {
			return nil, err
		}
		m.rate = hz
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := &ear{m: m, rate: rate, poke: poke, r: newResampler(m.rate, rate), most: most, changed: make(chan struct{})}
	m.ears[e] = struct{}{}
	return e, nil
}

// use has another card record from now on, or none (nil): who is listening
// hears that one, or silence (W60-S06).
func (m *Mic) use(in Input) {
	m.starts.Lock()
	defer m.starts.Unlock()
	m.mu.Lock()
	old, on := m.in, len(m.ears) > 0
	m.mu.Unlock()
	if in == old {
		return
	}
	if on {
		old.Stop()
	}
	absent := in == nil
	if absent {
		in = newQuiet()
	}
	var hz int
	if on {
		var err error
		if hz, err = in.Start(m.heard); err != nil { // silence, not an error in the middle of a call
			q := newQuiet()
			hz, _ = q.Start(m.heard)
			in = q
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.in, m.absent = in, absent
	if on && hz != m.rate {
		m.rate = hz
		for e := range m.ears {
			e.r = newResampler(hz, e.rate)
		}
	}
}

// present says whether there is a microphone.
func (m *Mic) present() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.absent
}

// close ends the ear, and the card's recording with the last one.
func (e *ear) close() {
	m := e.m
	m.starts.Lock()
	defer m.starts.Unlock()
	m.mu.Lock()
	delete(m.ears, e)
	e.over = true
	e.wake()
	last := len(m.ears) == 0
	m.mu.Unlock()
	if last {
		m.in.Stop()
	}
}

// heard takes the card's next frames.
func (m *Mic) heard(frames []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := make([]int16, len(frames)/2)
	for i := range in {
		v := float32(int16(binary.LittleEndian.Uint16(frames[2*i:]))) * m.level[i%channels]
		in[i] = int16(math.RoundToEven(float64(v)))
	}
	for e := range m.ears {
		e.hear(in)
	}
}

func (e *ear) hear(in []int16) {
	e.r.hist = append(e.r.hist, in...)
	n := e.r.can()
	if n == 0 {
		return
	}
	if cap(e.acc) < n*channels {
		e.acc = make([]float32, n*channels)
	}
	acc := e.acc[:n*channels]
	clear(acc)
	e.r.add(acc)
	for _, v := range acc {
		e.buf = append(e.buf, int16(math.RoundToEven(float64(max(-fullScale-1, min(fullScale, v))))))
	}
	e.taken += n
	if over := len(e.buf)/channels - e.most; over > 0 {
		e.buf = append(e.buf[:0], e.buf[over*channels:]...)
		e.lost += over
	}
	e.wake()
	e.poke()
}

// wake lets a waiting read look again. Caller holds the mutex.
func (e *ear) wake() {
	close(e.changed)
	e.changed = make(chan struct{})
}

// read is up to n frames, waiting for all of them unless now. It returns
// fewer when the caller is called away or nothing comes.
func (e *ear) read(n int, now bool, away <-chan struct{}) ([]int16, error) {
	var out []int16
	for {
		e.m.mu.Lock()
		k := min(n-len(out)/channels, len(e.buf)/channels)
		out = append(out, e.buf[:k*channels]...)
		e.buf = append(e.buf[:0], e.buf[k*channels:]...)
		changed, over := e.changed, e.over
		e.m.mu.Unlock()
		if len(out) == n*channels || now || over {
			return out, nil
		}
		t := time.NewTimer(stallLimit)
		select {
		case <-changed:
			t.Stop()
		case <-away:
			t.Stop()
			return out, syscall.EINTR
		case <-t.C:
			return out, syscall.EIO
		}
	}
}

// dropLaps loses whole buffers of ring frames, the oldest, until less than
// one waits. The pointer they were counted in stands where it stood.
func (e *ear) dropLaps(ring int) {
	e.m.mu.Lock()
	defer e.m.mu.Unlock()
	if n := len(e.buf) / channels / ring * ring; n > 0 {
		e.buf = append(e.buf[:0], e.buf[n*channels:]...)
		e.lost += n
	}
}

// waiting is the frames there to be read, and all there have been but for
// those that were lost: what is read adds up to the second.
func (e *ear) waiting() (frames, taken int) {
	e.m.mu.Lock()
	defer e.m.mu.Unlock()
	return len(e.buf) / channels, e.taken - e.lost
}

// can is how many frames the queued ones make.
func (r *resampler) can() int {
	q := r.queued()
	if q == 0 {
		return 0
	}
	return max(0, min(((q+1)*r.f.up-1-r.at)/r.f.down, (q*r.f.up-1-r.at)/r.f.down+1))
}
