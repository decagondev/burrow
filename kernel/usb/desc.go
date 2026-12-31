// desc.go parses the device and configuration descriptors (USB 2.0
// §9.6). It never trusts a length: a descriptor that runs past its buffer
// is an error, and an unknown descriptor type is skipped by its length.
package usb

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// DeviceDescriptor is the 18-byte device descriptor.
type DeviceDescriptor struct {
	USB                          uint16 // bcdUSB
	Class, SubClass, Protocol    uint8
	MaxPacket0                   uint8 // endpoint 0's packet size (a power of two, the exponent from USB 3)
	Vendor, Product, Release     uint16
	IManufacturer, IProduct, ISN uint8
	NumConfigs                   uint8
}

const deviceDescBytes = 18

var errShort = errors.New("usb: descriptor too short")

// ParseDevice reads a device descriptor (at least its first 8 bytes give
// MaxPacket0; the rest need all 18).
func ParseDevice(b []byte) (DeviceDescriptor, error) {
	if len(b) < 8 || b[1] != DescDevice {
		return DeviceDescriptor{}, fmt.Errorf("usb: not a device descriptor (% x)", b[:min(len(b), 2)])
	}
	d := DeviceDescriptor{USB: binary.LittleEndian.Uint16(b[2:]), Class: b[4], SubClass: b[5],
		Protocol: b[6], MaxPacket0: b[7]}
	if len(b) < deviceDescBytes {
		return d, errShort
	}
	d.Vendor = binary.LittleEndian.Uint16(b[8:])
	d.Product = binary.LittleEndian.Uint16(b[10:])
	d.Release = binary.LittleEndian.Uint16(b[12:])
	d.IManufacturer, d.IProduct, d.ISN, d.NumConfigs = b[14], b[15], b[16], b[17]
	return d, nil
}

// Endpoint is an endpoint descriptor.
type Endpoint struct {
	Address    uint8 // bit 7: IN
	Attributes uint8 // bits 1:0: the transfer type
	MaxPacket  uint16
	Interval   uint8

	// W60-S06, for isochronous endpoints
	More        uint8  // more packets in the same microframe (high speed: 0 to 2)
	Burst, Mult uint8  // from a USB 3 device's companion descriptor
	Class       []byte // the class-specific endpoint descriptor, type byte first
}

// Transfer types (bmAttributes bits 1:0).
const (
	XferControl   = 0
	XferIso       = 1
	XferBulk      = 2
	XferInterrupt = 3
)

func (e Endpoint) In() bool    { return e.Address&0x80 != 0 }
func (e Endpoint) Number() int { return int(e.Address & 0x0F) }
func (e Endpoint) Type() int   { return int(e.Attributes & 3) }

// Feedback says an isochronous endpoint carries the device's clock, not data
// (USB 2.0 §9.6.6: usage type 1).
func (e Endpoint) Feedback() bool { return e.Type() == XferIso && e.Attributes>>4&3 == 1 }

// Interface is one interface (alternate setting 0) and its endpoints;
// since W42-S01 also its class-specific descriptors (CDC's functional
// descriptors, whole, type byte first) and its other alternate settings.
type Interface struct {
	Number, Class, SubClass, Protocol uint8
	AltSetting                        uint8
	Endpoints                         []Endpoint
	Extra                             [][]byte    // class-specific (CS_INTERFACE) descriptors, each whole
	Alts                              []Interface // alternate settings other than 0, in order
}

// Config is a configuration and its interfaces.
type Config struct {
	Value       uint8 // bConfigurationValue, for SET_CONFIGURATION
	TotalLength uint16
	Interfaces  []Interface
}

const configDescBytes = 9

