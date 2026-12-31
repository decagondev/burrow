package sound

import (
	"encoding/binary"
	"math"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeMic is a card's recording side; the test says what it hears.
type fakeMic struct {
	mu     sync.Mutex
	rate   int
	got    func([]byte)
	starts int
}

func (f *fakeMic) Start(got func([]byte)) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = got
	f.starts++
	return f.rate, nil
}
func (f *fakeMic) Stop() { f.mu.Lock(); defer f.mu.Unlock(); f.got = nil }

func (f *fakeMic) on() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.got != nil }

func (f *fakeMic) hear(v []int16) { f.got(pcm(v)) }

// sine is frames of hz at rate, both sides alike.
func sine(hz float64, rate, frames, from int) []int16 {
	out := make([]int16, 0, 2*frames)
	for i := range frames {
		v := int16(10000 * math.Sin(2*math.Pi*hz*float64(from+i)/float64(rate)))
		out = append(out, v, v)
	}
	return out
}

func recorder(t *testing.T, in *fakeMic, mic *Mic, format, ch, rate int) *handle {
	t.Helper()
	dev, err := NewDSP(newMix(newCard()), mic).Open()
	if err != nil {
		t.Fatal(err)
	}
	h := dev.(*handle)
	ioctlInt(t, h, SNDCTL_DSP_SETFMT, format)
	ioctlInt(t, h, SNDCTL_DSP_CHANNELS, ch)
	ioctlInt(t, h, SNDCTL_DSP_SPEED, rate)
	return h
}

func numbers(b []byte) []int16 {
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return out
}

// W60-S04: the card records only while somebody listens, two programs hear
// the same in their own formats, and at the card's rate bit for bit.
func TestMicIsHeardByAll(t *testing.T) {
	in := &fakeMic{rate: 48000}
	mic := NewMic(in)
	a := recorder(t, in, mic, AFMT_S16_LE, 2, 48000)
	b := recorder(t, in, mic, AFMT_U8, 1, 48000)
	if in.on() {
		t.Fatal("the card records before anybody listens")
	}
	for _, h := range []*handle{a, b} {
		ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, enableInput)
	}
	if !in.on() || in.starts != 1 {
		t.Fatalf("started %d times", in.starts)
	}
	in.hear([]int16{256, 512, -256, -512})
	buf := make([]byte, 8)
	if n, err := a.Read(buf); n != 8 || err != nil || !slices.Equal(numbers(buf), []int16{256, 512, -256, -512}) {
		t.Errorf("16-bit stereo: %d %v %v", n, err, numbers(buf))
	}
	if n, err := b.Read(buf[:2]); n != 2 || err != nil || buf[0] != 129 || buf[1] != 126 {
		t.Errorf("8-bit mono: %d %v % d", n, err, buf[:2])
	}
	a.Close()
	if !in.on() {
		t.Error("the first to leave stopped the other's sound")
	}
	b.Close()
	if in.on() {
		t.Error("the card records with nobody listening")
	}
}

// What is read is what was heard, at another rate, in pieces of any size.
func TestMicAtAnotherRate(t *testing.T) {
	in := &fakeMic{rate: 48000}
	h := recorder(t, in, NewMic(in), AFMT_S16_LE, 1, 16000)
	ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, enableInput)
	for i := range 20 { // 0.2 s of 440 Hz
		in.hear(sine(440, 48000, 480, i*480))
	}
	var got []byte
	for buf := make([]byte, 333); ; {
		n, err := h.ReadNow(buf)
		if err == syscall.EAGAIN {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, buf[:n]...)
	}
	v := numbers(got)
	if len(v) < 3180 || len(v) > 3200 {
		t.Fatalf("%d samples of 0.2 s at 16000 Hz", len(v))
	}
	v = v[800:2400] // 0.1 s, 44 periods, past the filter's start
	var re, im float64
	for i, s := range v {
		re += float64(s) * math.Cos(2*math.Pi*440*float64(i)/16000)
		im += float64(s) * math.Sin(2*math.Pi*440*float64(i)/16000)
	}
	if a := 2 * math.Hypot(re, im) / float64(len(v)); a < 9900 || a > 10100 {
		t.Errorf("440 Hz at %.0f, want 10000", a)
	}
}

