// capture.go - the card's PCM-in channel as sound.Input (W60-S04): a ring
// of 32 buffers like the PCM-out one's, which the bus master fills round
// and round while somebody listens. The last valid buffer is kept one
// behind the one being filled, so the channel never halts by itself; if
// nobody came in time and it did (320 ms), what it holds is handed on and
// it starts again. The codec hears its microphone socket. Never allocates
// after New, and hands out card frames only under its own lock.
// Docs: ADR-0022.
package ac97

import (
	"fmt"
	"sync"
	"time"
)

// Capture is one AC'97's recording side.
type Capture struct {
	p     Ports
	bdl   []byte
	bdlPA uint64
	bufs  [Buffers]buffer

	mu   sync.Mutex
	got  func([]byte) // nil: stopped
	next int          // the oldest buffer not handed on
}

// NewCapture sets the recording ring up on a card New has reset.
func NewCapture(p Ports, page DMAPage) (*Capture, error) {
	c := &Capture{p: p}
	var err error
	if c.bdlPA, c.bdl, err = low(page); err != nil {
		return nil, err
	}
	for i := range c.bufs {
		b := &c.bufs[i]
		if b.pa, b.mem, err = low(page); err != nil {
			return nil, err
		}
		d := c.bdl[i*descBytes:]
		le.PutUint32(d, uint32(b.pa))
		le.PutUint16(d[4:], BufferBytes/2) // samples, 16 bits each
		le.PutUint16(d[6:], descIOC)
	}
	p.setMixer(namMic, micZeroDB|micBoost)
	p.setMixer(namRecSelect, recMic)
	p.setMixer(namRecGain, recGain)
	p.setMixer(namADCRate, fixedRate)
	return c, nil
}

// Start has the card record at 48000 Hz.
func (c *Capture) Start(got func([]byte)) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.got != nil {
		return 0, fmt.Errorf("ac97: recording already")
	}
	c.got = got
	c.runLocked()
	return fixedRate, nil
}

// Stop returns when no more frames will be handed on.
func (c *Capture) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = nil
	c.resetLocked()
}

func (c *Capture) resetLocked() {
	c.p.out8(piCR, 0)
	c.p.out8(piCR, crRR)
	for i := 0; i < resetPolls && c.p.in8(piCR)&crRR != 0; i++ {
		time.Sleep(pollBackoff)
	}
}

// runLocked starts the channel at buffer 0.
func (c *Capture) runLocked() {
	c.resetLocked()
	c.p.out32(piBDBAR, uint32(c.bdlPA))
	c.next = 0
	c.p.out8(piLVI, Buffers-1)
	c.p.out8(piCR, crRun|crIOCE|crLVBI)
}

// Interrupt hands on the buffers that are full and says whether the
// channel raised the interrupt.
func (c *Capture) Interrupt() (mine bool) {
	sr := c.p.in16(piSR)
	if sr&srIRQs == 0 {
		return false
	}
	c.p.out16(piSR, sr&srIRQs) // write-1-to-clear
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.got == nil {
		return true
	}
	halted := c.p.in16(piSR)&srDCH != 0
	filling := int(c.p.in8(piCIV))
	for c.next != filling {
		c.passLocked()
	}
	if halted { // the buffer at CIV, the last valid one, is full too
		c.passLocked()
		c.runLocked()
		return true
	}
	c.p.out8(piLVI, uint8((filling+Buffers-1)%Buffers))
	return true
}

func (c *Capture) passLocked() {
	c.got(c.bufs[c.next].mem[:BufferBytes])
	c.next = (c.next + 1) % Buffers
}
