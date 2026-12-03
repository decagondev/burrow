// block.go builds an NTB16 to send (W42-S04): the NTH16 first, each
// datagram at the device's out divisor and remainder, then one NDP16 at
// its alignment listing them, the block never longer than the room it was
// given nor holding more datagrams than the device takes. A block that
// would fill its last USB packet gets a byte of padding inside its
// length, as Linux's cdc_ncm sends it, so the device never waits for a
// zero-length packet. Never panics on a frame too big: Add says no. NCM
// 1.0 §3.2.1, §3.3.1. Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md.
package ncm

import "encoding/binary"

// Block gathers frames into one NTB16.
type Block struct {
	p      Params
	room   int // the block's largest length
	buf    []byte
	frames [][2]int // index, length
}

// NewBlock is an empty block of at most room bytes (and of at most the
// device's OutMaxBytes).
func NewBlock(p Params, room int) *Block {
	room = min(room, int(p.OutMaxBytes))
	return &Block{p: p, room: room, buf: make([]byte, NTH16Bytes, room)}
}

// Len is the number of frames held.
func (b *Block) Len() int { return len(b.frames) }

// ndpBytes is the NDP16 for n datagrams and its terminating entry.
func ndpBytes(n int) int { return ndp16Header + (n+1)*ndp16Entry }

// Add puts frame in the block, or says it does not fit.
func (b *Block) Add(frame []byte) bool {
	if max := int(b.p.OutMaxDatagrams); max > 0 && len(b.frames) >= max {
		return false
	}
	at := alignUp(len(b.buf), int(b.p.OutDivisor), int(b.p.OutRemainder))
	end := at + len(frame)
	if alignUp(end, int(b.p.OutAlign), 0)+ndpBytes(len(b.frames)+1)+1 > b.room { // +1: room for the padding byte
		return false
	}
	b.buf = append(b.buf, make([]byte, at-len(b.buf))...)
	b.buf = append(b.buf, frame...)
	b.frames = append(b.frames, [2]int{at, len(frame)})
	return true
}

// Fits says whether a block of room bytes can hold a frame of n bytes.
func Fits(p Params, room, n int) bool {
	return NewBlock(p, room).Add(make([]byte, n))
}

// Bytes ends the block with sequence number seq; packet is the bulk OUT
// endpoint's packet size (0: no padding).
func (b *Block) Bytes(seq uint16, packet int) []byte {
	ndp := alignUp(len(b.buf), int(b.p.OutAlign), 0)
	out := append(b.buf, make([]byte, ndp-len(b.buf)+ndpBytes(len(b.frames)))...)
	if packet > 0 && len(out)%packet == 0 && len(out) < b.room {
		out = append(out, 0)
	}
	binary.LittleEndian.PutUint32(out, SigNTH16)
	put16(out[4:], NTH16Bytes)
	put16(out[6:], int(seq))
	put16(out[8:], len(out))
	put16(out[10:], ndp)
	d := out[ndp:]
	binary.LittleEndian.PutUint32(d, SigNDP16)
	put16(d[4:], ndpBytes(len(b.frames)))
	put16(d[6:], 0) // no next NDP
	for i, f := range b.frames {
		put16(d[ndp16Header+i*ndp16Entry:], f[0])
		put16(d[ndp16Header+i*ndp16Entry+2:], f[1])
	}
	return out // the terminating entry is already zero
}
