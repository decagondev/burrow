package virtiogpu

// driver.go - the probe and start: the first virtio GPU on PCI, which
// kernel/drm makes a card of.

import (
	"fmt"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/bga"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/drivers/virtiopci"
	"burrow/kernel/drm"
	"burrow/kernel/gfx"
)

// PCI identity: virtio's vendor, and 0x1040 + 16.
const (
	Vendor = 0x1AF4
	Device = 0x1050
)

func init() { driver.Register(&gpuDriver{}) }

type gpuDriver struct{ dev pci.Device }

func (*gpuDriver) Name() string { return "virtiogpu" }

func (d *gpuDriver) Probe(env *driver.Env) bool {
	if !virtiopci.Usable(env) {
		return false
	}
	var ok bool
	d.dev, ok = pci.Find(pci.Scan(env.Ports32), Vendor, Device)
	return ok
}

func (d *gpuDriver) Start(env *driver.Env) error {
	vd, err := virtiopci.Open(env, d.dev)
	if err != nil {
		return err
	}
	g, err := New(vd, DMAPage(env.DMAPage))
	if err != nil {
		return err
	}
	slot := fmt.Sprintf("0000:%02x:%02x.%x", d.dev.Bus, d.dev.Dev, d.dev.Fn)
	g.unique = "pci:" + slot
	g.bus = drm.Bus{Path: "pci0000:00/" + slot, Subsystem: "pci", Vendor: d.dev.Vendor, Device: d.dev.ID, Revision: d.dev.Revision,
		Class: uint32(d.dev.Class)<<16 | uint32(d.dev.Subclass)<<8 | uint32(d.dev.ProgIF)}
	if m := bga.Current(); m.Phys != 0 && m.Phys == d.dev.MemBase64(0) && m.Format == gfx.XRGB8888 {
		g.Console(m.Phys, m.Width, m.Height, m.Pitch)
	}
	virtiopci.Serve(env, d.dev, "virtiogpu", g.Interrupt)
	if err := g.start3D(); err != nil {
		env.Log.Warnf("2D only: %v", err)
	}
	drm.Add(g)
	env.Log.Infof("%d screens, edid %v, console %v, %s, %v", len(g.outputs), g.edid, g.console != nil, g.draws(), virtiopci.Vector(d.dev))
	return nil
}
