// audioplay.go plays through a USB audio function (W60-S06): sound.Output
// on an isochronous endpoint. Groups of packets, 5 ms each, are kept a few
// ahead; each packet carries as many frames as the device's clock wants,
// which a feedback endpoint tells, else as many as the rate says. The
// endpoint runs only while there is sound, and two seconds longer, filled
// with silence. A goroutine of its own starts and stops it, since that
// takes requests to the device; everything else happens as groups leave.
// Never waits with its mutex held. Docs: ADR-0022, ADR-0014.
package usb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"burrow/kernel/sound"
)

const (
	groupTime  = 5 * time.Millisecond
	playAhead  = 4 // groups queued while there is sound
	playLeast  = 2 // with fewer left, silence takes the place of late sound
	playGroups = 8 // the pipe's
	idleTime   = 2 * time.Second
	outBuffers = 16      // of 10 ms, for Space
	fixed      = 1 << 16 // frames in a packet are 16.16
)

var errPulled = errors.New("usb audio: the device is gone")

// player is a playing endpoint.
type player struct {
	dev  *audioDevice
	set  *audioSetting
	rate int
	warn func(string, ...any)
	step atomic.Uint32 // frames a packet, by the device's clock
	kick chan struct{}
	over chan struct{} // closed when it plays no more: gone, or refused

	mu      sync.Mutex
	pipe    IsoPipe // nil: stopped
	packets int     // in a group
	most    int     // frames that fit in a packet
	part    uint32  // of a frame, left from the last packet
	queue   []int16 // stereo
	sent    []int   // frames of sound in each group on its way
	silence int     // frames since there was sound
	gone    bool
	changed chan struct{}
	raw     []byte
}

func newPlayer(dev *audioDevice, s *audioSetting, rate int, warn func(string, ...any)) *player {
	p := &player{dev: dev, set: s, rate: rate, warn: warn, kick: make(chan struct{}, 1), over: make(chan struct{}), changed: make(chan struct{})}
	go p.run()
	return p
}

// run starts and stops the endpoint, until the device is gone.
func (p *player) run() {
	defer close(p.over)
	gone := goneOf(p.dev)
	for {
		select {
		case <-gone:
			p.end()
			return
		case <-p.kick:
		}
		p.mu.Lock()
		on, wanted, idle := p.pipe != nil, len(p.queue) > 0, p.silence > p.frames(idleTime)
		p.mu.Unlock()
		switch {
		case !on && wanted:
			if err := p.begin(); err != nil {
				p.warn("playing: %v", err)
				p.end()
				return
			}
		case on && idle && !wanted:
			p.halt()
		}
	}
}

func (p *player) frames(d time.Duration) int { return int(d * time.Duration(p.rate) / time.Second) }

// begin opens the endpoints and sends the first groups.
func (p *player) begin() error {
	packets := p.dev.groupOf(p.set.data)
	pipe, err := p.dev.OpenIso(p.set.data, IsoPlan{Packets: packets, Groups: playGroups, Done: p.left})
	if err != nil {
		return err
	}
	perSecond := int(time.Second / pipe.Interval())
	nominal := uint32(uint64(p.rate) * fixed / uint64(perSecond))
	most := pipe.PacketBytes() / (p.set.channels * p.set.bytes)
	if int(nominal+fixed-1)/fixed > most {
		pipe.Close()
		return fmt.Errorf("%d Hz do not fit in packets of %d bytes", p.rate, pipe.PacketBytes())
	}
	p.step.Store(nominal)
	if err := p.dev.start(p.set, p.rate); err != nil {
		pipe.Close()
		return err
	}
	feedback := p.listen(nominal, pipe.Interval())
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pipe, p.packets, p.most, p.silence, p.sent = &withFeedback{pipe, feedback}, packets, most, 0, nil
	p.fill()
	return nil
}

// withFeedback closes both pipes.
type withFeedback struct {
	IsoPipe
	feedback IsoPipe // nil: the device follows the bus
}

func (w *withFeedback) Close() {
	w.IsoPipe.Close()
	if w.feedback != nil {
		w.feedback.Close()
	}
}

// listen follows the device's clock: frames a frame (1 ms) in 10.14 bits at
// full speed, a microframe in 16.16 above (USB 2.0 §5.12.4.2). A value far
// from the rate is not believed.
func (p *player) listen(nominal uint32, interval time.Duration) IsoPipe {
	if p.set.feedback == nil {
		return nil
	}
	got := func(b []byte) {
		var v uint64
		switch {
		case len(b) == 3:
			v = uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16
			v = v << 2 * uint64(interval) / uint64(time.Millisecond)
		case len(b) >= 4:
			v = uint64(binary.LittleEndian.Uint32(b)) * uint64(interval) / uint64(125*time.Microsecond)
		}
		if off := uint64(nominal / 8); v+off >= uint64(nominal) && v <= uint64(nominal)+off {
			p.step.Store(uint32(v))
		}
	}
	pipe, err := p.dev.OpenIso(*p.set.feedback, IsoPlan{Packets: 1, Groups: 8, Got: got})
	if err != nil {
		p.warn("the device's clock: %v; playing by the bus's", err)
		return nil
	}
	pipe.Listen()
	return pipe
}

