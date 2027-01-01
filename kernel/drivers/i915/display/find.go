package display

// find.go - what the firmware lit: each timing that runs, the pipe that
// feeds it, the port it goes out of, and the picture on it.

import (
	"time"

	"burrow/kernel/drm"
)

// find is every pipe that shows something.
func find(r Regs, gen Generation) []pipe {
	var out []pipe
	ts := []int{panelTrans}
	if r.R32(regPowerOurs)&powerOn != 0 { // the others' registers have no power
		ts = []int{0, 1, 2, panelTrans}
	}
	for _, t := range ts {
		f := r.R32(trans(regFunc, t))
		conf := r.R32(trans(regConf, t))
		if f&enable == 0 || conf&enable == 0 || conf&confRuns == 0 || conf&confLaced != 0 {
			continue
		}
		p := pipe{n: t, trans: t, port: Port(f >> funcPortShift & funcPortMask), link: link(f >> funcModeShift & funcModeMask)}
		if t == panelTrans {
			p.port, p.link = 0, linkPanel
			switch f >> funcInputShift & funcInputMask {
			case 0, 4:
				p.n = 0
			case 5:
				p.n = 1
			case 6:
				p.n = 2
			default:
				continue
			}
		}
		if p.link > linkVGA && t != panelTrans {
			continue
		}
		p.mode = readTiming(r, t, f)
		src := r.R32(ofPipe(regSource, p.n))
		p.src = [2]int{int(src>>16&timingMask) + 1, int(src&timingMask) + 1}
		p.saved = readPlane(r, gen, p.n)
		if p.saved.ctl&enable != 0 {
			out = append(out, p)
		}
	}
	return out
}

func readTiming(r Regs, t int, f uint32) drm.ModeInfo {
	pair := func(off uint32) (low, high uint16) {
		v := r.R32(trans(off, t))
		return uint16(v&timingMask) + 1, uint16(v>>16&timingMask) + 1
	}
	var m drm.ModeInfo
	m.Hdisplay, m.Htotal = pair(regHTotal)
	m.Hsync_start, m.Hsync_end = pair(regHSync)
	m.Vdisplay, m.Vtotal = pair(regVTotal)
	m.Vsync_start, m.Vsync_end = pair(regVSync)
	m.Flags = drm.ModeFlagNhsync
	if f&funcHigh != 0 {
		m.Flags = drm.ModeFlagPhsync
	}
	if f&funcVHigh != 0 {
		m.Flags |= drm.ModeFlagPvsync
	} else {
		m.Flags |= drm.ModeFlagNvsync
	}
	return m
}

const (
	measured    = 6 // pictures a measurement takes
	measureMost = 500 * time.Millisecond
	measureNap  = 50 * time.Microsecond
)

// measure is the time from one picture to the next on pipe n; 0: there are
// none. The clock itself hangs on the firmware's choice of three dividers,
// and the count of pictures tells as much.
func measure(r Regs, n int) time.Duration {
	next := func(from uint32, end time.Duration) (uint32, time.Duration) {
		for {
			v, now := r.R32(ofPipe(regFrames, n)), drm.Now()
			if v != from {
				return v, now
			}
			if now > end {
				return from, 0
			}
			nap(measureNap)
		}
	}
	end := drm.Now() + measureMost
	first, start := next(r.R32(ofPipe(regFrames, n)), end)
	if start == 0 {
		return 0
	}
	last, now := first, start
	for last-first < measured {
		if last, now = next(last, end); now == 0 {
			return 0
		}
	}
	return (now - start) / time.Duration(last-first)
}

// timing is p's mode for programs: with the clock the monitor names for
// these numbers, or the one that was measured.
func (p *pipe) timing(period time.Duration, edid []byte) drm.ModeInfo {
	m := p.mode
	if p.src != [2]int{int(m.Hdisplay), int(m.Vdisplay)} { // the chip scales it
		return drm.NewMode(p.src[0], p.src[1], rate(period), true)
	}
	total := uint64(m.Htotal) * uint64(m.Vtotal)
	m.Clock = uint32((total*1e6 + uint64(period)/2) / uint64(period))
	for _, khz := range edidClocks(edid, m) {
		if d := int64(khz) - int64(m.Clock); max(d, -d)*clockParts < int64(khz) {
			m.Clock = khz
			break
		}
	}
	m.Vrefresh = uint32(rate(period))
	m.Type = drm.ModeTypeDriver | drm.ModeTypePreferred
	m.SetName()
	return m
}

// clockParts: a measured clock this close, in parts, is the one named.
const clockParts = 200

func rate(period time.Duration) int { return int((time.Second + period/2) / period) }
