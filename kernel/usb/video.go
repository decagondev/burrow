// video.go makes a USB webcam /dev/videoN (W60-S07): v4l2.Camera over the
// function videodesc.go read. Pictures come on an isochronous endpoint, for
// which the interface has an alternate setting for each speed, or on a bulk
// one. The camera sends only while a program streams.
// Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S07),
// docs/man/man4/video.4, ADR-0014.
package usb

import (
	"fmt"
	"sync"
	"time"

	"burrow/kernel/driver"
	"burrow/kernel/v4l2"
)

const (
	videoGroupTime = 4 * time.Millisecond
	videoGroups    = 8    // so the kernel may be 32 ms late
	bulkPart       = 4096 // of a bulk payload, read at once
	bulkAhead      = 32
)

// webcam is a camera (v4l2.Camera).
type webcam struct {
	dev  Device
	f    videoFunction
	name string
	warn func(string, ...any)

	asked    sync.Once
	settings []videoSetting

	mu   sync.Mutex // starts and stops
	pipe IsoPipe
	ifc  uint8 // the streaming interface in use
	bulk map[uint8]*bulkStream
}

// startVideo makes the device file and takes it away when the camera goes.
func startVideo(env *driver.Env, d Device, cfg Config, ctl Interface) (string, error) {
	c := &webcam{dev: d, f: parseVideo(cfg, ctl), warn: env.Log.Warnf, bulk: map[uint8]*bulkStream{}}
	if len(c.f.formats) == 0 {
		return "", fmt.Errorf("no format Burrow knows")
	}
	if env.Dev == nil {
		return "", fmt.Errorf("no /dev")
	}
	c.name = productOf(d)
	name, remove, err := v4l2.Add(env.Dev, c)
	if err != nil {
		return "", err
	}
	go func() {
		<-goneOf(d)
		remove()
		c.mu.Lock()
		for _, b := range c.bulk {
			b.end()
		}
		c.mu.Unlock()
		env.Log.Infof("/dev/%s: the camera is gone", name)
	}()
	what := " /dev/" + name
	for _, f := range c.f.formats {
		big := f.Sizes[0]
		for _, s := range f.Sizes {
			if s.Width*s.Height > big.Width*big.Height {
				big = s
			}
		}
		what += fmt.Sprintf(", %s up to %dx%d", f.Name, big.Width, big.Height)
	}
	return what, nil
}

// productOf is the device's own name for itself.
func productOf(d Device) string {
	b := make([]byte, deviceDescBytes)
	if n, err := GetDescriptor(d, DescDevice, 0, 0, b); err == nil {
		if desc, err := ParseDevice(b[:n]); err == nil {
			if s := ReadString(d, desc.IProduct); s != "" {
				return s
			}
			return fmt.Sprintf("USB camera (%04x:%04x)", desc.Vendor, desc.Product)
		}
	}
	return "USB camera"
}

func (c *webcam) Name() string { return c.name }

func (c *webcam) Where() string {
	if h, ok := c.dev.(HubHost); ok {
		return "usb-xhci-" + h.Path()
	}
	return "usb"
}

func (c *webcam) Formats() []v4l2.Format {
	out := make([]v4l2.Format, len(c.f.formats))
	for i, f := range c.f.formats {
		out[i] = f.Format
	}
	return out
}

// Start has the camera send (v4l2.Camera).
func (c *webcam) Start(m v4l2.Mode, got func([]byte, time.Duration)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := c.f.formats[m.Format]
	payload, err := c.f.agree(c.dev, f, m.Size, m.Rate)
	if err == nil {
		p := newPictures(f.Sizes[m.Size].Bytes, !f.Compressed, v4l2.Now, got)
		if ep, ok := bulkIn(f.ifc); ok {
			err = c.startBulk(f.ifc, ep, payload, p)
		} else {
			err = c.startIso(f.ifc, payload, p)
		}
	}
	if err != nil {
		c.warn("%s: %v", c.name, err)
	}
	return err
}

func bulkIn(ifc Interface) (Endpoint, bool) {
	for _, ep := range ifc.Endpoints {
		if ep.In() && ep.Type() == XferBulk {
			return ep, true
		}
	}
	return Endpoint{}, false
}

// isoCarries is the bytes an endpoint carries each time.
func isoCarries(ep Endpoint) int {
	return int(ep.MaxPacket) * (1 + int(ep.More)) * (1 + int(ep.Burst)) * (1 + int(ep.Mult))
}

// pickSetting is the alternate setting that takes the least of the bus and
// still carries payload; the widest if none does.
func pickSetting(ifc Interface, payload int) (alt uint8, ep Endpoint, ok bool) {
	for _, a := range ifc.Alts {
		for _, e := range a.Endpoints {
			if !e.In() || e.Type() != XferIso {
				continue
			}
			n, best := isoCarries(e), isoCarries(ep)
			if !ok || best < payload && n > best || n >= payload && n < best {
				alt, ep, ok = a.AltSetting, e, true
			}
		}
	}
	return alt, ep, ok
}

func (c *webcam) startIso(ifc Interface, payload int, p *pictures) error {
	iso, ok := c.dev.(IsoDevice)
	if !ok {
		return fmt.Errorf("the controller has no isochronous transfers")
	}
	alt, ep, ok := pickSetting(ifc, payload)
	if !ok {
		return fmt.Errorf("interface %d has no endpoint for pictures", ifc.Number)
	}
	packets := max(1, int(videoGroupTime/iso.IsoInterval(ep)))
	pipe, err := iso.OpenIso(ep, IsoPlan{Packets: packets, Groups: videoGroups, Got: p.packet})
	if err != nil {
		return err
	}
	if err := SetInterface(c.dev, ifc.Number, alt); err != nil {
		pipe.Close()
		return fmt.Errorf("setting %d: %w", alt, err)
	}
	c.pipe, c.ifc = pipe, ifc.Number
	pipe.Listen()
	return nil
}

func (c *webcam) startBulk(ifc Interface, ep Endpoint, payload int, p *pictures) error {
	b := c.bulk[ifc.Number]
	if b == nil {
		pipe, err := c.dev.Open(ep)
		if err != nil {
			return err
		}
		if b, err = newBulkStream(pipe); err != nil {
			return err
		}
		c.bulk[ifc.Number] = b
	}
	b.start(payload, p.packet)
	c.ifc = ifc.Number
	return nil
}

// Stop returns when no picture will be handed on any more.
func (c *webcam) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pipe != nil {
		c.pipe.Close()
		c.pipe = nil
		SetInterface(c.dev, c.ifc, 0) // no bandwidth: the camera stops
	}
	if b := c.bulk[c.ifc]; b != nil {
		b.stop()
	}
}

func (c *webcam) controls() []videoSetting {
	c.asked.Do(func() { c.settings = c.f.findSettings(c.dev) })
	return c.settings
}

func (c *webcam) Controls() []v4l2.Control {
	var out []v4l2.Control
	for _, s := range c.controls() {
		out = append(out, s.Control)
	}
	return out
}

func (c *webcam) setting(id uint32) (videoSetting, error) {
	for _, s := range c.controls() {
		if s.ID == id {
			return s, nil
		}
	}
	return videoSetting{}, fmt.Errorf("no such setting")
}

func (c *webcam) Get(id uint32) (int32, error) {
	s, err := c.setting(id)
	if err != nil {
		return 0, err
	}
	return c.f.ask(c.dev, s, uvcGetCur)
}

func (c *webcam) Set(id uint32, v int32) error {
	s, err := c.setting(id)
	if err != nil {
		return err
	}
	return c.f.tell(c.dev, s, v)
}
