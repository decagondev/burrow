package i915

// card.go - the chip as one of /dev/dri's devices (W61-S07): one that only
// draws, and leaves the screen to the firmware's framebuffer until W61-S09.

import "burrow/kernel/drm"

// Info is what programs are told; Mesa picks its driver by the name.
func (g *GPU) Info() drm.Info {
	return drm.Info{Name: "i915", Desc: "Intel Graphics", Date: "20230929", Version: [3]int32{1, 6, 0},
		Unique: g.opts.Unique, Bus: g.opts.Bus, Render: true}
}

// Outputs are none yet.
func (*GPU) Outputs() []drm.Output { return nil }

// Prepare has nothing to do: a buffer gets its place with the work.
func (*GPU) Prepare(*drm.Object, *drm.ModeFbCmd2) error { return nil }
