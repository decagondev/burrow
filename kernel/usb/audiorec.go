// audiorec.go records from a USB audio function (W60-S06): sound.Input on
// an isochronous endpoint. The device sends as many frames a packet as its
// clock makes; they are handed on 10 ms at a time. A lost packet is that
// much silence, so that what follows is heard when it was said.
// Docs: ADR-0022, ADR-0014.
package usb

import (
	"encoding/binary"
	"sync"
	"time"

	"burrow/kernel/sound"
)

const recordGroups = 16 // of 5 ms: how late the kernel may be

// recorder is a recording endpoint.
type recorder struct {
	dev  *audioDevice
	set  *audioSetting
	rate int

	mu   sync.Mutex // starts and stops
	pipe IsoPipe

	// the packets' goroutine's
	got   func([]byte)
	buf   []byte
	most  int // bytes handed on at once
	usual int // frames in a packet
}

// Start opens the endpoint (sound.Input).
func (r *recorder) Start(got func([]byte)) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	packets := r.dev.groupOf(r.set.data)
	pipe, err := r.dev.OpenIso(r.set.data, IsoPlan{Packets: packets, Groups: recordGroups, Got: r.packet})
	if err != nil {
		return 0, err
	}
	r.got, r.buf, r.most = got, nil, r.rate/100*sound.CardFrameBytes
	r.usual = int(time.Duration(r.rate) * pipe.Interval() / time.Second)
	if err := r.dev.start(r.set, r.rate); err != nil {
		pipe.Close()
		return 0, err
	}
	r.pipe = pipe
	pipe.Listen()
	return r.rate, nil
}

// Stop returns when no more frames will be handed on.
func (r *recorder) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pipe == nil {
		return
	}
	r.pipe.Close()
	r.pipe = nil
	r.dev.stop(r.set)
}

// packet takes what one packet brought.
func (r *recorder) packet(b []byte) {
	if b == nil {
		r.buf = append(r.buf, make([]byte, r.usual*sound.CardFrameBytes)...)
	}
	r.buf = decodePCM(r.buf, b, r.set.channels, r.set.bytes)
	for len(r.buf) >= r.most {
		r.got(r.buf[:r.most])
		r.buf = append(r.buf[:0], r.buf[r.most:]...)
	}
}

// decodePCM turns the device's samples into 16-bit stereo: the first two
// channels, or the only one on both sides.
func decodePCM(out, in []byte, channels, bytes int) []byte {
	for size := channels * bytes; len(in) >= size; in = in[size:] {
		left := binary.LittleEndian.Uint16(in[bytes-2:])
		right := left
		if channels > 1 {
			right = binary.LittleEndian.Uint16(in[2*bytes-2:])
		}
		out = binary.LittleEndian.AppendUint16(out, left)
		out = binary.LittleEndian.AppendUint16(out, right)
	}
	return out
}
