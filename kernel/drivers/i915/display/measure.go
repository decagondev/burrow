package display

// measure.go - how long a picture lasts (BUG-0350). The clock itself hangs
// on the firmware's choice of three dividers; the count of pictures and the
// line being drawn tell as much. Each is read at a moment that is known:
// whoever measures may be woken late, and only the moments count, not when
// they were meant to be. Never waits for a picture to begin.

import (
	"time"

	"burrow/kernel/drm"
)

const (
	measured    = 6 // pictures a measurement takes
	measureMost = 500 * time.Millisecond
	measureNap  = 50 * time.Microsecond
	sureWithin  = 50 * time.Microsecond // a reading that took longer is not one moment
	edgeParts   = 16                    // this part of a picture, at both ends, is not read in
)

// moment is where a pipe was at a time: pictures begun, and the lines since.
type moment struct {
	at       time.Duration
	pictures uint32
	since    int
}

// read is one moment of p's; ok: it is sure, and away from the change from
// one picture to the next, where count and line need not agree.
func (p *pipe) read(r Regs) (m moment, ok bool) {
	before := drm.Now()
	m.pictures = r.R32(ofPipe(regFrames, p.n))
	m.since = p.since(r)
	after := drm.Now()
	m.at = before + (after-before)/2
	total := int(p.mode.Vtotal)
	return m, after-before <= sureWithin && m.since > total/edgeParts && m.since < total-total/edgeParts
}

// since is how many lines ago the picture ended for a program: with its
// last line.
func (p *pipe) since(r Regs) int {
	total := int(p.mode.Vtotal)
	line := int(r.R32(ofPipe(regLine, p.n)) & lineMask)
	return (line - int(p.mode.Vdisplay) + total) % total
}

// sure is p's next sure moment with at least so many pictures begun after from's.
func (p *pipe) sure(r Regs, from moment, pictures uint32, end time.Duration) (moment, bool) {
	for {
		m, ok := p.read(r)
		if ok && m.pictures-from.pictures >= pictures {
			return m, true
		}
		if m.at > end {
			return m, false
		}
		nap(measureNap)
	}
}

// measure is the time from one picture to the next on p; 0: there are none.
func (p *pipe) measure(r Regs) time.Duration {
	end := drm.Now() + measureMost
	a, ok := p.sure(r, moment{}, 0, end)
	if !ok {
		return 0
	}
	b, ok := p.sure(r, a, measured, end)
	if !ok {
		return 0
	}
	total := int64(p.mode.Vtotal)
	lines := int64(b.pictures-a.pictures)*total + int64(b.since-a.since)
	return time.Duration(int64(b.at-a.at) * total / lines)
}
