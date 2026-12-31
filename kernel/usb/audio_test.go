package usb

// audio_test.go - W60-S06: playing and recording on a device whose endpoints
// the test runs by hand: what is sent when, by whose clock, what a program
// is told is still to come, silence, idling, losses, and being pulled out.

import (
	"encoding/binary"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// fakeAudio is a device with audio functions: it records the requests and
// answers those in answers.
type fakeAudio struct {
	mu      sync.Mutex
	asked   []string
	answers map[string][]byte
	pipes   map[uint8]*fakeIso
	gone    chan struct{}
}

func newFakeAudio() *fakeAudio {
	return &fakeAudio{answers: map[string][]byte{}, pipes: map[uint8]*fakeIso{}, gone: make(chan struct{})}
}

func (f *fakeAudio) Gone() <-chan struct{}              { return f.gone }
func (f *fakeAudio) Open(Endpoint) (Pipe, error)        { return nil, ErrStall }
func (f *fakeAudio) IsoInterval(Endpoint) time.Duration { return time.Millisecond }

func (f *fakeAudio) Control(s Setup, data []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := fmt.Sprintf("%02x %02x %04x %04x", s.RequestType, s.Request, s.Value, s.Index)
	if s.In() {
		a, ok := f.answers[name]
		if !ok {
			return 0, ErrStall
		}
		return copy(data, a), nil
	}
	f.asked = append(f.asked, fmt.Sprintf("%s %x", name, data))
	return len(data), nil
}

func (f *fakeAudio) said(what string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.asked, what)
}

func (f *fakeAudio) OpenIso(ep Endpoint, plan IsoPlan) (IsoPipe, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &fakeIso{plan: plan, bytes: int(ep.MaxPacket)}
	f.pipes[ep.Address] = p
	return p, nil
}

func (f *fakeAudio) pipe(addr uint8) *fakeIso { f.mu.Lock(); defer f.mu.Unlock(); return f.pipes[addr] }

type fakeIso struct {
	mu     sync.Mutex
	plan   IsoPlan
	bytes  int
	groups [][]byte // queued
	sizes  [][]int
	on     bool
	closed bool
}

func (p *fakeIso) PacketBytes() int        { return p.bytes }
func (p *fakeIso) Interval() time.Duration { return time.Millisecond }
func (p *fakeIso) Queued() int             { p.mu.Lock(); defer p.mu.Unlock(); return len(p.groups) }
func (p *fakeIso) Listen()                 { p.mu.Lock(); defer p.mu.Unlock(); p.on = true }
func (p *fakeIso) Close()                  { p.mu.Lock(); defer p.mu.Unlock(); p.closed = true }
func (p *fakeIso) isClosed() bool          { p.mu.Lock(); defer p.mu.Unlock(); return p.closed }

func (p *fakeIso) Send(data []byte, sizes []int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.groups) == p.plan.Groups {
		return false
	}
	p.groups = append(p.groups, slices.Clone(data))
	p.sizes = append(p.sizes, slices.Clone(sizes))
	return true
}

// leave takes the oldest group off, as the bus does, and returns it.
func (p *fakeIso) leave() ([]byte, []int) {
	p.mu.Lock()
	if len(p.groups) == 0 {
		p.mu.Unlock()
		return nil, nil
	}
	g, s := p.groups[0], p.sizes[0]
	p.groups, p.sizes = p.groups[1:], p.sizes[1:]
	p.mu.Unlock()
	p.plan.Done()
	return g, s
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

func openReal(t *testing.T, name string, d *fakeAudio) (*player, *recorder) {
	t.Helper()
	c := realConfig(t, name)
	ctl, _ := c.Interface(0)
	p, r, err := openAudio(d, c, ctl, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	return p, r
}

// ramp is frames counting up from 1, left and right alike.
func ramp(from, frames int) []byte {
	var b []byte
	for i := range frames {
		v := uint16(from + i)
		b = binary.LittleEndian.AppendUint16(b, v)
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	return b
}

func TestAudioRazerPlays(t *testing.T) {
	d := newFakeAudio()
	d.answers["a1 82 0201 0200"] = []byte{0x00, 0xDB} // -37 dB
	d.answers["a1 83 0201 0200"] = []byte{0x00, 0x00}
	d.answers["a1 81 0201 0200"] = []byte{0x00, 0xDB}
	p, _ := openReal(t, "razer-headset", d)
	for _, want := range []string{"21 01 0100 0200 00", "21 01 0201 0200 00ec", "21 01 0100 0300 00"} {
		if !d.said(want) {
			t.Errorf("not asked: %s (asked %q)", want, d.asked)
		}
	}
	if p.SetRate(44100) != 48000 {
		t.Error("the rate is not the device's")
	}
	p.Write(ramp(1, 480))
	eventually(t, "it plays", func() bool { return d.pipe(2) != nil && d.pipe(2).Queued() > 0 })
	if !d.said("01 0b 0002 0002 ") || !d.said("22 01 0100 0002 80bb00") {
		t.Errorf("setting and rate not asked: %q", d.asked)
	}
	if got := p.Delay(); got != 480*4 {
		t.Errorf("%d bytes still to come, want all", got)
	}
	iso := d.pipe(2)
	if n := iso.Queued(); n != 2 {
		t.Errorf("%d groups queued of 10 ms, want 2", n)
	}
	a, sizes := iso.leave()
	b, _ := iso.leave()
	if !slices.Equal(append(a, b...), ramp(1, 480)) || !slices.Equal(sizes, []int{192, 192, 192, 192, 192}) {
		t.Errorf("not what was written, in packets of %v", sizes)
	}
	if got := p.Delay(); got != 0 {
		t.Errorf("%d bytes still to come after both groups left", got)
	}
	if n := iso.Queued(); n != playLeast {
		t.Errorf("%d groups of silence queued, want %d", n, playLeast)
	}
	c, _ := iso.leave()
	if !slices.Equal(c, make([]byte, 240*4)) {
		t.Error("not silence when there is no sound")
	}
	for range 500 { // two seconds of it, and more
		iso.leave()
	}
	eventually(t, "it stops when nothing plays", func() bool { return iso.isClosed() && d.said("01 0b 0000 0002 ") })
	p.Write(ramp(1, 480))
	eventually(t, "it starts again", func() bool { return d.pipe(2) != iso && d.pipe(2).Queued() > 0 })
}

func khadas() *fakeAudio {
	d := newFakeAudio()
	d.answers["a1 02 0100 2900"] = append([]byte{2, 0},
		append(binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, 44100), 44100),
			append([]byte{0, 0, 0, 0}, append(binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, 48000), 192000),
				0, 0, 0, 0)...)...)...)
	d.answers["a1 01 0100 2900"] = []byte{0x44, 0xAC, 0, 0}
	return d
}