// ParseConfig reads a configuration descriptor and what follows it. With
// only its first 9 bytes it gives TotalLength, the size to read again.
func ParseConfig(b []byte) (Config, error) {
	if len(b) < configDescBytes || b[1] != DescConfig {
		return Config{}, fmt.Errorf("usb: not a configuration descriptor")
	}
	c := Config{TotalLength: binary.LittleEndian.Uint16(b[2:]), Value: b[5]}
	if c.TotalLength < configDescBytes { // BUG-0342: 0 crashed the kernel
		return c, fmt.Errorf("usb: a configuration of %d bytes", c.TotalLength)
	}
	b = b[:min(len(b), int(c.TotalLength))]
	var cur *Interface // the setting endpoints and class descriptors go to
	for off := int(b[0]); off < len(b); {
		n := int(b[off])
		if n < 2 || off+n > len(b) {
			return c, fmt.Errorf("usb: descriptor at %d runs past %d bytes", off, len(b))
		}
		d := b[off : off+n]
		switch {
		case d[1] == DescInterface && n >= 9:
			cur = c.addInterface(Interface{Number: d[2], AltSetting: d[3], Class: d[5], SubClass: d[6], Protocol: d[7]})
		case d[1] == DescEndpoint && n >= 7 && cur != nil:
			cur.Endpoints = append(cur.Endpoints, Endpoint{Address: d[2], Attributes: d[3],
				MaxPacket: binary.LittleEndian.Uint16(d[4:]) & 0x7FF, More: d[5] >> 3 & 3, Interval: d[6]})
		case d[1] == DescCompanion && n >= 6 && cur != nil && len(cur.Endpoints) > 0:
			ep := &cur.Endpoints[len(cur.Endpoints)-1]
			ep.Burst, ep.Mult = d[2]&0xF, d[3]&3
		case d[1] == DescCSEndpoint && cur != nil && len(cur.Endpoints) > 0:
			cur.Endpoints[len(cur.Endpoints)-1].Class = append([]byte(nil), d[1:]...)
		case d[1] == DescCSInterface && cur != nil:
			cur.Extra = append(cur.Extra, append([]byte(nil), d[1:]...))
		}
		off += n
	}
	return c, nil
}

// addInterface records an interface descriptor: alternate setting 0 as a
// new interface, another setting under the interface of its number (nil
// when there is none: a setting before its setting 0 is ignored).
func (c *Config) addInterface(ifc Interface) *Interface {
	if ifc.AltSetting == 0 {
		c.Interfaces = append(c.Interfaces, ifc)
		return &c.Interfaces[len(c.Interfaces)-1]
	}
	for i := range c.Interfaces {
		if p := &c.Interfaces[i]; p.Number == ifc.Number {
			p.Alts = append(p.Alts, ifc)
			return &p.Alts[len(p.Alts)-1]
		}
	}
	return nil
}

// Interface is the configuration's interface number n.
func (c Config) Interface(n uint8) (Interface, bool) {
	for _, ifc := range c.Interfaces {
		if ifc.Number == n {
			return ifc, true
		}
	}
	return Interface{}, false
}

// ReadConfigs reads every configuration the device offers (W42-S01): n is
// the device descriptor's NumConfigs (at least one is read).
func ReadConfigs(d Device, n int) ([]Config, error) {
	var out []Config
	for i := 0; i < max(n, 1); i++ {
		c, err := readConfig(d, uint8(i))
		if err != nil {
			if i > 0 {
				return out, nil // the ones before it still serve
			}
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// ReadConfig reads configuration 0 whole: 9 bytes, then TotalLength.
func ReadConfig(d Device) (Config, error) { return readConfig(d, 0) }

func readConfig(d Device, index uint8) (Config, error) {
	head := make([]byte, configDescBytes)
	if _, err := GetDescriptor(d, DescConfig, index, 0, head); err != nil {
		return Config{}, err
	}
	c, err := ParseConfig(head)
	if err != nil {
		return c, err
	}
	full := make([]byte, max(int(c.TotalLength), configDescBytes))
	n, err := GetDescriptor(d, DescConfig, index, 0, full)
	if err != nil {
		return c, err
	}
	return ParseConfig(full[:n])
}
