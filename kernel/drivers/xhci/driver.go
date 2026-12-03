// driver.go - the xhci driver's probe and start: every PCI function of
// class 0C.03.30 (an xHCI USB controller), its registers mapped from BAR 0,
// its interrupt chosen (MSI-X where it has it) and bus mastering on before
// the reset; then each connected port's device is enumerated and bound to
// package usb's class drivers, one log line per device, so a real
// machine's report shows what was found and what was not.
package xhci

import (
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/usb"
)

const (
	classSerialBus = 0x0C
	subclassUSB    = 0x03
	progIFXHCI     = 0x30
)

func init() { driver.Register(&xhciDriver{}) }

type xhciDriver struct{ devs []pci.Device }

func (*xhciDriver) Name() string { return "xhci" }

func (x *xhciDriver) Probe(env *driver.Env) bool {
	if env.Ports32 == nil || env.MapMMIO == nil || env.DMAPage == nil || env.IRQ == nil || !pci.Present(env.Ports32) {
		return false
	}
	for _, d := range pci.Scan(env.Ports32) {
		if d.Class == classSerialBus && d.Subclass == subclassUSB && d.ProgIF == progIFXHCI {
			x.devs = append(x.devs, d)
		}
	}
	return len(x.devs) > 0
}

func (x *xhciDriver) Start(env *driver.Env) error {
	ok := 0
	for i, dev := range x.devs {
		if err := start(env, dev, i); err != nil {
			env.Log.Warnf("controller %d (%v): %v", i, dev, err)
			continue
		}
		ok++
	}
	if ok == 0 {
		return fmt.Errorf("no usable xHCI controller of %d", len(x.devs))
	}
	return nil
}

type mmio []byte

// maxBARBytes bounds what start maps of a BAR that says it is bigger.
const maxBARBytes = 1 << 20

// Len lets the controller check an extended capability's offset (BUG-0075).
func (m mmio) Len() int { return len(m) }

func (m mmio) R32(off uint32) uint32 { return atomic.LoadUint32((*uint32)(unsafe.Pointer(&m[off]))) }
func (m mmio) W32(off uint32, v uint32) {
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&m[off])), v)
}

// regBytes is how much of BAR 0 the registers span: the ports, the
// runtime registers of interrupter 0 and every slot's doorbell.
func regBytes(caps mmio) uint64 {
	p1 := caps.R32(hcsParams1)
	end := max(caps.R32(capLength)&0xFF+opPorts+portStride*(p1>>24),
		caps.R32(rtsOff)&^0x1F+irERDP+8, caps.R32(dbOff)&^3+4*(p1&0xFF+1))
	return (uint64(end) + pageBytes - 1) &^ (pageBytes - 1)
}

func start(env *driver.Env, dev pci.Device, index int) error {
	base := dev.MemBase64(0)
	if base == 0 {
		return fmt.Errorf("BAR 0 is not memory")
	}
	vec, err := pci.Setup(env, dev, false)
	if err != nil {
		return err
	}
	pci.EnableBusMaster(pci.PortConfig{IO: env.Ports32}, dev)
	if usb3, usb2, ok := routeIntelPorts(pci.PortConfig{IO: env.Ports32}, dev); ok {
		env.Log.Infof("controller %d: Intel ports moved from EHCI (usb3 %#x, usb2 %#x)", index, usb3, usb2)
	}
	caps, err := env.MapMMIO(base, pageBytes)
	if err != nil {
		return fmt.Errorf("map BAR 0 at %#x: %w", base, err)
	}
	// BUG-0075: the whole BAR, as Linux maps it: the extended capabilities
	// (the firmware hand-off among them) may sit past the registers, at
	// 0x8000 of an Intel 8 Series controller's 64 KiB.
	n := regBytes(mmio(caps))
	if bar := pci.MemSize(pci.PortConfig{IO: env.Ports32}, dev, 0); bar > n && bar <= maxBARBytes {
		n = bar
	}
	mem, err := env.MapMMIO(base, n)
	if err != nil {
		return fmt.Errorf("map BAR 0 at %#x: %w", base, err)
	}
	h, err := New(mmio(mem), DMAPage(env.DMAPage))
	if err != nil {
		return err
	}
	h.Warn = env.Log.Warnf
	handler := h.Interrupt
	if vec.Kind != pci.INTx {
		// A message is the controller's alone, and one may arrive for
		// events an earlier call already took: never "nobody claimed".
		handler = func() bool { h.Interrupt(); return true }
	}
	pci.Serve(env, vec, "xhci", handler)
	ctl := fmt.Sprintf("controller %d: xHCI %x.%02x, %d ports, %d slots, %d-byte contexts, %v",
		index, h.Version>>8, h.Version&0xFF, h.Ports, h.Slots, int(h.ctx), vec)
	env.Log.Infof("%s", ctl)
	usb.Note(ctl)
	// BUG-0078: power the ports (an Intel controller leaves them off), let
	// the devices connect, attach them now (the boot stick before the disks
	// are mounted), then watch for the ones that come later.
	// W42-S06: a device pulled from a root port is released as a hub's
	// is (its pipes fail, Gone closes, a USB disk leaves the block layer)
	var mu sync.Mutex
	devs := map[int]*Device{}
	roots := &rootPorts{h: h, attached: map[int]bool{},
		attach: func(port int) {
			if d := attach(env, h, port); d != nil {
				mu.Lock()
				devs[port] = d
				mu.Unlock()
			}
		},
		detached: func(port int) {
			env.Log.Infof("port %d: disconnected", port)
			mu.Lock()
			d := devs[port]
			delete(devs, port)
			mu.Unlock()
			if d != nil {
				d.release()
			}
		}}
	if n := h.powerPorts(); n > 0 {
		env.Log.Infof("controller %d: powered %d ports", index, n)
		h.settle(n)
	}
	roots.scan()
	go roots.watch()
	return nil
}

// attach enumerates the device on a root-hub port and binds its
// interfaces (a hub's binds what is behind it, W28-S02); nil when none
// could be enumerated.
func attach(env *driver.Env, h *Controller, port int) *Device {
	d, err := h.Enumerate(port)
	if err != nil {
		usb.NotConnected(env, strconv.Itoa(port), err)
		return nil
	}
	usb.Connect(env, d.attached())
	return d
}
