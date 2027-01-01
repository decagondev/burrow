package i915

// screen.go - what the start does about the screen (W61-S09): if the
// firmware put the console's picture on this chip's, the chip shows
// programs' pictures too, and a monitor with sound is made known to the
// sound cards' driver, which starts later (Early). Nothing here fails the
// start: without a screen the chip still draws.

import (
	"errors"
	"fmt"

	"burrow/kernel/bootinfo"
	"burrow/kernel/driver"
	"burrow/kernel/drivers/i915/display"
	"burrow/kernel/sound"
)

const (
	apertureBAR = 2 // the processor's window on the global addresses
	consoleBits = 32
	globalMost  = 1 << 32 // the addresses are 32 bits
)

// Early has the chip start before the sound cards: a monitor's codec
// sleeps until the chip has woken it.
func (*gpuDriver) Early() bool { return true }

// consolePicture is the console's picture at its global address, if it is
// seen through the aperture, which begins at base.
func consolePicture(fb bootinfo.Framebuffer, base uint64) (display.Picture, bool) {
	if fb.Source == 0 || fb.BPP != consoleBits || base == 0 || fb.Phys < base || fb.Phys-base >= globalMost {
		return display.Picture{}, false
	}
	return display.Picture{At: uint32(fb.Phys - base), Width: fb.Width, Height: fb.Height, Pitch: fb.Pitch}, true
}

// openScreen takes the screen over and finds out about the monitor's sound.
func (d *gpuDriver) openScreen(env *driver.Env, g *GPU) {
	c, ok := consolePicture(env.Framebuffer, d.dev.MemBase64(apertureBAR))
	if env.Off != nil && env.Off("i915.screen") {
		env.Log.Infof("the screen stays the firmware's: switched off")
		return
	}
	err := display.ErrNotHere
	if ok && env.FlushCache != nil {
		err = g.TakeScreen(c, env.FlushCache)
	}
	switch {
	case errors.Is(err, display.ErrNotHere):
		env.Log.Infof("%v: it draws only", err)
		return
	case err != nil:
		env.Log.Warnf("the screen stays the firmware's: %v", err)
		return
	}
	env.Log.Infof("screen: %v, monitor %s", g.screen, monitorName(g.screen))
	g.openSound(env)
}

func monitorName(s *display.Screen) string {
	if n := s.Name(); n != "" {
		return fmt.Sprintf("%q", n)
	}
	return "that gave no name"
}

// openSound readies the monitor's sound, for drivers/hda to find.
func (g *GPU) openSound(env *driver.Env) {
	can, port, dp, err := g.screen.OpenSound()
	if err != nil {
		env.Log.Infof("no sound in the monitor: %v", err)
		return
	}
	g.screen.WakeCodec(true)
	sound.SetMonitor(&sound.Monitor{Name: can.Name, Port: int(port), DisplayPort: dp, Wake: g.screen.WakeCodec})
	env.Log.Infof("the monitor takes sound: %v", can)
}
