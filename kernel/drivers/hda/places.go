// places.go says where a codec is heard and what it hears (W61-S01): every
// connected output pin that reaches a DAC, and of those the ones to use now.
// Headphones plugged in silence the rest; else a plugged line out silences
// the speakers; else the speakers play. A socket that cannot say whether
// something is in it always plays, so that nobody is left in silence for
// want of a contact. Microphones go by the same rule: one just plugged in
// comes before the built-in one. Pure: verbs go through Verber, and who
// asks how often is jacks.go's business. Docs: docs/02-architecture/
// ARCHITECTURE.md, PIT-108.
package hda

import (
	"slices"
	"sort"
	"strings"
)

const (
	verbGetSense   = 0xF09 << 8
	verbExecSense  = 0x709 << 8
	pinCapTrigger  = 1 << 1 // the contact is measured only when asked to
	pinCapPresence = 1 << 2
	cfgNoPresence  = 1 << 8 // the board's maker says the contact is not wired
	senseHere      = 1 << 31
	deviceLineOut  = 0
	deviceSpeaker  = 1
	deviceHP       = 2
)

// Jacks is what is known of the sockets: true for a pin with something in
// it, false for an empty one; a pin that cannot tell is not in it.
type Jacks map[int]bool

// senses says whether the pin is a socket that knows what is in it. A
// speaker never is: some firmware calls one a socket, always empty.
func (w Widget) senses() bool {
	return w.Type == TypePin && w.connected() && w.Config>>30 != connFixed && w.Device() != deviceSpeaker &&
		w.PinCaps&pinCapPresence != 0 && w.Config&cfgNoPresence == 0
}

// Sense asks every such socket that c uses.
func (c *Codec) Sense(v Verber) (Jacks, error) {
	jacks := Jacks{}
	for _, w := range c.sorted() {
		_, in := inputRank(w, nil)
		if !w.senses() || !in && !w.plays() {
			continue
		}
		if w.PinCaps&pinCapTrigger != 0 {
			if _, err := v.Verb(c.CAd, w.NID, verbExecSense); err != nil {
				return nil, err
			}
		}
		r, err := v.Verb(c.CAd, w.NID, verbGetSense)
		if err != nil {
			return nil, err
		}
		jacks[w.NID] = r&senseHere != 0
	}
	return jacks, nil
}

// plays says whether the pin is a line out, a speaker or headphones.
func (w Widget) plays() bool {
	_, ok := pinRank[w.Device()]
	return ok && w.Type == TypePin && w.PinCaps&pinCapOut != 0 && w.connected()
}

func (c *Codec) sorted() []Widget {
	list := make([]Widget, 0, len(c.Widgets))
	for _, w := range c.Widgets {
		list = append(list, w)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].NID < list[j].NID })
	return list
}

// OutputPaths is a path for every pin that can be heard, the best kind
// first: line out, speaker, headphones.
func (c *Codec) OutputPaths() ([]Path, error) {
	var paths []Path
	for _, w := range c.sorted() {
		if !w.plays() {
			continue
		}
		if p, ok := c.search(w.NID, map[int]bool{}, 0); ok {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return nil, ErrNoPath
	}
	rank := func(p Path) int { return pinRank[c.Widgets[p.Nodes[0]].Device()] }
	slices.SortStableFunc(paths, func(a, b Path) int { return rank(a) - rank(b) })
	return paths, nil
}

// Heard is which of all to play through while the sockets are as jacks says.
func (c *Codec) Heard(all []Path, jacks Jacks) []Path {
	pick := func(want func(w Widget, plugged, known bool) bool) []Path {
		var out []Path
		for _, p := range all {
			nid := p.Nodes[0]
			plugged, known := jacks[nid]
			if want(c.Widgets[nid], plugged, known) {
				out = append(out, p)
			}
		}
		return out
	}
	for _, kind := range []int{deviceHP, deviceLineOut} {
		if len(pick(func(w Widget, plugged, _ bool) bool { return plugged && w.Device() == kind })) == 0 {
			continue
		}
		return pick(func(w Widget, plugged, known bool) bool {
			return plugged && w.Device() == kind || !known && w.Config>>30 != connFixed && w.Device() != deviceSpeaker
		})
	}
	if out := pick(func(w Widget, _, known bool) bool { return !known }); len(out) > 0 {
		return out
	}
	return all // every socket says it is empty and there is no speaker: one may be wrong
}

// Names is String for several paths.
func (c *Codec) Names(paths []Path) string {
	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = c.String(p)
	}
	return strings.Join(names, " + ")
}
