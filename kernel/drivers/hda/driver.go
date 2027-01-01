// driver.go - the hdaudio driver's probe and start: every PCI function of
// class 04.03 (an HD Audio controller), its registers mapped from BAR 0,
// MSI where it has it (else its INTx line, maybe shared), and what is on it
// set up as a card (card.go) behind /dev/dsp (/dev/dsp1 for a second one).
// A PC has several: Haswell's first is the monitor cable's, which stays
// silent, and the board's comes after it (BUG-0345), so one that cannot be
// heard is named and passed over. The codec's id and the path go into the
// log and the hardware report's claim (PIT-108), so a real machine's report
// says which pin plays.
package hda

import (
	"errors"
	"fmt"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/sound"
)

const (
	classMultimedia = 0x04
	subclassHDA     = 0x03
	mmioBytes       = 0x4000 // BAR 0: 16 KiB of registers
	intelVendor     = 0x8086
	regTCSEL        = 0x44 // Intel's configuration space: traffic class, bits 2:0
)

func init() { driver.Register(&hdaDriver{}) }

type hdaDriver struct{ devs []pci.Device }

func (*hdaDriver) Name() string { return "hdaudio" } // not "hda", an IDE disk's name

func (h *hdaDriver) Probe(env *driver.Env) bool {
	if env.Ports32 == nil || env.MapMMIO == nil || env.DMAPage == nil || env.IRQ == nil || env.Dev == nil ||
		!pci.Present(env.Ports32) {
		return false
	}
	h.devs = nil
	for _, d := range pci.Scan(env.Ports32) {
		if d.Class == classMultimedia && d.Subclass == subclassHDA {
			h.devs = append(h.devs, d)
		}
	}
	return len(h.devs) > 0
}

// Start starts every controller; an error only when none can be heard.
func (h *hdaDriver) Start(env *driver.Env) error {
	var silent []error
	for _, d := range h.devs {
		if err := startOne(env, d); err != nil {
			where := address(d)
			pci.ClaimFor(d, "hdaudio", "passed over: "+err.Error())
			env.Log.Infof("%s: passed over: %v", where, err)
			silent = append(silent, fmt.Errorf("%s: %w", where, err))
		}
	}
	if len(silent) == len(h.devs) {
		return errors.Join(silent...)
	}
	return nil
}

func address(d pci.Device) string { return fmt.Sprintf("%02x:%02x.%d", d.Bus, d.Dev, d.Fn) }

func startOne(env *driver.Env, d pci.Device) error {
	base := d.MemBase64(0)
	if base == 0 {
		return errors.New("BAR 0 is not memory")
	}
	vec, err := pci.Setup(env, d, false)
	if err != nil {
		return err
	}
	cfg := pci.PortConfig{IO: env.Ports32}
	pci.EnableBusMaster(cfg, d)
	if d.Vendor == intelVendor { // traffic class 0, the only one that is sure to look in the caches
		cfg.Write32(d.Bus, d.Dev, d.Fn, regTCSEL, cfg.Read32(d.Bus, d.Dev, d.Fn, regTCSEL)&^7)
	}
	mem, err := env.MapMMIO(base, mmioBytes)
	if err != nil {
		return fmt.Errorf("map BAR 0 at %#x: %w", base, err)
	}
	c, err := NewController(MMIO(mem), DMAPage(env.DMAPage))
	if err != nil {
		return err
	}
	card, codecs, err := NewCard(c, DMAPage(env.DMAPage))
	reported(address(d), c, codecs)
	if err != nil {
		return err
	}
	return install(env, d, vec, c, card)
}

// install puts the card behind /dev/dsp and starts serving it.
func install(env *driver.Env, d pci.Device, vec pci.Vector, c *Controller, card *Card) error {
	hears := card.openMicrophone(c, DMAPage(env.DMAPage))
	handler := func() bool {
		played := card.out.Interrupt()
		return card.in.Interrupt() || played || vec.Kind != pci.INTx // a message is this controller's alone
	}
	pci.Serve(env, vec, "hdaudio", handler)
	var in sound.Input // nil, not a nil *Capture
	if card.in != nil {
		in = card.in
	}
	name, err := sound.Install(env.Dev, "HDA", card.out, in) // dsp, or dsp1 beside an AC'97
	if err != nil {
		return err
	}
	codec := card.codec
	detail := fmt.Sprintf("codec %d %08x, %s, %v", codec.CAd, codec.Vendor, codec.Names(codec.Heard(card.all, card.jacks)), vec)
	pci.ClaimFor(d, "hdaudio", detail)
	env.Log.Infof("/dev/%s: %s, %d Hz", name, detail, card.out.Rate())
	env.Log.Infof("/dev/%s: records %s", name, hears)
	go card.Watch(func(s string) { env.Log.Infof("/dev/%s: %s", name, s) })
	return nil
}
