package i915

// driver.go - the probe and start: the PC's own graphics function when it
// is a Gen9 chip, its registers and table in BAR 0, one MSI.

import (
	"errors"
	"fmt"
	"sync/atomic"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/drm"
)

const (
	classDisplay    = 0x03
	regGraphicsCtl  = 0x50 // in the configuration space: bits 7:6, the table's size
	tableSizeShift  = 6
	tableSizeMask   = 3
	firmwareGivesNo = "the firmware made no global address table"
)

func init() { driver.Register(&gpuDriver{}) }

type gpuDriver struct {
	dev   pci.Device
	model Model
}

var current atomic.Pointer[GPU]

// Current is the chip that was started, or nil.
func Current() *GPU { return current.Load() }

func (*gpuDriver) Name() string { return "i915" }

func (d *gpuDriver) Probe(env *driver.Env) bool {
	if env.Ports32 == nil || env.MapMMIO == nil || env.DMAPage == nil || env.IRQ == nil || !pci.Present(env.Ports32) {
		return false
	}
	for _, dev := range pci.Scan(env.Ports32) {
		if m, ok := Models[dev.ID]; ok && dev.Vendor == Vendor && dev.Class == classDisplay {
			d.dev, d.model = dev, m
			return true
		}
	}
	return false
}

// tableEntries is the table's size by the graphics control register.
func tableEntries(ctl uint32) int {
	n := ctl >> tableSizeShift & tableSizeMask
	if n == 0 {
		return 0
	}
	return 1 << n << 20 / entryBytes
}

// options are what programs may ask of the chip's place in the PC.
func (d *gpuDriver) options(cfg pci.PortConfig, entries int) Options {
	const class, subsystem = 0x08, 0x2C
	sub := cfg.Read32(d.dev.Bus, d.dev.Dev, d.dev.Fn, subsystem)
	slot := fmt.Sprintf("0000:%02x:%02x.%x", d.dev.Bus, d.dev.Dev, d.dev.Fn)
	return Options{TableEntries: entries, ID: d.dev.ID, Revision: d.dev.Revision, Unique: "pci:" + slot,
		Bus: drm.Bus{Path: "pci0000:00/" + slot, Subsystem: "pci", Vendor: d.dev.Vendor, Device: d.dev.ID,
			SubVendor: uint16(sub), SubDevice: uint16(sub >> 16), Revision: d.dev.Revision,
			Class: cfg.Read32(d.dev.Bus, d.dev.Dev, d.dev.Fn, class) >> 8}}
}

func (d *gpuDriver) Start(env *driver.Env) error {
	cfg := pci.PortConfig{IO: env.Ports32}
	entries := tableEntries(cfg.Read32(d.dev.Bus, d.dev.Dev, d.dev.Fn, regGraphicsCtl))
	if entries == 0 {
		return errors.New(firmwareGivesNo)
	}
	base := d.dev.MemBase64(0)
	if base == 0 {
		return errors.New("BAR 0 is not memory")
	}
	vec, err := pci.Setup(env, d.dev, false)
	if err != nil {
		return err
	}
	pci.EnableBusMaster(cfg, d.dev)
	mem, err := env.MapMMIO(base, barBytes)
	if err != nil {
		return fmt.Errorf("map BAR 0 at %#x: %w", base, err)
	}
	g, err := New(MMIO(mem), d.model, DMAPage(env.DMAPage), env.Log, d.options(cfg, entries))
	if err != nil {
		pci.ClaimFor(d.dev, "i915", d.model.Name+": "+err.Error())
		return err
	}
	pci.Serve(env, vec, "i915", g.Interrupt)
	current.Store(g)
	drm.Add(g)
	pci.ClaimFor(d.dev, "i915", fmt.Sprintf("%v, %v", g, vec))
	env.Log.Infof("%v; %d MiB of global addresses, %v", g, entries>>8, vec)
	return nil
}
