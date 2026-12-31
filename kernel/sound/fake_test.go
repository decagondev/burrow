package sound

import (
	"encoding/binary"
	"sync"
	"testing"
	"time"
)

// fakeCard is a card that keeps every frame it was given and plays them
// when the test says so.
type fakeCard struct {
	mu      sync.Mutex
	rate    int // the one it takes, whatever it is asked (0: any)
	got     []int16
	ahead   int // bytes
	changed chan struct{}
}

const fakePeriod = 480 // frames in one of its buffers

func newCard() *fakeCard { return &fakeCard{changed: make(chan struct{})} }

func (c *fakeCard) SetRate(hz int) int {
	if c.rate != 0 {
		return c.rate
	}
	return hz
}

func (c *fakeCard) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := 0; i < len(p); i += 2 {
		c.got = append(c.got, int16(binary.LittleEndian.Uint16(p[i:])))
	}
	c.ahead += len(p)
	return len(p), nil
}
func (c *fakeCard) Space() (int, int, int) { return 31, 31, fakePeriod * CardFrameBytes }
func (c *fakeCard) Delay() int             { c.mu.Lock(); defer c.mu.Unlock(); return c.ahead }
func (c *fakeCard) Drain()                 {}
func (c *fakeCard) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ahead = 0
	close(c.changed)
	c.changed = make(chan struct{})
}
func (c *fakeCard) Changed() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.changed
}

// play is frames heard.
func (c *fakeCard) play(frames int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ahead = max(0, c.ahead-frames*CardFrameBytes)
	close(c.changed)
	c.changed = make(chan struct{})
}

// left is the left channel of what the card was given.
func (c *fakeCard) left() []int16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]int16, 0, len(c.got)/2)
	for i := 0; i < len(c.got); i += 2 {
		out = append(out, c.got[i])
	}
	return out
}

// playing has the card play on, faster than a real one, until the test ends.
func (c *fakeCard) playing(t *testing.T) {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Microsecond):
				c.play(fakePeriod)
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })
}

// opened is a handle on m with these settings.
func opened(t *testing.T, m *Mix, format, ch, rate int) *handle {
	t.Helper()
	dev, err := NewDSP(m, nil).Open()
	if err != nil {
		t.Fatal(err)
	}
	h := dev.(*handle)
	ioctlInt(t, h, SNDCTL_DSP_SETFMT, format)
	ioctlInt(t, h, SNDCTL_DSP_CHANNELS, ch)
	ioctlInt(t, h, SNDCTL_DSP_SPEED, rate)
	return h
}

// pcm is samples as the bytes a program writes, 16-bit.
func pcm(v []int16) []byte {
	b := make([]byte, 0, 2*len(v))
	for _, s := range v {
		b = binary.LittleEndian.AppendUint16(b, uint16(s))
	}
	return b
}