// A slow reader loses the oldest, and the pointer adds up with what is read.
func TestMicKeepsTheNewest(t *testing.T) {
	in := &fakeMic{rate: 48000}
	h := recorder(t, in, NewMic(in), AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, enableInput)
	e := h.ear
	for i := range int16(100) {
		in.hear(slices.Repeat([]int16{i}, 960))
	}
	waiting, taken := e.waiting()
	if waiting != defaultFrag*defaultFrags || taken != waiting || e.lost != 48000-waiting {
		t.Fatalf("%d frames wait of %d, %d lost", waiting, taken, e.lost)
	}
	buf := make([]byte, 4*waiting)
	h.Read(buf)
	if v := numbers(buf); v[len(v)-1] != 99 {
		t.Errorf("the last frame read is %d", v[len(v)-1])
	}
}

// A read waits for all it asked for and can be called away; pollers hear of
// news; a rate changed in between starts again.
func TestMicReadWaits(t *testing.T) {
	in := &fakeMic{rate: 48000}
	h := recorder(t, in, NewMic(in), AFMT_S16_LE, 2, 48000)
	if _, err := h.ReadNow(make([]byte, 4)); err != syscall.EAGAIN || !in.on() {
		t.Errorf("ReadNow with nothing: %v", err)
	}
	rev, changed := h.Poll()
	if rev&pollIn != 0 {
		t.Error("readable with nothing heard")
	}
	in.hear(make([]int16, 4))
	select {
	case <-changed:
	default:
		t.Error("the poller was not woken")
	}
	if rev, _ := h.Poll(); rev&pollIn == 0 {
		t.Error("not readable")
	}
	done := make(chan int)
	go func() { n, _ := h.Read(make([]byte, 16)); done <- n }()
	select {
	case n := <-done:
		t.Fatalf("a read of 4 frames returned %d bytes for 2", n)
	case <-time.After(20 * time.Millisecond):
	}
	in.hear(make([]int16, 4))
	if n := <-done; n != 16 {
		t.Errorf("read %d", n)
	}
	away := make(chan struct{})
	close(away)
	if _, err := h.ReadCancel(make([]byte, 4), away); err != syscall.EINTR {
		t.Errorf("called away: %v", err)
	}
	ioctlInt(t, h, SNDCTL_DSP_SPEED, 16000)
	h.ReadNow(make([]byte, 4))
	if h.ear.rate != 16000 || in.starts != 2 {
		t.Errorf("listens at %d Hz, started %d times", h.ear.rate, in.starts)
	}
}

// Output held by the trigger is played once it says so; a card that only
// plays refuses to read.
func TestTriggerAndNoMic(t *testing.T) {
	c := newCard()
	m := newMix(c)
	h := opened(t, m, AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, 0)
	h.Write(make([]byte, 4*fakePeriod))
	m.fill(time.Now())
	if len(c.got) != 0 || ioctlInt(t, h, SNDCTL_DSP_GETTRIGGER, 0) != 0 {
		t.Error("played while held")
	}
	ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, enableOutput)
	m.fill(time.Now())
	if len(c.got) < 2*fakePeriod { // and silence after it
		t.Errorf("played %d samples once let go", len(c.got))
	}
	if _, err := h.Read(make([]byte, 4)); err != syscall.EINVAL {
		t.Errorf("read without a microphone: %v", err)
	}
}

// can is the most frames that need no more than what is queued.
func TestResamplerCan(t *testing.T) {
	for _, k := range [][2]int{{48000, 48000}, {48000, 16000}, {48000, 44100}, {44100, 48000}, {48000, 8000}, {16000, 48000}} {
		r := newResampler(k[0], k[1])
		for q := range 400 {
			for _, at := range []int{0, r.f.up / 2, r.f.up - 1} {
				r.at = at
				r.hist = make([]int16, (r.back()+q)*channels)
				n := r.can()
				if n > 0 && r.needs(n) > q || r.needs(n+1) <= q {
					t.Fatalf("%v, %d queued at phase %d: can %d", k, q, at, n)
				}
			}
		}
	}
}

func TestMixerHasAMicrophone(t *testing.T) {
	mic := NewMic(&fakeMic{})
	m := NewMixer("test", newMix(newCard()), mic)
	_, out, err := mixerCall(t, m, SOUND_MIXER_READ_RECMASK, nil)
	if err != nil || binary.LittleEndian.Uint32(out) != 1<<soundMixerMic {
		t.Errorf("RECMASK %x %v", out, err)
	}
	mixerCall(t, m, mixerWrite(soundMixerMic), le32(50|100<<8))
	if mic.level != [2]float32{0.25, 1} {
		t.Errorf("levels %v", mic.level)
	}
}