func TestAudioKhadasFollowsItsClock(t *testing.T) {
	d := khadas()
	p, r := openReal(t, "khadas-tone2", d)
	if r != nil {
		t.Error("it has no microphone")
	}
	if p.rate != 48000 || !d.said("21 01 0100 2800 01") || !d.said("21 01 0100 2900 80bb0000") {
		t.Errorf("%d Hz, asked %q", p.rate, d.asked)
	}
	p.Write(ramp(1, 48000))
	eventually(t, "it plays", func() bool { return d.pipe(1) != nil && d.pipe(1).Queued() == playAhead })
	iso, clock := d.pipe(1), d.pipe(0x81)
	count := func(groups int) (n int) {
		for range groups {
			b, _ := iso.leave()
			n += len(b) / 8
		}
		return n
	}
	b, _ := iso.leave()
	if v := binary.LittleEndian.Uint32(b[8*9:]); v != 10<<16 {
		t.Errorf("the tenth frame's left is %#x, want 10 in the upper half", v)
	}
	if n := count(20); n != 20*240 {
		t.Errorf("%d frames in 100 ms", n)
	}
	// 48.5 frames in 1 ms, told as frames in a microframe
	fast := binary.LittleEndian.AppendUint32(nil, uint32(48.5*65536/8))
	clock.plan.Got(fast)
	clock.plan.Got([]byte{0, 0, 0, 0}) // nonsense, and an empty packet
	clock.plan.Got([]byte{})
	clock.plan.Got(nil)
	count(playAhead)
	if n := count(20); n != 4850 {
		t.Errorf("%d frames in 100 ms by the device's clock, want 4850", n)
	}
}

func TestAudioPulledOut(t *testing.T) {
	d := newFakeAudio()
	p, _ := openReal(t, "razer-headset", d)
	p.Write(ramp(1, 4800))
	eventually(t, "it plays", func() bool { return d.pipe(2) != nil && d.pipe(2).Queued() > 0 })
	drained := make(chan struct{})
	go func() { p.Drain(); close(drained) }()
	close(d.gone)
	for _, c := range []chan struct{}{drained, p.over} {
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal("it waits for a device that is gone")
		}
	}
	if _, err := p.Write(ramp(1, 480)); err == nil || p.Delay() != 0 || !d.pipe(2).isClosed() {
		t.Errorf("after it: %v, %d to come", err, p.Delay())
	}
}

func TestAudioRazerRecords(t *testing.T) {
	d := newFakeAudio()
	_, r := openReal(t, "razer-headset", d)
	var got []byte
	rate, err := r.Start(func(b []byte) {
		if len(b) != 1920 {
			t.Errorf("%d bytes at once", len(b))
		}
		got = append(got, b...)
	})
	if rate != 48000 || err != nil {
		t.Fatal(rate, err)
	}
	mic := d.pipe(0x81)
	if !mic.on || !d.said("01 0b 0001 0001 ") || !d.said("22 01 0100 0081 80bb00") {
		t.Errorf("not listening; asked %q", d.asked)
	}
	var want []byte
	for i := range 20 {
		if i == 7 { // lost on the way
			mic.plan.Got(nil)
			want = append(want, make([]byte, 48*4)...)
			continue
		}
		var mono []byte
		for _, v := range []int{1, 2} {
			for k := range 24 {
				mono = binary.LittleEndian.AppendUint16(mono, uint16(i*100+v*30+k))
			}
		}
		mic.plan.Got(mono)
		want = decodePCM(want, mono, 1, 2)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%d bytes, not the %d that were sent", len(got), len(want))
	}
	r.Stop()
	r.Stop()
	if !mic.isClosed() || !d.said("01 0b 0000 0001 ") {
		t.Error("it still listens")
	}
}

func TestPCMOfOtherShapes(t *testing.T) {
	in := []int16{100, -300, 1, 2}
	if got := encodePCM(nil, in, 1, 2); !slices.Equal(got, []byte{0x9C, 0xFF, 1, 0}) {
		t.Errorf("one channel: %x", got)
	}
	if got := encodePCM(nil, in[:2], 4, 3); !slices.Equal(got, []byte{0, 100, 0, 0, 0xD4, 0xFE, 0, 0, 0, 0, 0, 0}) {
		t.Errorf("four channels of 24 bits: %x", got)
	}
	if got := decodePCM(nil, []byte{9, 100, 0, 9, 0xD4, 0xFE, 9, 9, 9, 7}, 3, 3); !slices.Equal(got, []byte{100, 0, 0xD4, 0xFE}) {
		t.Errorf("from three channels of 24 bits: %x", got)
	}
}
