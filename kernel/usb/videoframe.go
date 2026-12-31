// videoframe.go puts pictures together from a webcam's packets (W60-S07;
// USB video class §2.4.3.3). Each packet begins with a header whose first
// bit changes with every picture. A picture with a packet lost, one the
// camera calls wrong and a plain one that is too short are dropped, as
// Linux's driver does; the next is whole again. Pure.
package usb

import (
	"time"
)

const (
	payloadToggle = 1 << 0 // which picture this belongs to: this one or the next
	payloadEnd    = 1 << 1 // its last packet
	payloadWrong  = 1 << 6

	jpegStart = 0xFF
	jpegSOI   = 0xD8
)

// pictures puts them together.
type pictures struct {
	most  int  // bytes in a picture
	exact bool // a picture has just that many; else it is a JPEG
	now   func() time.Duration
	give  func(picture []byte, when time.Duration)

	buf    []byte
	toggle int // of the picture being made; -1 before the first
	when   time.Duration
	over   bool // it has ended; what still comes for it is not wanted
	bad    bool

	made, dropped int
}

func newPictures(most int, exact bool, now func() time.Duration, give func([]byte, time.Duration)) *pictures {
	return &pictures{most: most, exact: exact, now: now, give: give, toggle: -1, buf: make([]byte, 0, most)}
}

// packet takes the next one; nil is one that was lost.
func (p *pictures) packet(b []byte) {
	if b == nil {
		p.bad = true
		return
	}
	if len(b) < 2 || b[0] < 2 || int(b[0]) > len(b) {
		return // nothing this time
	}
	info, data := b[1], b[b[0]:]
	if t := int(info & payloadToggle); t != p.toggle {
		p.finish() // one that never said it ended
		p.toggle, p.over, p.bad = t, false, false
	}
	if p.over {
		return
	}
	p.more(data)
	p.bad = p.bad || info&payloadWrong != 0
	if info&payloadEnd != 0 && len(p.buf) > 0 {
		p.finish()
		p.over = true
	}
}

// more adds to the picture.
func (p *pictures) more(data []byte) {
	if len(p.buf) == 0 && len(data) > 0 {
		p.when = p.now()
	}
	if len(p.buf)+len(data) > p.most {
		data, p.bad = data[:p.most-len(p.buf)], true
	}
	p.buf = append(p.buf, data...)
}

// finish hands the picture on if it is whole.
func (p *pictures) finish() {
	b := p.buf
	p.buf = b[:0]
	switch {
	case len(b) == 0:
	case p.bad, p.exact && len(b) != p.most, !p.exact && (len(b) < 2 || b[0] != jpegStart || b[1] != jpegSOI):
		p.dropped++
	default:
		p.made++
		p.give(b, p.when)
	}
}
