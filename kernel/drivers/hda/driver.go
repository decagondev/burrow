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

type hdaDriver struct {
	devs []pci.Device

	board    *Card          // the first that is heard by itself
	monitors []func() error // put in place after the boards: they are the spare
}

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
		if err := h.startOne(env, d); err != nil {
			where := address(d)
			pci.ClaimFor(d, "hdaudio", "passed over: "+err.Error())
			env.Log.Infof("%s: passed over: %v", where, err)
			silent = append(silent, fmt.Errorf("%s: %w", where, err))
		}
	}
	if m := sound.TheMonitor(); m != nil && m.Wake != nil {
		m.Wake(false)
	}
	for _, place := range h.monitors {
		if err := place(); err != nil {
			env.Log.Errorf("monitor: %v", err)
		}
	}
	if len(silent) == len(h.devs) {
		return errors.Join(silent...)
	}
	return nil
}

func address(d pci.Device) string { return fmt.Sprintf("%02x:%02x.%d", d.Bus, d.Dev, d.Fn) }

func (h *hdaDriver) startOne(env *driver.Env, d pci.Device) error {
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
	release := holdClock(cfg, d, MMIO(mem))
	c, err := NewController(MMIO(mem), DMAPage(env.DMAPage))
	release()
	if err != nil {
		return err
	}
	card, codecs, err := NewCard(c, DMAPage(env.DMAPage))
	n := 0
	if card != nil {
		n = 1 // the stream after the board's
	}
	mon, what, why := findMonitor(c, n, codecs, DMAPage(env.DMAPage))
	reported(address(d), c, codecs)
	if why != "" {
		env.Log.Warnf("%s: %s", address(d), why)
	}
	if err != nil && mon == nil {
		return err
	}
	pci.Serve(env, vec, "hdaudio", func() bool {
		mine := mon != nil && mon.Interrupt()
		if card != nil {
			mine = card.out.Interrupt() || mine
			mine = card.in.Interrupt() || mine
		}
		return mine || vec.Kind != pci.INTx // a message is this controller's alone
	})
	if mon != nil {
		h.monitors = append(h.monitors, func() error { return h.placeMonitor(env, mon, what) })
	}
	if card == nil {
		pci.ClaimFor(d, "hdaudio", fmt.Sprintf("%s, %v", what, vec))
		return nil
	}
	return h.install(env, d, vec, c, card)
}

// placeMonitor makes the monitor's sound a device; it is heard as the PC's
// own while nothing else can be.
func (h *hdaDriver) placeMonitor(env *driver.Env, mon *Stream, what string) error {
	s, name, err := sound.InstallSpare(env.Dev, "HDMI", mon)
	if err != nil {
		return err
	}
	env.Log.Infof("/dev/%s: %s, %d Hz", name, what, mon.Rate())
	if h.board != nil {
		go h.board.Watch(h.say(env, s))
	}
	return nil
}

// say is what the board's watcher does with a change.
func (h *hdaDriver) say(env *driver.Env, spare *sound.Spare) func(string) {
	in := false
	turn := func() {
		if now := h.board.Unheard(); spare != nil && now != in {
			in = now
			spare.StandIn(now)
			env.Log.Infof("the board's sockets are empty: %v; then the monitor plays", now)
		}
	}
	turn()
	return func(s string) {
		env.Log.Infof("the board %s", s)
		turn()
	}
}

// install puts the card behind /dev/dsp.
func (h *hdaDriver) install(env *driver.Env, d pci.Device, vec pci.Vector, c *Controller, card *Card) error {
	hears := card.openMicrophone(c, DMAPage(env.DMAPage))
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
	if h.board == nil && sound.TheMonitor() != nil {
		h.board = card // watched with the monitor beside it
		return nil
	}
	go card.Watch(func(s string) { env.Log.Infof("/dev/%s: %s", name, s) })
	return nil
}
