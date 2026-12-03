// usbrndis.go is an RNDIS function as a network card (W42-S03): the
// control interface Linux's rndis_host matches (e0.01.03, ef.04.01,
// 02.02.ff; IsRNDIS), its data interface named by the union descriptor or
// else the next one, the device initialised and asked its MAC and largest
// frame, the packet filter set, then frames behind PACKET_MSG headers
// (package rndis) on the usbnet card. The interrupt endpoint's
// RESPONSE_AVAILABLE fetches what the device has to say: media changes
// move the link, a KEEPALIVE is answered. Never sends a second command
// before the first is answered. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S03).
package usb

import (
	"encoding/binary"
	"errors"
	"fmt"

	"burrow/kernel/driver"
	"burrow/kernel/netdev"
	"burrow/kernel/usb/rndis"
)

const (
	reqSendEncapsulated = 0x00 // CDC 1.2 §6.2.1
	reqGetEncapsulated  = 0x01
	rndisRxBytes        = 4096 // a transfer's largest, offered to the device: the xHCI's one page
	rndisMinMTU         = 576
	rndisFilter         = rndis.FilterDirected | rndis.FilterBroadcast | rndis.FilterAllMulticst
)

// rndisControl carries control messages over endpoint 0 to the control
// interface.
type rndisControl struct {
	d   Device
	ifc uint16
}

func (t rndisControl) Command(msg []byte) error {
	_, err := t.d.Control(Setup{RequestType: TypeClass | RecipInterface, Request: reqSendEncapsulated,
		Index: t.ifc, Length: uint16(len(msg))}, msg)
	return err
}

// Response fetches the device's next message; a device with none may
// stall the request (Android's gadget does): that is none.
func (t rndisControl) Response(buf []byte) (int, error) {
	n, err := t.d.Control(Setup{RequestType: DirIn | TypeClass | RecipInterface, Request: reqGetEncapsulated,
		Index: t.ifc, Length: uint16(len(buf))}, buf)
	if errors.Is(err, ErrStall) {
		return 0, nil
	}
	return n, err
}

// rndisFraming puts each frame behind its header, with a byte of padding
// inside a message that would fill its last packet, and takes every
// message from one transfer (a device ends each with a short or
// zero-length packet; QEMU's hands each transfer one message).
type rndisFraming struct{ outPacket int }

func (rndisFraming) rxBytes() int { return rndisRxBytes }

func (rndisFraming) unwrap(b []byte, each func([]byte)) error { return rndis.Unwrap(b, each) }

func (f rndisFraming) wrap(frame []byte) []byte { return rndis.WrapPadded(frame, f.outPacket) }

// rndisData is the data interface: the union descriptor's, else the next.
func rndisData(cfg Config, ctl Interface) (Interface, bool) {
	if u, ok := functional(ctl, cdcUnion); ok && len(u) >= 4 {
		return cfg.Interface(u[3])
	}
	return cfg.Interface(ctl.Number + 1)
}

// openRNDIS initialises the function and starts its card.
func openRNDIS(d Device, cfg Config, ctl Interface, warn func(string, ...any)) (*Card, error) {
	data, ok := rndisData(cfg, ctl)
	if !ok {
		return nil, fmt.Errorf("no data interface")
	}
	setting, in, out, ok := dataSetting(data)
	if !ok {
		return nil, fmt.Errorf("data interface %d: no bulk IN and OUT", data.Number)
	}
	if setting.AltSetting != 0 {
		if err := SetInterface(d, data.Number, setting.AltSetting); err != nil {
			return nil, fmt.Errorf("data interface %d setting %d: %w", data.Number, setting.AltSetting, err)
		}
	}
	conn := rndis.New(rndisControl{d: d, ifc: uint16(ctl.Number)})
	conn.Warn = warn
	info, err := conn.Init(rndisRxBytes)
	if err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	b, err := conn.Query(rndis.OIDPermanentAddr)
	if err != nil || len(b) < 6 {
		return nil, fmt.Errorf("MAC address: %d bytes, %v", len(b), err)
	}
	var mac netdev.MAC
	copy(mac[:], b)
	mtu := ethMTU
	if b, err := conn.Query(rndis.OIDMaxFrameSize); err == nil && len(b) >= 4 {
		if v := int(binary.LittleEndian.Uint32(b)); v >= rndisMinMTU {
			mtu = min(v, ethMTU)
		}
	}
	if t := int(info.MaxTransfer); t > 0 && t < rndis.PacketHeaderBytes+ethHeaderBytes+mtu {
		mtu = max(t-rndis.PacketHeaderBytes-ethHeaderBytes, rndisMinMTU) // as Linux's rndis_bind
	}
	if err := conn.SetOID(rndis.OIDPacketFilter, binary.LittleEndian.AppendUint32(nil, rndisFilter)); err != nil {
		return nil, fmt.Errorf("packet filter: %w", err)
	}
	conn.QueryLink()
	var notify *Endpoint
	if ep, ok := interruptIn(ctl); ok {
		notify = &ep
	}
	c, err := openCard("rndis", d, rndisFraming{outPacket: int(out.MaxPacket)}, in, out, notify, mac, mtu, warn)
	if err != nil {
		return nil, err
	}
	c.link.Store(conn.LinkUp())
	conn.OnLink(func(up bool) { c.link.Store(up) })
	c.onNote = func([]byte) {
		if err := conn.Notified(); err != nil {
			warn("rndis: %v", err)
		}
	}
	c.start()
	return c, nil
}

// startRNDIS opens the card and registers it.
func startRNDIS(env *driver.Env, d Device, cfg Config, ctl Interface) (string, error) {
	c, err := openRNDIS(d, cfg, ctl, env.Log.Warnf)
	if err != nil {
		return "", err
	}
	name := register(env, c)
	env.Log.Infof("%s: rndis, MAC %v, MTU %d", name, c.MAC(), c.MTU())
	return " " + name, nil
}
