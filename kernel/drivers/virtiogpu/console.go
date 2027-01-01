package virtiogpu

// console.go - the text console on a virtio-vga. Until a program first takes
// the screen the card is a plain VGA and its window shows the framebuffer
// the firmware set; after that it never is again. So that framebuffer
// becomes one more picture of the device's, and the console says when it
// has drawn (Refresh).

import (
	"sync"

	"burrow/kernel/drm"
)

// firmware is the framebuffer the firmware set, in the card's own memory.
type firmware struct {
	g    *GPU
	pa   uint64
	pic  picture
	size drm.Rect

	mu   sync.Mutex
	made bool
	on   bool // the window shows it as a picture
}

// Console tells g that the text console draws at pa.
func (g *GPU) Console(pa uint64, width, height, pitch int) {
	g.console = &firmware{g: g, pa: pa, pic: picture{pitch: pitch, height: height}, size: drm.Rect{W: width, H: height}}
}

func (c *firmware) show(o *output) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.made {
		c.pic.id = c.g.resource()
		if c.g.create(&c.pic, formatBGRX, []run{{c.pa, uint32(c.pic.pitch * c.pic.height)}}) != nil {
			return
		}
		c.made = true
	}
	c.g.upload(&c.pic, c.size)
	o.scanout(&c.pic, c.size)
	c.g.flush(&c.pic, c.size)
	c.on = true
}

// Refresh shows what the console drew; it is nothing while the window shows
// the framebuffer by itself.
func (g *GPU) Refresh() {
	c := g.console
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.on {
		c.g.upload(&c.pic, c.size)
		c.g.flush(&c.pic, c.size)
	}
}
