// cdcecm.go is CDC-ECM, the standard USB Ethernet class (W42-S01): a
// communications interface (02.06.00) whose union descriptor names its
// data interface, whose Ethernet descriptor names the MAC's string and the
// largest segment, and a data interface whose alternate setting with two
// bulk endpoints carries one frame per transfer. A frame that fills its
// last packet exactly gets a byte of padding, as Linux's usbnet sends it,
// since the device would otherwise wait for a zero-length packet. The
// card is registered as the next free ethN. CDC 1.2 §5.2.3, ECM 1.2 §3,
// §5, §6. Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S01).
package usb

import (
	"encoding/binary"
	"fmt"

	"burrow/kernel/driver"
	"burrow/kernel/netdev"
)

// Functional descriptor subtypes and requests (CDC 1.2 §5.2.3, ECM 1.2 §6.2).
const (
	cdcUnion             = 0x06
	cdcEthernet          = 0x0F
	reqSetPacketFilter   = 0x43
	packetFilterAllMulti = 0x02
	packetFilterDirected = 0x04
	packetFilterBcast    = 0x08
	ecmRxBytes           = 2048 // a frame (1514) in one transfer, a multiple of any bulk packet size
)

// functional is the class-specific descriptor of subtype sub ([0x24, sub, ...]).
func functional(ifc Interface, sub byte) ([]byte, bool) {
	for _, x := range ifc.Extra {
		if len(x) >= 2 && x[1] == sub {
			return x, true
		}
	}
	return nil, false
}

// dataSetting is the data interface's setting with bulk IN and OUT.
func dataSetting(data Interface) (Interface, Endpoint, Endpoint, bool) {
	for _, s := range append([]Interface{data}, data.Alts...) {
		if in, out, ok := bulkEndpoints(s); ok {
			return s, in, out, true
		}
	}
	return Interface{}, Endpoint{}, Endpoint{}, false
}

// ecmFraming is one frame per transfer.
type ecmFraming struct{ outPacket int }

func (ecmFraming) rxBytes() int { return ecmRxBytes }

func (ecmFraming) unwrap(b []byte, each func([]byte)) error {
	each(b)
	return nil
}

func (f ecmFraming) wrap(frame []byte) []byte {
	if f.outPacket > 0 && len(frame)%f.outPacket == 0 {
		return append(frame, 0)
	}
	return frame
}

// openECM finds an ECM function's data interface, MAC and segment size in
// cfg, selects the data setting and starts the card.
func openECM(d Device, cfg Config, ctl Interface, warn func(string, ...any)) (*Card, error) {
	u, ok := functional(ctl, cdcUnion)
	if !ok || len(u) < 4 {
		return nil, fmt.Errorf("no union descriptor")
	}
	data, ok := cfg.Interface(u[3])
	if !ok {
		return nil, fmt.Errorf("no data interface %d", u[3])
	}
	setting, in, out, ok := dataSetting(data)
	if !ok {
		return nil, fmt.Errorf("data interface %d: no bulk IN and OUT", data.Number)
	}
	e, ok := functional(ctl, cdcEthernet)
	if !ok || len(e) < 9 {
		return nil, fmt.Errorf("no Ethernet descriptor")
	}
	mac, ok := parseMAC(ReadString(d, e[2]))
	if !ok {
		return nil, fmt.Errorf("no MAC in string %d", e[2])
	}
	mtu := ethMTU
	if seg := int(binary.LittleEndian.Uint16(e[7:])); seg > ethHeaderBytes+64 {
		mtu = min(seg-ethHeaderBytes, ethMTU)
	}
	if setting.AltSetting != 0 { // ECM 1.2 §3.3: setting 0 first, which resets the function
		if err := SetInterface(d, data.Number, 0); err != nil {
			return nil, fmt.Errorf("data interface %d setting 0: %w", data.Number, err)
		}
		if err := SetInterface(d, data.Number, setting.AltSetting); err != nil {
			return nil, fmt.Errorf("data interface %d setting %d: %w", data.Number, setting.AltSetting, err)
		}
	}
	d.Control(Setup{RequestType: TypeClass | RecipInterface, Request: reqSetPacketFilter, // optional: a device may stall it
		Value: packetFilterDirected | packetFilterBcast | packetFilterAllMulti, Index: uint16(ctl.Number)}, nil)
	var notify *Endpoint
	if ep, ok := interruptIn(ctl); ok {
		notify = &ep
	}
	return newCard("cdc-ecm", d, ecmFraming{outPacket: int(out.MaxPacket)}, in, out, notify, mac, mtu, warn)
}

// startECM opens the card and registers it.
func startECM(env *driver.Env, d Device, cfg Config, ctl Interface) (string, error) {
	c, err := openECM(d, cfg, ctl, env.Log.Warnf)
	if err != nil {
		return "", err
	}
	name := netdev.RegisterNext(c)
	env.Log.Infof("%s: cdc-ecm, MAC %v, MTU %d", name, c.MAC(), c.MTU())
	return " " + name, nil
}
