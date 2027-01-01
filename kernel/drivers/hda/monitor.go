// monitor.go - the codec that feeds a monitor's cable (W61-S09), on Intel's
// graphics: Haswell's has a controller of its own, Skylake's and later ones
// sit beside the board's codec. It answers once the graphics driver has
// given it power, which also says which plug the monitor is on
// (sound.TheMonitor). Here: the pin of that plug, a converter, and the note
// every picture carries about its sound. Written from Linux's patch_hdmi.c.
package hda

import (
	"errors"
	"fmt"
	"strings"

	"burrow/kernel/sound"
)

const (
	nodeMaker      = 8 // Intel's own settings
	verbGetMaker   = 0xF81 << 8
	verbSetMaker   = 0x781 << 8
	makerAllPins   = 1 << 0 // else only the first shows
	makerDP12      = 1 << 1
	firstPlugPin   = 5 // port B's
	plugPins       = 3
	capDigital     = 1 << 9
	verbSetDigital = 0x70D << 8
	digitalOn      = 1
	verbChannels   = 0x72D << 8 // less one
	verbSlot       = 0x734 << 8 // a channel of ours, a place in the cable
	slots          = 8
	slotEmpty      = 0xF
	verbNoteAt     = 0x730 << 8
	verbNoteByte   = 0x731 << 8
	verbNoteSend   = 0x732 << 8
	noteAlways     = 0xC0
	noteBytes      = 32
	stereo         = 2
)

// intelMonitors are the codecs this was written for, by their graphics.
var intelMonitors = map[uint32]string{0x80862807: "Haswell", 0x80862809: "Skylake", 0x8086280b: "Kaby Lake"}

var errNoPlug = errors.New("the monitor's plug has no pin on this codec")

// openMonitor has output stream n play to m through codec.
func openMonitor(c *Controller, n int, codec *Codec, m *sound.Monitor, page DMAPage) (*Stream, *Codec, error) {
	set, err := c.Verb(codec.CAd, nodeMaker, verbGetMaker)
	if err != nil {
		return nil, codec, err
	}
	if set&(makerAllPins|makerDP12) != makerAllPins|makerDP12 {
		if _, err := c.Verb(codec.CAd, nodeMaker, verbSetMaker|set&0xFF|makerAllPins|makerDP12); err != nil {
			return nil, codec, err
		}
		if codec, err = ReadCodec(c, codec.CAd); err != nil { // it has grown
			return nil, codec, err
		}
	}
	path, err := codec.monitorPath(m.Port)
	if err != nil {
		return nil, codec, err
	}
	if err := codec.apart(c, path); err != nil {
		return nil, codec, err
	}
	s, err := NewStream(c, n, codec, []Path{path}, page)
	if err != nil {
		return nil, codec, err
	}
	return s, codec, codec.tellMonitor(c, path, m.DisplayPort)
}

// monitorPath is the way from a converter to plug port.
func (c *Codec) monitorPath(port int) (Path, error) {
	nid := firstPlugPin + port - 1
	w, ok := c.Widgets[nid]
	if port < 1 || port > plugPins || !ok || w.Type != TypePin || w.Caps&capDigital == 0 {
		return Path{}, errNoPlug
	}
	p, ok := c.search(nid, map[int]bool{}, 0)
	if !ok {
		return Path{}, ErrNoPath
	}
	return p, nil
}

// apart moves the other plugs off p's converter, which they all begin with:
// one that is not in use may hold it up.
func (c *Codec) apart(v Verber, p Path) error {
	for _, w := range c.sorted() {
		if w.Type != TypePin || w.NID == p.Nodes[0] || len(w.Conns) < 2 {
			continue
		}
		other := (p.Index[0] + 1) % len(w.Conns)
		if _, err := v.Verb(c.CAd, w.NID, verbSetSelect|uint32(other)); err != nil {
			return err
		}
	}
	return nil
}

// tellMonitor switches the converter to digital sound of two channels and
// has the pin send the note that says so with every picture.
func (c *Codec) tellMonitor(v Verber, p Path, displayPort bool) error {
	pin, dac := p.Nodes[0], p.DAC()
	type order struct {
		nid  int
		verb uint32
	}
	orders := []order{{dac, verbSetDigital | digitalOn}, {dac, verbChannels | (stereo - 1)}, {pin, verbNoteSend}}
	for i := range uint32(slots) {
		ch := i
		if i >= stereo {
			ch = slotEmpty
		}
		orders = append(orders, order{pin, verbSlot | ch<<4 | i})
	}
	orders = append(orders, order{pin, verbNoteAt})
	for _, b := range note(displayPort) {
		orders = append(orders, order{pin, verbNoteByte | uint32(b)})
	}
	orders = append(orders, order{pin, verbNoteAt}, order{pin, verbNoteSend | noteAlways})
	for _, o := range orders {
		if _, err := v.Verb(c.CAd, o.nid, o.verb); err != nil {
			return err
		}
	}
	return nil
}

// note is the audio infoframe (CTA-861): stereo, front left and right.
func note(displayPort bool) [noteBytes]byte {
	const kind, version, size, dpSize, dpVersion = 0x84, 1, 10, 0x1B, 0x11 << 2
	n := [noteBytes]byte{kind, version, size, 0, stereo - 1}
	if displayPort {
		return [noteBytes]byte{kind, dpSize, dpVersion, stereo - 1}
	}
	for i, b := range n {
		if i != 3 {
			n[3] -= b
		}
	}
	return n
}

// findMonitor opens the monitor's codec if it is one of codecs; why says
// what stood in the way, "" when there was none to open.
func findMonitor(c *Controller, n int, codecs []*Codec, page DMAPage) (s *Stream, detail, why string) {
	m := sound.TheMonitor()
	if m == nil {
		return nil, "", ""
	}
	for i, codec := range codecs {
		name, ok := intelMonitors[codec.Vendor]
		if !ok {
			continue
		}
		s, grown, err := openMonitor(c, n, codec, m, page)
		codecs[i] = grown
		if err != nil {
			return nil, "", fmt.Sprintf("monitor %q: %v", m.Name, err)
		}
		kind := "HDMI"
		if m.DisplayPort {
			kind = "DisplayPort"
		}
		return s, strings.TrimSpace(fmt.Sprintf("codec %d %08x (%s), monitor %s", codec.CAd, codec.Vendor, name, m.Name)) + ", " + kind, ""
	}
	return nil, "", ""
}
