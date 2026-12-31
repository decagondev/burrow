// port.go enumerates the device on a root-hub port (spec §4.3), or since
// W28-S02 on a hub's port (hub.go: the hub resets it): reset the port (a
// USB 2 port; a USB 3 port is enabled by its link training), take a slot, give the device an address with endpoint 0 at its speed's
// default packet size, correct the size from the first 8 bytes of the
// device descriptor, then read the whole descriptor and configuration.
// USB's settle times are real milliseconds (WAVE-27's risks): they are
// slept, never skipped.
package xhci

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"burrow/kernel/usb"
)

var errNoDevice = errors.New("nothing connected")

const (
	resetRecovery   = 10 * time.Millisecond // USB 2.0 §7.1.7.5, TRSTRCY
	addressRecovery = 10 * time.Millisecond // §9.2.6.3 asks 2 ms; Linux and real sticks want 10 (BUG-0081)
	powerSettle     = 20 * time.Millisecond
)

// Connected says whether a device is on the port.
func (h *Controller) Connected(port int) bool { return h.portsc(port)&portCCS != 0 }

// enumerateTries and the pauses before the second and third: a device the
// firmware was using a moment ago (the boot stick) may not answer its
// first descriptor request until it has been reset again (BUG-0079).
var enumerateTries = []time.Duration{0, 100 * time.Millisecond, 500 * time.Millisecond}

// resetPort enables the port and returns the device's speed; force resets
// it even when it is enabled already (a retry, BUG-0079).
func (h *Controller) resetPort(port int, force ...bool) (usb.Speed, error) {
	if h.portsc(port)&portPP == 0 {
		h.portWrite(port, portPP, 0)
		time.Sleep(powerSettle)
	}
	sc := h.portsc(port)
	if sc&portCCS == 0 {
		return 0, errNoDevice
	}
	h.portWrite(port, 0, sc&portChanges)
	if sc&portPED == 0 || len(force) > 0 && force[0] {
		h.portWrite(port, portPR, 0)
		if !wait(500*time.Millisecond, func() bool { return h.portsc(port)&portPRC != 0 }) {
			return 0, fmt.Errorf("reset did not finish (PORTSC %#x)", h.portsc(port))
		}
		h.portWrite(port, 0, portPRC)
		if sc = h.portsc(port); sc&portPED == 0 {
			return 0, fmt.Errorf("not enabled after reset (PORTSC %#x)", sc)
		}
	}
	time.Sleep(resetRecovery)
	return usb.Speed(h.portsc(port) >> portSpeedShift & portSpeedMask), nil
}

// place is where a device is: its root-hub port, the hub ports below it
// (route, depth, path) and the transaction translator it uses (W28-S02).
type place struct {
	rootPort       int
	route          uint32
	depth          int
	path           string
	ttSlot, ttPort int
}

// Enumerate addresses the device on root-hub port and reads its
// descriptors.
// BUG-0079: up to three tries, the port reset again before each retry, as
// Linux's hub_port_init retries; a failed try gives its slot back.
func (h *Controller) Enumerate(port int) (*Device, error) {
	var last error
	for try, pause := range enumerateTries {
		time.Sleep(pause)
		speed, err := h.resetPort(port, try > 0)
		if err != nil {
			last = err
			continue
		}
		d, err := h.enumerate(place{rootPort: port, path: strconv.Itoa(port)}, speed)
		if err == nil {
			return d, nil
		}
		last = fmt.Errorf("%v: %w", speed, err)
		if h.Warn != nil {
			h.Warn("port %d: try %d of %d: %v", port, try+1, len(enumerateTries), last)
		}
		if errors.Is(err, errNoDevice) {
			break
		}
	}
	return nil, last
}

