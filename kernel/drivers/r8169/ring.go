package r8169

// Descriptor rings (RTL8169 datasheet 6.2-6.3, Linux's RxDesc and TxDesc):
// 16-byte descriptors, opts1 (ownership, ring end, first and last
// fragment, length), opts2 (VLAN, unused here) and the buffer's 64-bit
// address. The card owns a descriptor while opts1's own bit is set and
// clears it when done; the driver sets it to hand one over, writing opts1
// last. The last descriptor carries RingEnd, which is how the card wraps.
// A received length counts the 4-byte CRC, which the card leaves in the
// buffer. Ring (256-byte aligned) and buffers are pages from DMAPage:
// physical, never moved.

import (
	"encoding/binary"
	"fmt"
	"sync/atomic"
	"unsafe"
)

const (
	PageBytes   = 4096
	descBytes   = 16
	bufBytes    = 2048 // two buffers to a page; RxMaxSize says the same
	RingEntries = 64   // up to 1024 allowed

	crcBytes  = 4
	minFrame  = 60 // without the CRC; short frames are padded here
	descOwn   = 1 << 31
	descEnd   = 1 << 30 // RingEnd
	descFirst = 1 << 29
	descLast  = 1 << 28
	descLen   = 0x3FFF
	rxError   = 1 << 21 // RxRES: the frame had an error (CRC, runt, too long)
)

// DMAPage hands out one zeroed page the card can reach: its physical
// address and its bytes.
type DMAPage func() (pa uint64, mem []byte, err error)

type ring struct {
	desc   []byte // RingEntries descriptors
	descPA uint64
	buf    [RingEntries][]byte
	bufPA  [RingEntries]uint64
	next   int // receive: the next to read; transmit: the next free
	clean  int // transmit: the oldest not yet seen done
}

func newRing(page DMAPage) (*ring, error) {
	r := &ring{}
	var err error
	if r.descPA, r.desc, err = page(); err != nil {
		return nil, fmt.Errorf("descriptor ring: %w", err)
	}
	r.desc = r.desc[:RingEntries*descBytes]
	for i := 0; i < RingEntries; i += PageBytes / bufBytes {
		pa, mem, err := page()
		if err != nil {
			return nil, fmt.Errorf("buffers: %w", err)
		}
		for j := 0; j < PageBytes/bufBytes; j++ {
			r.buf[i+j] = mem[j*bufBytes : (j+1)*bufBytes]
			r.bufPA[i+j] = pa + uint64(j*bufBytes)
		}
	}
	for i := 0; i < RingEntries; i++ {
		binary.LittleEndian.PutUint64(r.d(i)[8:], r.bufPA[i])
	}
	return r, nil
}

func (r *ring) d(i int) []byte { return r.desc[i*descBytes : (i+1)*descBytes] }

func (r *ring) opts1(i int) uint32 {
	return atomic.LoadUint32((*uint32)(unsafe.Pointer(&r.d(i)[0])))
}

// give hands descriptor i to the card with opts1 v (RingEnd added on the
// last), opts2 cleared first: the own bit is the last thing written.
func (r *ring) give(i int, v uint32) {
	if i == RingEntries-1 {
		v |= descEnd
	}
	binary.LittleEndian.PutUint32(r.d(i)[4:], 0)
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&r.d(i)[0])), v|descOwn)
}

// armRX gives every descriptor its buffer for receiving.
func (r *ring) armRX() {
	for i := 0; i < RingEntries; i++ {
		r.give(i, bufBytes)
	}
}

// received returns the frame in descriptor next if the card is done with
// it (whole, without errors, its CRC cut off), whether there was one at
// all, and gives the descriptor back to the card.
func (r *ring) received() (frame []byte, done bool) {
	o := r.opts1(r.next)
	if o&descOwn != 0 {
		return nil, false
	}
	n := int(o & descLen)
	whole := o&(descFirst|descLast) == descFirst|descLast
	if whole && o&rxError == 0 && n > crcBytes && n <= bufBytes {
		frame = append([]byte(nil), r.buf[r.next][:n-crcBytes]...)
	}
	r.give(r.next, bufBytes)
	r.next = (r.next + 1) % RingEntries
	return frame, true
}

// queue puts frame into the next free transmit descriptor, padded to the
// shortest Ethernet frame, or reports that the ring is full (one slot
// always stays empty, so next == clean means idle).
func (r *ring) queue(frame []byte) bool {
	r.reclaim()
	if (r.next+1)%RingEntries == r.clean {
		return false
	}
	n := copy(r.buf[r.next], frame)
	if n < minFrame {
		clear(r.buf[r.next][n:minFrame])
		n = minFrame
	}
	r.give(r.next, descFirst|descLast|uint32(n))
	r.next = (r.next + 1) % RingEntries
	return true
}

// reclaim moves clean past every descriptor the card has sent.
func (r *ring) reclaim() {
	for r.clean != r.next && r.opts1(r.clean)&descOwn == 0 {
		r.clean = (r.clean + 1) % RingEntries
	}
}
