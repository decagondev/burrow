package ncm

// ncm_test.go: the parameters read and made sane, blocks built at a
// device's divisor, remainder and alignment and split again, the largest
// block, the padding byte, and blocks with a bad signature, index or
// length refused (W42-S04).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// params is GET_NTB_PARAMETERS's answer as a phone's f_ncm gives it (16
// KiB blocks, divisor 4, alignment 4), with the out side changed by fix.
func params(fix func(b []byte)) []byte {
	b := make([]byte, ParamsBytes)
	put16(b, ParamsBytes)
	put16(b[2:], FormatNTB16|FormatNTB32)
	binary.LittleEndian.PutUint32(b[4:], 16384)
	put16(b[8:], 4)
	put16(b[12:], 4)
	binary.LittleEndian.PutUint32(b[16:], 16384)
	put16(b[20:], 4)
	put16(b[24:], 4)
	if fix != nil {
		fix(b)
	}
	return b
}

func mustParams(t *testing.T, fix func([]byte)) Params {
	t.Helper()
	p, err := ParseParams(params(fix))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseParams(t *testing.T) {
	p := mustParams(t, nil)
	if p.InMaxBytes != 16384 || p.OutMaxBytes != 16384 || p.OutDivisor != 4 || p.OutAlign != 4 {
		t.Fatalf("%+v", p)
	}
	p = mustParams(t, func(b []byte) { put16(b[20:], 6); put16(b[22:], 9); put16(b[24:], 0) })
	if p.OutDivisor != 4 || p.OutRemainder != 0 || p.OutAlign != 4 {
		t.Fatalf("not made sane: %+v", p)
	}
	for name, fix := range map[string]func([]byte){
		"no NTB16":  func(b []byte) { put16(b[2:], FormatNTB32) },
		"short":     func(b []byte) { put16(b, 20) },
		"small out": func(b []byte) { binary.LittleEndian.PutUint32(b[16:], 1024) },
		"small in":  func(b []byte) { binary.LittleEndian.PutUint32(b[4:], 512) },
	} {
		if _, err := ParseParams(params(fix)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func frame(n int, fill byte) []byte { return bytes.Repeat([]byte{fill}, n) }

// roundTrip builds a block of frames and splits it again.
func roundTrip(t *testing.T, p Params, room, packet int, sizes ...int) []byte {
	t.Helper()
	blk := NewBlock(p, room)
	for i, n := range sizes {
		if !blk.Add(frame(n, byte(i+1))) {
			t.Fatalf("frame %d of %d did not fit", i, n)
		}
	}
	b := blk.Bytes(7, packet)
	if len(b) > room || int(le16(b[8:])) != len(b) || le16(b[6:]) != 7 {
		t.Fatalf("block of %d (room %d), header % x", len(b), room, b[:12])
	}
	var got []int
	err := Split(b, func(f []byte) {
		i := len(got)
		if !bytes.Equal(f, frame(sizes[i], byte(i+1))) {
			t.Fatalf("frame %d changed", i)
		}
		got = append(got, len(f))
	})
	if err != nil || len(got) != len(sizes) {
		t.Fatalf("split: %v, got %v want %v", err, got, sizes)
	}
	return b
}

func TestOneAndManyFrames(t *testing.T) {
	p := mustParams(t, nil)
	roundTrip(t, p, 4096, 512, 60)
	roundTrip(t, p, 4096, 512, 60, 1514, 98, 1, 300)
}

func TestDatagramsAtTheRemainder(t *testing.T) {
	p := mustParams(t, func(b []byte) { put16(b[20:], 8); put16(b[22:], 2); put16(b[24:], 16) })
	b := roundTrip(t, p, 4096, 512, 61, 63, 1514)
	ndp := int(le16(b[10:]))
	if ndp%16 != 0 {
		t.Fatalf("NDP at %d, want a multiple of 16", ndp)
	}
	for e := ndp + 8; le16(b[e:]) != 0; e += 4 {
		if idx := int(le16(b[e:])); idx%8 != 2 {
			t.Fatalf("datagram at %d, want 2 mod 8", idx)
		}
	}
}

func TestLargestBlock(t *testing.T) {
	p := mustParams(t, nil)
	room := 4096
	blk := NewBlock(p, room)
	n := 0
	for blk.Add(frame(1514, 9)) {
		n++
	}
	if n != 2 {
		t.Fatalf("%d full frames in 4 KiB, want 2", n)
	}
	if !Fits(p, room, room-NTH16Bytes-ndpBytes(1)-8) || Fits(p, room, room) {
		t.Fatal("Fits is wrong at the edge")
	}
	p.OutMaxDatagrams = 3
	blk = NewBlock(p, room)
	for i := 0; i < 3; i++ {
		if !blk.Add(frame(60, 1)) {
			t.Fatal("the device's limit came early")
		}
	}
	if blk.Add(frame(60, 1)) {
		t.Fatal("more datagrams than the device takes")
	}
	if NewBlock(p, 1<<20).room != int(p.OutMaxBytes) {
		t.Fatal("room above the device's largest block")
	}
}

func TestPaddingByteOnAPacketBoundary(t *testing.T) {
	p := mustParams(t, nil)
	for n := 400; n < 600; n++ { // some size lands the block on 512
		blk := NewBlock(p, 4096)
		blk.Add(frame(n, 1))
		plain := len(NewBlockFrom(p, n).Bytes(0, 0))
		b := blk.Bytes(0, 512)
		if plain%512 == 0 {
			if len(b) != plain+1 {
				t.Fatalf("frame %d: block of %d, want %d", n, len(b), plain+1)
			}
			return
		}
		if len(b) != plain {
			t.Fatalf("frame %d: padded without need", n)
		}
	}
	t.Fatal("no size filled a packet")
}

// NewBlockFrom is a block holding one frame of n bytes.
func NewBlockFrom(p Params, n int) *Block {
	b := NewBlock(p, 4096)
	b.Add(frame(n, 1))
	return b
}

func TestBadBlocksRefused(t *testing.T) {
	p := mustParams(t, nil)
	good := func() []byte {
		blk := NewBlock(p, 4096)
		blk.Add(frame(100, 1))
		blk.Add(frame(200, 2))
		return blk.Bytes(1, 0)
	}
	ndp := func(b []byte) []byte { return b[le16(b[10:]):] }
	for name, c := range map[string]struct {
		fix  func([]byte) []byte
		want error
	}{
		"NTH signature":   {func(b []byte) []byte { b[0] = 'X'; return b }, ErrSignature},
		"NTB32":           {func(b []byte) []byte { binary.LittleEndian.PutUint32(b, SigNTH32); return b }, ErrSignature},
		"header length":   {func(b []byte) []byte { put16(b[4:], 16); return b }, ErrSignature},
		"block too long":  {func(b []byte) []byte { put16(b[8:], len(b)+1); return b }, ErrIndex},
		"cut short":       {func(b []byte) []byte { return b[:len(b)-4] }, ErrIndex},
		"NDP in header":   {func(b []byte) []byte { put16(b[10:], 8); return b }, ErrIndex},
		"NDP unaligned":   {func(b []byte) []byte { put16(b[10:], int(le16(b[10:]))+2); return b }, ErrIndex},
		"NDP signature":   {func(b []byte) []byte { binary.LittleEndian.PutUint32(ndp(b), SigNDP16CRC); return b }, ErrSignature},
		"NDP length":      {func(b []byte) []byte { put16(ndp(b)[4:], 4096); return b }, ErrIndex},
		"datagram past":   {func(b []byte) []byte { put16(ndp(b)[14:], 4000); return b }, ErrIndex},
		"datagram in NTH": {func(b []byte) []byte { put16(ndp(b)[12:], 4); return b }, ErrIndex},
		"NDP loop":        {func(b []byte) []byte { put16(ndp(b)[6:], int(le16(b[10:]))); return b }, ErrIndex},
		"tiny":            {func(b []byte) []byte { return b[:8] }, ErrShort},
	} {
		n := 0
		err := Split(c.fix(good()), func([]byte) { n++ })
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if name == "datagram past" && n != 1 {
			t.Errorf("%s: %d delivered before the fault, want 1", name, n)
		}
	}
}

func TestChainedNDPs(t *testing.T) {
	// a block from a device that writes two NDPs: one frame each
	b := make([]byte, 256)
	binary.LittleEndian.PutUint32(b, SigNTH16)
	put16(b[4:], NTH16Bytes)
	put16(b[8:], len(b))
	put16(b[10:], 200)
	copy(b[16:], frame(20, 1))
	copy(b[40:], frame(30, 2))
	for i, at := range []int{200, 228} {
		d := b[at:]
		binary.LittleEndian.PutUint32(d, SigNDP16)
		put16(d[4:], 16)
		if i == 0 {
			put16(d[6:], 228)
			put16(d[8:], 16)
			put16(d[10:], 20)
		} else {
			put16(d[8:], 40)
			put16(d[10:], 30)
		}
	}
	var got []int
	if err := Split(b, func(f []byte) { got = append(got, len(f)) }); err != nil || len(got) != 2 || got[0] != 20 || got[1] != 30 {
		t.Fatalf("%v %v", got, err)
	}
}
