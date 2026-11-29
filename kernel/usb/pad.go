// pad.go binds a HID interface that is not a boot keyboard or mouse
// (W40-S03): it reads the interface's report descriptor, and if
// ParseReport finds a gamepad or a joystick, makes its event device through
// driver.Env.Pad and feeds it each report's changes (padmap.go) from a
// goroutine of its own, which removes the device when its pipe fails (the
// pad was pulled out). Never blocks the caller on a report.
package usb

import (
	"fmt"

	"burrow/kernel/driver"
)

const (
	descHIDReport  = 0x22
	reportDescMax  = 1024 // gamepads' descriptors are a few hundred bytes
	descDeviceSize = 18
)

// startPad reads ifc's report descriptor and, for a pad, starts its reader.
func startPad(env *driver.Env, d Device, ifc Interface) (string, error) {
	if env.Pad == nil {
		return "hid (no input devices)", nil
	}
	desc := make([]byte, reportDescMax)
	n, err := d.Control(Setup{RequestType: DirIn | RecipInterface, Request: ReqGetDescriptor,
		Value: descHIDReport << 8, Index: uint16(ifc.Number), Length: reportDescMax}, desc)
	if err != nil {
		return "hid", fmt.Errorf("report descriptor: %w", err)
	}
	r, err := ParseReport(desc[:n])
	if err != nil {
		return fmt.Sprintf("hid (%v)", err), nil
	}
	ep, ok := interruptIn(ifc)
	if !ok {
		return "gamepad", fmt.Errorf("no interrupt IN endpoint")
	}
	var dd DeviceDescriptor
	head := make([]byte, descDeviceSize)
	if _, err := GetDescriptor(d, DescDevice, 0, 0, head); err == nil {
		dd, _ = ParseDevice(head)
	}
	d.Control(Setup{RequestType: TypeClass | RecipInterface, Request: ReqSetIdle, Index: uint16(ifc.Number)}, nil)
	p, err := d.Open(ep)
	if err != nil {
		return "gamepad", err
	}
	kind := "joystick"
	if r.Application == usagePad {
		kind = "gamepad"
	}
	name := fmt.Sprintf("USB %s %04x:%04x", kind, dd.Vendor, dd.Product)
	feed, gone := env.Pad(r.Info(name, dd.Vendor, dd.Product, dd.Release))
	dec := NewDecoder(r)
	go func() {
		buf := make([]byte, max(int(ep.MaxPacket), 8))
		for {
			n, err := p.Transfer(buf)
			if err != nil {
				env.Log.Warnf("interface %d: %v; the %s is gone", ifc.Number, err, kind)
				gone()
				return
			}
			dec.Feed(buf[:n], feed)
		}
	}()
	return kind, nil
}
