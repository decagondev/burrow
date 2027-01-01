package display

// edid.go - what a monitor says of itself (VESA's E-EDID and CTA-861): its
// size, the clocks of its timings, and the sound it takes.

import (
	"bytes"
	"fmt"

	"burrow/kernel/drm"
)

const (
	edidBlock   = 128
	edidSum     = edidBlock - 1
	edidMore    = 126 // how many blocks follow
	edidSizeCm  = 21
	edidTimings = 54 // four of 18 bytes
	edidTiming  = 18
	edidName    = 0xFC
	blockCTA    = 2 // an extension's first byte
	ctaData     = 4
	ctaBasic    = 1 << 6 // it takes plain sound
	dataAudio   = 1
	dataSpeaker = 4
	edidMost    = 4 // blocks read
)

var edidHead = [8]byte{0, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0}

// blockOK says whether b is block i of an EDID, undamaged.
func blockOK(b []byte, i int) bool {
	var sum byte
	for _, v := range b {
		sum += v
	}
	return len(b) == edidBlock && sum == 0 && (i > 0 || [8]byte(b) == edidHead)
}

// edidOf reads one through read, which fills p from byte off on.
func edidOf(read func(off int, p []byte) bool) []byte {
	const tries = 3
	var all []byte
	for i := 0; i < edidMost && (i == 0 || i <= int(all[edidMore])); i++ {
		b := make([]byte, edidBlock)
		ok := false
		for range tries {
			if ok = read(i*edidBlock, b) && blockOK(b, i); ok {
				break
			}
		}
		if !ok {
			break
		}
		all = append(all, b...)
	}
	if len(all) > 0 && int(all[edidMore]) != len(all)/edidBlock-1 { // fewer than it said
		all[edidSum] += all[edidMore] - byte(len(all)/edidBlock-1)
		all[edidMore] = byte(len(all)/edidBlock - 1)
	}
	return all
}

// details calls f with every detailed timing.
func details(edid []byte, f func(t []byte)) {
	for at := edidTimings; at+edidTiming <= edidSum && len(edid) >= edidBlock; at += edidTiming {
		f(edid[at:][:edidTiming])
	}
	for _, b := range ctaBlocks(edid) {
		if b[2] < ctaData { // no timings
			continue
		}
		for at := int(b[2]); at+edidTiming <= edidSum; at += edidTiming {
			f(b[at:][:edidTiming])
		}
	}
}

func ctaBlocks(edid []byte) [][]byte {
	var out [][]byte
	for at := edidBlock; at+edidBlock <= len(edid); at += edidBlock {
		if edid[at] == blockCTA {
			out = append(out, edid[at:][:edidBlock])
		}
	}
	return out
}

// edidClocks are the pixel clocks, in kHz, the monitor names for m's size.
func edidClocks(edid []byte, m drm.ModeInfo) []uint32 {
	var out []uint32
	details(edid, func(t []byte) {
		clock := uint32(t[0]) | uint32(t[1])<<8
		w, h := uint16(t[2])|uint16(t[4]>>4)<<8, uint16(t[5])|uint16(t[7]>>4)<<8
		if clock != 0 && w == m.Hdisplay && h == m.Vdisplay {
			out = append(out, clock*10)
		}
	})
	return out
}

// edidSize is in millimetres.
func edidSize(edid []byte) [2]uint32 {
	if len(edid) < edidBlock {
		return [2]uint32{}
	}
	return [2]uint32{uint32(edid[edidSizeCm]) * 10, uint32(edid[edidSizeCm+1]) * 10}
}

// Sound is what a monitor says it can play.
type Sound struct {
	Name     string
	Formats  [][3]byte // CTA's short audio descriptors
	Speakers byte
	Basic    bool // two channels, as every monitor with sound has
}

func (s Sound) String() string {
	return fmt.Sprintf("%d formats, speakers %#x", len(s.Formats), s.Speakers)
}

// soundOf is the monitor's; ok is false for one without.
func soundOf(edid []byte) (s Sound, ok bool) {
	for _, b := range ctaBlocks(edid) {
		s.Basic = s.Basic || b[3]&ctaBasic != 0
		for at := ctaData; at < int(b[2]) && at < edidSum; {
			kind, n := b[at]>>5, int(b[at]&0x1F)
			d := b[at+1 : min(at+1+n, edidSum)]
			switch kind {
			case dataAudio:
				for ; len(d) >= 3; d = d[3:] {
					s.Formats = append(s.Formats, [3]byte(d))
				}
			case dataSpeaker:
				if len(d) > 0 {
					s.Speakers = d[0]
				}
			}
			at += 1 + n
		}
	}
	details(edid, func(t []byte) {
		if t[0] == 0 && t[1] == 0 && t[3] == edidName {
			s.Name = text(t[5:])
		}
	})
	return s, s.Basic || len(s.Formats) > 0
}

func text(b []byte) string {
	b = bytes.Clone(b)
	for i, c := range b {
		if c == '\n' || c == 0 {
			b = b[:i]
			break
		}
		if c < ' ' || c > '~' {
			b[i] = '?'
		}
	}
	for len(b) > 0 && b[len(b)-1] == ' ' {
		b = b[:len(b)-1]
	}
	return string(b)
}
