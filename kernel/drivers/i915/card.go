package i915

// card.go - the chip as one of /dev/dri's devices (W61-S07): it draws, and
// when the console is on its screen it shows pictures too (W61-S09,
// display/).

import (
	"syscall"

	"burrow/kernel/drivers/i915/display"
	"burrow/kernel/drm"
)

// Info is what programs are told; Mesa picks its driver by the name.
func (g *GPU) Info() drm.Info {
	i := drm.Info{Name: "i915", Desc: "Intel Graphics", Date: "20230929", Version: [3]int32{1, 6, 0},
		Unique: g.opts.Unique, Bus: g.opts.Bus, Render: true}
	if g.screen != nil {
		i.Console, i.Modifiers, i.Cursor = true, true, g.screen.Cursor()
	}
	return i
}

// Outputs is the screen, if it is this chip's.
func (g *GPU) Outputs() []drm.Output {
	if g.screen == nil {
		return nil
	}
	return []drm.Output{g.screen}
}

// Prepare refuses what the screen cannot show; a buffer gets its place when
// it is shown, or with the work that uses it.
func (g *GPU) Prepare(o *drm.Object, fb *drm.ModeFbCmd2) error {
	if g.screen == nil || fb == nil {
		return nil
	}
	tiling := g.tilingOf(o)
	if tiling == tilingY || !g.screen.Fits(int(fb.Pitches[0]), int(fb.Offsets[0]), tiling == tilingX) {
		return syscall.EINVAL
	}
	return nil
}

func (g *GPU) tilingOf(o *drm.Object) uint32 {
	g.placeMu.Lock()
	defer g.placeMu.Unlock()
	if b, ok := o.Priv.(*bo); ok {
		return b.tiling
	}
	return tilingNone
}

// TakeScreen takes the screen over if it shows the console's picture c, at
// an address of this chip's; flush writes the processor's caches back.
func (g *GPU) TakeScreen(c display.Picture, flush func(frames []uint64)) error {
	s, err := display.Take(g.regs, g.gen.screen(), &shown{g.table, g.gen, flush}, c)
	if err != nil {
		return err
	}
	s.Tiled = func(o *drm.Object) bool { return g.tilingOf(o) == tilingX }
	g.screen = s
	return nil
}

// Screen is the one taken over, or nil.
func (g *GPU) Screen() *display.Screen { return g.screen }

// shown is the global addresses for pictures (display.Memory).
type shown struct {
	t     *table
	gen   gen
	flush func(frames []uint64)
}

func (s *shown) Room(n, align uint32) (uint32, error) { return s.t.room(n, align) }

func (s *shown) Show(at uint32, frames []uint64) {
	s.t.mu.Lock()
	defer s.t.mu.Unlock()
	for i, pa := range frames {
		s.t.entry(at+uint32(i)*pageBytes, s.gen.shownEntry(pa))
	}
	s.t.flush()
}

func (s *shown) Flush(frames []uint64) {
	if s.flush != nil && len(frames) > 0 {
		s.flush(frames)
	}
}
