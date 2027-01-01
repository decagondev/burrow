// inpath.go finds and turns on a recording path (W60-S04, spec §7.3.3): from
// an ADC back through mixers and selectors to an input pin, the best of a
// built-in microphone, one in a socket and line in, found by search like
// the output's (codec.go). Setting it up powers every node, selects each
// connection, unmutes each input amplifier at 0 dB, turns the pin's input
// and a microphone's supply voltage on, and gives a microphone 20 dB more,
// as other systems do. Pure: verbs go through Verber.
package hda

import (
	"errors"
	"fmt"
	"sort"
)

const (
	pinCtlIn    = 0x20
	pinVref50   = 1 // pin control 2:0
	pinVref80   = 4
	pinCapVref  = 8 // pin capabilities 15:8: a bit for each value of pin control 2:0
	deviceLine  = 0x8
	deviceMic   = 0xA
	connFixed   = 2 // a pin default's port connectivity: built in
	micBoostDB4 = 80
)

var errNoInput = errors.New("no input pin reaches an ADC")

// inputRank orders the pins to record from; false for one that is none. A
// microphone that was plugged in comes before the built-in one, a socket
// that cannot tell after it, and one known to be empty last.
func inputRank(w Widget, jacks Jacks) (int, bool) {
	if w.Type != TypePin || w.PinCaps&pinCapIn == 0 || !w.connected() {
		return 0, false
	}
	plugged, known := jacks[w.NID]
	line := w.Device() == deviceLine
	switch {
	case w.Device() != deviceMic && !line:
		return 0, false
	case !line && plugged:
		return 0, true
	case !line && w.Config>>30 == connFixed:
		return 1, true
	case !line && !known:
		return 2, true
	case line && plugged:
		return 3, true
	case line && !known:
		return 4, true
	case !line:
		return 5, true
	}
	return 6, true
}

// InputPath is the path from an ADC (Nodes[0]) to the best input pin (the
// last) while the sockets are as jacks says, Index as an output path's.
func (c *Codec) InputPath(jacks Jacks) (Path, error) {
	var pins, adcs []Widget
	for _, w := range c.Widgets {
		if _, ok := inputRank(w, jacks); ok {
			pins = append(pins, w)
		} else if w.Type == TypeInput {
			adcs = append(adcs, w)
		}
	}
	sort.Slice(adcs, func(i, j int) bool { return adcs[i].NID < adcs[j].NID })
	sort.Slice(pins, func(i, j int) bool {
		a, _ := inputRank(pins[i], jacks)
		b, _ := inputRank(pins[j], jacks)
		return a < b || a == b && pins[i].NID < pins[j].NID
	})
	for _, pin := range pins {
		for _, adc := range adcs {
			if p, ok := c.reach(adc.NID, pin.NID, map[int]bool{}, 0); ok {
				return p, nil
			}
		}
	}
	return Path{}, errNoInput
}

// reach searches from nid through its connections to the pin.
func (c *Codec) reach(nid, pin int, seen map[int]bool, depth int) (Path, bool) {
	if nid == pin {
		return Path{Nodes: []int{nid}}, true
	}
	w, ok := c.Widgets[nid]
	if !ok || seen[nid] || depth > maxPathDepth || depth > 0 && w.Type != TypeMixer && w.Type != TypeSelector {
		return Path{}, false
	}
	seen[nid] = true
	defer delete(seen, nid)
	for i, next := range w.Conns {
		if rest, ok := c.reach(next, pin, seen, depth+1); ok {
			return Path{Nodes: append([]int{nid}, rest.Nodes...), Index: append([]int{i}, rest.Index...)}, true
		}
	}
	return Path{}, false
}

// SetUpInput powers and unmutes p and gives its ADC stream tag and format.
func (c *Codec) SetUpInput(v Verber, p Path, tag int, format uint16) error {
	var err error
	send := func(nid int, verb uint32) {
		if _, e := v.Verb(c.CAd, nid, verb); e != nil && err == nil {
			err = fmt.Errorf("node %d verb %#x: %w", nid, verb, e)
		}
	}
	err = c.powerUp(v)
	for i, nid := range p.Nodes[:len(p.Nodes)-1] {
		w := c.Widgets[nid]
		send(nid, verbSetPower|0)
		if w.Type != TypeMixer && len(w.Conns) > 1 {
			send(nid, verbSetSelect|uint32(p.Index[i]))
		}
		if w.Caps&capInAmp != 0 {
			send(nid, verbSetAmp|ampInLR|uint32(p.Index[i])<<8|c.zeroDB(v, w, paramInAmpCaps))
		}
		if w.Caps&capOutAmp != 0 {
			send(nid, verbSetAmp|ampOutLR|c.zeroDB(v, w, paramOutAmpCaps))
		}
	}
	pin := c.Widgets[p.Nodes[len(p.Nodes)-1]]
	send(pin.NID, verbSetPower|0)
	send(pin.NID, verbSetPinCtl|pinControl(pin))
	if pin.Caps&capInAmp != 0 {
		send(pin.NID, verbSetAmp|ampInLR|c.boost(v, pin))
	}
	send(p.Nodes[0], verbSetStream|uint32(tag)<<4)
	send(p.Nodes[0], verbSetFormat|uint32(format))
	return err
}

// pinControl turns the pin's input on, with the voltage a microphone wants.
func pinControl(pin Widget) uint32 {
	vref := pin.PinCaps >> pinCapVref
	switch {
	case pin.Device() != deviceMic:
	case vref&(1<<pinVref80) != 0:
		return pinCtlIn | pinVref80
	case vref&(1<<pinVref50) != 0:
		return pinCtlIn | pinVref50
	}
	return pinCtlIn
}

// boost is the step of the pin's amplifier nearest below 20 dB above its
// 0 dB for a microphone, and 0 dB for a line. Steps are in quarters of a dB.
func (c *Codec) boost(v Verber, pin Widget) uint32 {
	zero := c.zeroDB(v, pin, paramInAmpCaps)
	nid := c.AFG
	if pin.Caps&capAmpOverride != 0 {
		nid = pin.NID
	}
	caps, err := v.Verb(c.CAd, nid, verbGetParam|paramInAmpCaps)
	if err != nil || pin.Device() != deviceMic {
		return zero
	}
	most, size := caps>>8&0x7F, caps>>16&0x7F+1
	return min(most, zero+micBoostDB4/size)
}

// TurnOffInput takes the path's pin and its ADC out of use.
func (c *Codec) TurnOffInput(v Verber, p Path) error {
	if _, err := v.Verb(c.CAd, p.Nodes[0], verbSetStream); err != nil {
		return err
	}
	_, err := v.Verb(c.CAd, p.Nodes[len(p.Nodes)-1], verbSetPinCtl)
	return err
}

// InputString names the path as "pin 5 (microphone) -> adc 4".
func (c *Codec) InputString(p Path) string {
	pin := c.Widgets[p.Nodes[len(p.Nodes)-1]]
	name := "microphone"
	switch {
	case pin.Device() == deviceLine:
		name = "line in"
	case pin.Config>>30 == connFixed:
		name = "built-in microphone"
	}
	return fmt.Sprintf("pin %d (%s) -> adc %d", pin.NID, name, p.Nodes[0])
}
