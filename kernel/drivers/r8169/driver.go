// driver.go - the r8169 driver's probe and start: every PCI function of a
// model in Models, its registers in its first memory BAR (BAR 2 on the
// RTL8111/8168, BAR 1 on the RTL8169; BAR 0 is I/O), each reset, served
// on its interrupt (MSI on the PCIe chips, else INTx, maybe shared) and
// registered as the next ethN in PCI order (PIT-110). The hardware report
// names the chip and its XID. A card that fails to start is logged and
// skipped; the others still start.
package r8169

import (
	"errors"
	"fmt"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/netdev"
)

func init() { driver.Register(&r8169Driver{}) }

type card struct {
	dev   pci.Device
	model Model
}

type r8169Driver struct{ cards []card }

func (*r8169Driver) Name() string { return "r8169" }

func (d *r8169Driver) Probe(env *driver.Env) bool {
	if env.Ports32 == nil || env.MapMMIO == nil || env.DMAPage == nil || env.IRQ == nil || !pci.Present(env.Ports32) {
		return false
	}
	for _, dev := range pci.Scan(env.Ports32) {
		if m, ok := ModelFor(dev.ID); ok && dev.Vendor == Vendor {
			d.cards = append(d.cards, card{dev, m})
		}
	}
	return len(d.cards) > 0
}

func (d *r8169Driver) Start(env *driver.Env) error {
	started := 0
	for _, c := range d.cards {
		if err := startCard(env, c); err != nil {
			env.Log.Warnf("%s at %v: %v", c.model.Name, c.dev, err)
			continue
		}
		started++
	}
	if started == 0 {
		return fmt.Errorf("none of %d cards started", len(d.cards))
	}
	return nil
}

// memBAR is d's first memory BAR's address, or 0.
func memBAR(d pci.Device) uint64 {
	for i := 0; i < len(d.BAR); i++ {
		if base := d.MemBase64(i); base != 0 {
			return base
		}
		if d.BAR[i]&1 == 0 && (d.BAR[i]>>1)&3 == 2 {
			i++ // an empty 64-bit BAR: skip its high half
		}
	}
	return 0
}

func startCard(env *driver.Env, c card) error {
	base := memBAR(c.dev)
	if base == 0 {
		return errors.New("no memory BAR")
	}
	vec, err := pci.Setup(env, c.dev, true) // MSI where the chip has it
	if err != nil {
		return err
	}
	pci.EnableBusMaster(pci.PortConfig{IO: env.Ports32}, c.dev)
	mem, err := env.MapMMIO(base, MMIOBytes)
	if err != nil {
		return fmt.Errorf("map the registers at %#x: %w", base, err)
	}
	nic, err := New(MMIO(mem), env.DMAPage, c.model)
	if err != nil {
		return err
	}
	handler := nic.Interrupt // an INTx line may be shared (W22-S01)
	if vec.Kind != pci.INTx {
		handler = func() bool { nic.Interrupt(); return true }
	}
	pci.Serve(env, vec, "r8169", handler)
	name := netdev.RegisterNext(nic)
	pci.ClaimFor(c.dev, "r8169", fmt.Sprintf("%s, %s xid %#03x, %v", name, c.model.Name, nic.XID(), vec))
	env.Log.Infof("%s: %s xid %#03x, %v, link %s, phy %s, %v, %d-entry rings",
		name, c.model.Name, nic.XID(), nic.MAC(), nic.Link(), nic.PHY(), vec, RingEntries)
	return nil
}