// enumerate gives the device at p a slot and an address and reads its
// descriptors; on failure the slot is given back.
func (h *Controller) enumerate(p place, speed usb.Speed) (*Device, error) {
	ev, err := h.command(TRB{Control: cmdEnableSlot << ctlTypeSh})
	if err != nil {
		return nil, err
	}
	d, err := h.newDevice(ev.slot(), p, speed)
	if err != nil {
		return nil, err
	}
	if err := d.describe(); err != nil {
		d.release()
		return nil, err
	}
	return d, nil
}

// describe addresses d and reads its device descriptor, configuration and
// product string.
func (d *Device) describe() error {
	if err := d.address(); err != nil {
		return err
	}
	head := make([]byte, 8)
	if _, err := usb.GetDescriptor(d, usb.DescDevice, 0, 0, head); err != nil {
		return fmt.Errorf("device descriptor: %w", err)
	}
	dd, _ := usb.ParseDevice(head) // 8 bytes: only MaxPacket0
	if m := maxPacket0(d.Speed, dd.MaxPacket0); m != d.mps0 && m >= 8 {
		if err := d.setMaxPacket0(m); err != nil {
			return err
		}
	}
	full := make([]byte, 18)
	n, err := usb.GetDescriptor(d, usb.DescDevice, 0, 0, full)
	if err != nil {
		return fmt.Errorf("device descriptor: %w", err)
	}
	if d.Desc, err = usb.ParseDevice(full[:n]); err != nil {
		return err
	}
	if d.Configs, err = usb.ReadConfigs(d, int(d.Desc.NumConfigs)); err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	d.Config = d.Configs[usb.Choose(d.Configs)]
	d.Product = usb.ReadString(d, d.Desc.IProduct)
	return nil
}

func (h *Controller) newDevice(slot int, p place, speed usb.Speed) (*Device, error) {
	if slot <= 0 || slot > h.Slots {
		return nil, fmt.Errorf("slot %d out of range", slot)
	}
	d := &Device{h: h, Slot: slot, Port: p.rootPort, Speed: speed, lastDCI: 1, mps0: defaultMaxPacket0(speed),
		place: p, gone: make(chan struct{}), freed: make(chan struct{}), children: map[int]*Device{}}
	var outPA, ringPA uint64
	var err error
	var ring []byte
	if _, outPA, err = h.page(); err != nil {
		return nil, err
	}
	if d.in, d.inPA, err = h.page(); err != nil {
		return nil, err
	}
	if ring, ringPA, err = h.page(); err != nil {
		return nil, err
	}
	if d.data, d.dataPA, err = h.page(); err != nil {
		return nil, err
	}
	d.ep0 = NewRing(ring, ringPA, trbNoOp)
	le.PutUint64(h.dcbaa[8*slot:], outPA)
	return d, nil
}

// address sends Address Device: the slot and endpoint 0 (spec §4.6.5).
func (d *Device) address() error {
	l := d.h.ctx
	l.inputControl(d.in, 1<<0|1<<1)
	l.slotContext(d.in, d.slotInfo())
	l.endpointContext(d.in, 1, epControl, d.mps0, 0, d.ep0.base())
	_, err := d.h.command(TRB{Param: d.inPA, Control: cmdAddress<<ctlTypeSh | uint32(d.Slot)<<ctlSlotSh})
	if err != nil {
		return fmt.Errorf("address device: %w", err)
	}
	time.Sleep(addressRecovery)
	return nil
}

// setMaxPacket0 corrects endpoint 0's packet size (Evaluate Context).
func (d *Device) setMaxPacket0(m int) error {
	l := d.h.ctx
	l.inputControl(d.in, 1<<1)
	l.endpointContext(d.in, 1, epControl, m, 0, d.ep0.base())
	if _, err := d.h.command(TRB{Param: d.inPA, Control: cmdEvaluate<<ctlTypeSh | uint32(d.Slot)<<ctlSlotSh}); err != nil {
		return fmt.Errorf("endpoint 0 packet size %d: %w", m, err)
	}
	d.mps0 = m
	return nil
}
