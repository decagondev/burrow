// Package display is the screen of Intel's graphics, Haswell's and Gen9's
// (W61-S09). The timing, the link to the monitor and its power stay as the
// firmware set them; what is taken over is where the picture comes from:
// its address is changed between two pictures, and the firmware's comes
// back for the text console. It also reads the monitor, and opens the way
// for sound in its cable. Never sets a mode, never touches a pipe that does
// not show the console. Register values follow Linux's i915 (v6.12, MIT
// licence). Docs: ADR-0023, docs/04-plan/waves/WAVE-61-bare-metal.md.
package display

import (
	"errors"
	"fmt"
	"time"

	"burrow/kernel/drm"
)

// Regs is the chip's register block (BAR 0).
type Regs interface {
	R32(off uint32) uint32
	W32(off, v uint32)
}

// Generation is which of the two the chip is.
type Generation int

const (
	Haswell Generation = iota
	Gen9
)

// Picture is a picture at a global address, as a pipe is told of it.
type Picture struct {
	At            uint32 // of its first byte
	Width, Height int
	Pitch         int
}

// Memory is the part of the chip's global addresses pictures go to.
type Memory interface {
	// Room gives out n pages of addresses for good, at a multiple of align.
	Room(n, align uint32) (uint32, error)
	// Show has the addresses from at on lead to frames, past the caches.
	Show(at uint32, frames []uint64)
	// Flush writes back what the processor's caches have of frames: the
	// screen reads memory itself.
	Flush(frames []uint64)
}

// Port is a plug of the chip's, A to E.
type Port int

func (p Port) String() string { return string(rune('A' + p)) }

// link is what goes through the cable.
type link int

const (
	linkHDMI link = iota
	linkDVI
	linkDP
	linkDPMulti
	linkVGA
	linkPanel // DisplayPort, to a laptop's own panel
)

var linkNames = map[link]string{linkHDMI: "HDMI", linkDVI: "DVI", linkDP: "DisplayPort", linkDPMulti: "DisplayPort, shared", linkVGA: "VGA", linkPanel: "the panel"}

// pipe is one that shows a picture.
type pipe struct {
	n     int // 0: A
	trans int // its timing: 0 to 2, or panelTrans
	port  Port
	link  link
	mode  drm.ModeInfo // without its clock
	src   [2]int       // the picture's size, which the chip may scale
	saved plane        // as the firmware left it
}

// Screen is the console's, taken over: one output, on every pipe that shows
// the console (a firmware that finds two monitors shows it on both).
type Screen struct {
	// Tiled says whether a buffer is laid out in X tiles; nil: none is.
	Tiled func(o *drm.Object) bool

	r     Regs
	gen   Generation
	mem   Memory
	pipes []pipe
	mode  drm.ModeInfo
	edid  []byte
	win   *window
	cur   cursor

	period time.Duration // between two pictures
}

// ErrNotHere is that no pipe of this chip shows the console.
var ErrNotHere = errors.New("the console is not on this chip's screen")

// Take takes over the screen that shows the console's picture c.
func Take(r Regs, gen Generation, mem Memory, c Picture) (*Screen, error) {
	s := &Screen{r: r, gen: gen, mem: mem}
	for _, p := range find(r, gen) {
		if p.saved.shows(gen, c) && p.src == [2]int{c.Width, c.Height} {
			s.pipes = append(s.pipes, p)
		}
	}
	if len(s.pipes) == 0 {
		return nil, ErrNotHere
	}
	first := &s.pipes[0]
	if s.period = measure(r, first.n); s.period == 0 {
		return nil, fmt.Errorf("pipe %c shows no pictures", 'A'+first.n)
	}
	var err error
	if s.win, err = newWindow(mem, pictureBytes(c)); err != nil {
		return nil, err
	}
	if err = s.cur.make(mem, gen); err != nil {
		return nil, err
	}
	s.quiet()
	s.edid = s.readEDID()
	s.mode = first.timing(s.period, s.edid)
	return s, nil
}

func pictureBytes(p Picture) int { return p.Pitch * p.Height }

// quiet turns off what the chip does to save power and would have to be told
// of a new picture: the compressed copy of the old one, and the deep
// watermarks, which were reckoned without a cursor.
func (s *Screen) quiet() {
	if v := s.r.R32(regCompress); v&enable != 0 {
		s.r.W32(regCompress, v&^enable)
	}
	if s.gen == Haswell {
		for _, off := range regsDeepMarks {
			if v := s.r.R32(off); v&enable != 0 {
				s.r.W32(off, v&^enable)
			}
		}
	}
}

func (s *Screen) String() string {
	out := ""
	for i, p := range s.pipes {
		if i > 0 {
			out += " and "
		}
		out += fmt.Sprintf("pipe %c, port %v (%s)", 'A'+p.n, p.port, linkNames[p.link])
	}
	return fmt.Sprintf("%s, %v", out, s.mode)
}