// halt stops the endpoint until there is sound again.
func (p *player) halt() {
	p.mu.Lock()
	pipe := p.pipe
	p.pipe, p.sent = nil, nil
	late := len(p.queue) > 0
	p.mu.Unlock()
	pipe.Close()
	p.dev.stop(p.set)
	if late { // sound came in between
		p.poke()
	}
}

// end is for good.
func (p *player) end() {
	p.mu.Lock()
	pipe := p.pipe
	p.pipe, p.gone, p.queue, p.sent = nil, true, nil, nil
	p.wake()
	p.mu.Unlock()
	if pipe != nil {
		pipe.Close()
	}
}

func (p *player) poke() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

func (p *player) wake() {
	close(p.changed)
	p.changed = make(chan struct{})
}

// left: a group is out of the queue; the next goes in.
func (p *player) left() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipe == nil {
		return
	}
	if len(p.sent) > 0 {
		p.sent = p.sent[1:]
	}
	p.fill()
	p.wake()
}

// fill queues groups while there is sound, and silence only so that the
// endpoint does not run dry. The mutex is held.
func (p *player) fill() {
	for p.pipe.Queued() < playAhead {
		sizes, frames, part := p.group()
		have := len(p.queue) / 2
		if have < frames && p.pipe.Queued() >= playLeast {
			return
		}
		if have == 0 && p.silence > p.frames(idleTime) {
			p.poke()
			return
		}
		heard := min(have, frames)
		p.raw = encodePCM(p.raw[:0], p.queue[:2*heard], p.set.channels, p.set.bytes)
		p.raw = append(p.raw, make([]byte, (frames-heard)*p.set.channels*p.set.bytes)...)
		if !p.pipe.Send(p.raw, sizes) {
			return
		}
		p.part = part
		p.queue = append(p.queue[:0], p.queue[2*heard:]...)
		p.sent = append(p.sent, heard)
		if p.silence += frames; heard > 0 {
			p.silence = 0
		}
	}
}

// group is the next group's packets in bytes, and the frames in them all.
func (p *player) group() (sizes []int, frames int, part uint32) {
	part = p.part
	step := p.step.Load()
	for range p.packets {
		part += step
		n := min(int(part/fixed), p.most)
		part -= uint32(n) * fixed
		part = min(part, 2*fixed) // what did not fit is not owed for ever
		sizes = append(sizes, n*p.set.channels*p.set.bytes)
		frames += n
	}
	return sizes, frames, part
}

// encodePCM puts stereo frames into the device's samples: more channels are
// silent, one is both sides' mean.
func encodePCM(out []byte, in []int16, channels, bytes int) []byte {
	for i := 0; i+1 < len(in); i += 2 {
		for ch := range channels {
			v := int16(0)
			switch {
			case channels == 1:
				v = int16((int(in[i]) + int(in[i+1])) / 2)
			case ch < 2:
				v = in[i+ch]
			}
			for range bytes - 2 {
				out = append(out, 0)
			}
			out = append(out, byte(v), byte(uint16(v)>>8))
		}
	}
	return out
}

// SetRate: the clock's rate was chosen when the device was found.
func (p *player) SetRate(int) int { return p.rate }

func (p *player) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone {
		return 0, errPulled
	}
	for i := 0; i+1 < len(b); i += 2 {
		p.queue = append(p.queue, int16(binary.LittleEndian.Uint16(b[i:])))
	}
	if p.pipe == nil {
		p.poke()
	} else {
		p.fill()
	}
	return len(b), nil
}

func (p *player) Delay() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(p.queue) / 2
	for _, s := range p.sent {
		n += s
	}
	return n * sound.CardFrameBytes
}

func (p *player) Space() (free, total, size int) {
	size = p.rate / 100 * sound.CardFrameBytes
	return outBuffers - min(outBuffers, (p.Delay()+size-1)/size), outBuffers, size
}

func (p *player) Drain() {
	for {
		changed := p.Changed()
		if p.Delay() == 0 {
			return
		}
		<-changed
	}
}

func (p *player) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queue = p.queue[:0]
	clear(p.sent) // on its way: silence, as far as anyone counts
	p.wake()
}

func (p *player) Changed() <-chan struct{} { p.mu.Lock(); defer p.mu.Unlock(); return p.changed }
