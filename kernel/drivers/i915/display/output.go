package display

// output.go - the screen as drm knows it (drm.Output), and when its
// pictures begin (drm.Beat).

import (
	"syscall"
	"time"

	"burrow/kernel/drm"
)

func (s *Screen) Kind() (connector, encoder uint32) {
	switch s.pipes[0].link {
	case linkHDMI, linkDVI:
		return drm.ModeConnectorHdmia, drm.ModeEncoderTmds
	case linkVGA:
		return drm.ModeConnectorVga, drm.ModeEncoderDac
	case linkPanel:
		return drm.ModeConnectorEDP, drm.ModeEncoderTmds
	}
	return drm.ModeConnectorDisplayPort, drm.ModeEncoderTmds
}

func (s *Screen) Monitor() drm.Monitor {
	return drm.Monitor{Connected: true, Mm: edidSize(s.edid), Modes: []drm.ModeInfo{s.mode}, EDID: s.edid}
}

// Name is what the monitor calls itself, "" when it does not say.
func (s *Screen) Name() string { m, _ := soundOf(s.edid); return m.Name }

func (s *Screen) Formats() (primary, cursor []uint32) {
	primary = []uint32{drm.FormatXrgb8888, drm.FormatArgb8888}
	if s.gen == Haswell {
		cursor = []uint32{drm.FormatArgb8888}
	}
	return primary, cursor
}

// Cursor is the largest it can have.
func (s *Screen) Cursor() [2]int {
	if s.gen == Haswell {
		return [2]int{cursorSide, cursorSide}
	}
	return [2]int{}
}

func (s *Screen) ModeOK(m *drm.ModeInfo) bool {
	return m.Hdisplay == s.mode.Hdisplay && m.Vdisplay == s.mode.Vdisplay
}

// Fits says whether a picture with this pitch can be shown.
func (s *Screen) Fits(pitch, offset int, tiled bool) bool {
	unit, most := strideUnit, 32<<10
	if tiled {
		unit = strideTiled
		if s.gen == Haswell {
			most = 16 << 10
		}
	}
	return pitch%unit == 0 && pitch <= most && offset%(windowAlign*pageBytes) == 0
}

// Show has every pipe read f from its next picture on.
func (s *Screen) Show(f drm.Frame) error {
	if !f.On || f.FB == nil {
		s.hideCursor()
		for _, p := range s.pipes {
			p.saved.dark().write(s.r, s.gen, p.n)
		}
		return nil
	}
	if f.Fresh {
		if err := s.showPicture(f); err != nil {
			return err
		}
	}
	return s.showCursor(f)
}

func (s *Screen) showPicture(f drm.Frame) error {
	tiled := s.Tiled != nil && s.Tiled(f.FB.Object)
	if !s.Fits(f.FB.Pitch, f.FB.Offset, tiled) {
		return syscall.EINVAL
	}
	frames, err := f.FB.Object.Mem.Frames()
	if err != nil {
		return err
	}
	s.mem.Flush(s.changed(f, frames, tiled))
	at, err := s.win.place(f.FB.Object, frames)
	if err != nil {
		return err
	}
	v := view{at: at + uint32(f.FB.Offset), x: f.Src.X, y: f.Src.Y, pitch: f.FB.Pitch, tiled: tiled, width: f.Src.W, height: f.Src.H}
	for _, p := range s.pipes {
		p.saved.with(s.gen, v).write(s.r, s.gen, p.n)
	}
	return nil
}

// changed is the frames that have what f says is new.
func (s *Screen) changed(f drm.Frame, frames []uint64, tiled bool) []uint64 {
	top, end := f.Src.Y, f.Src.Y+f.Src.H
	if len(f.Dirty) > 0 && !tiled {
		top, end = end, top
		for _, r := range f.Dirty {
			top, end = min(top, max(r.Y, f.Src.Y)), max(end, min(r.Y+r.H, f.Src.Y+f.Src.H))
		}
	}
	if top >= end {
		return nil
	}
	if tiled { // whole rows of tiles
		const tileRows = 8
		top, end = top&^(tileRows-1), (end+tileRows-1)&^(tileRows-1)
	}
	first := (f.FB.Offset + top*f.FB.Pitch) / pageBytes
	last := (f.FB.Offset + end*f.FB.Pitch + pageBytes - 1) / pageBytes
	return frames[min(first, len(frames)):min(last, len(frames))]
}

// Release shows the firmware's picture again, where the console draws.
func (s *Screen) Release() {
	s.hideCursor()
	for _, p := range s.pipes {
		p.saved.write(s.r, s.gen, p.n)
	}
}

// Forget is told when a buffer is gone for good.
func (s *Screen) Forget(o *drm.Object) { s.win.forget(o) }

// Beat is when the last picture began, and how long one takes. The line
// being drawn says it: a picture ends, for a program, with its last line.
func (s *Screen) Beat() (last, period time.Duration) {
	m := &s.pipes[0].mode
	line, now := int(s.r.R32(ofPipe(regLine, s.pipes[0].n))&lineMask), drm.Now()
	total := int(m.Vtotal)
	since := (line - int(m.Vdisplay) + total) % total
	return now - time.Duration(since)*s.period/time.Duration(total), s.period
}

// Seen says whether every pipe reads what it was last told to.
func (s *Screen) Seen() bool {
	for _, p := range s.pipes {
		if (s.r.R32(ofPipe(regLive, p.n))^s.r.R32(ofPipe(regSurface, p.n)))&surfaceMask != 0 {
			return false
		}
	}
	return true
}
