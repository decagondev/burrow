// jacks.go watches a card's sockets (W61-S01) and moves the sound when
// something is plugged in or pulled out. It asks twice a second and does
// not wait for the codec to call (unsolicited responses): those come through
// the controller's interrupt, which the driver keeps off, and some codecs
// send none. A change counts once two looks agree, so a plug half way in
// does not flicker. Never runs for a codec without such sockets. Docs:
// docs/04-plan/waves/WAVE-61-bare-metal.md.
package hda

import (
	"maps"
	"time"
)

const jackLook = 500 * time.Millisecond

// Card is one codec's sound: where it plays, and what it records from.
type Card struct {
	codec *Codec
	v     Verber
	out   *Stream
	in    *Capture // nil without an input
	all   []Path   // every way out
	jacks Jacks    // as it is set up now
	seen  Jacks    // at the last look
}

// Look asks the sockets once and says what changed, "" when nothing did.
func (c *Card) Look() string {
	now, err := c.codec.Sense(c.v)
	if err != nil {
		return "" // a codec that did not answer: as it was
	}
	settled := maps.Equal(now, c.seen)
	c.seen = now
	if !settled || maps.Equal(now, c.jacks) {
		return ""
	}
	c.jacks = now
	heard := c.codec.Heard(c.all, now)
	said := "plays " + c.codec.Names(heard)
	if err := c.out.Use(heard); err != nil {
		said += ": " + err.Error()
	}
	if c.in == nil {
		return said
	}
	if p, err := c.codec.InputPath(now); err == nil {
		said += "; records " + c.codec.InputString(p)
		if err := c.in.Use(p); err != nil {
			said += ": " + err.Error()
		}
	}
	return said
}

// Unheard says whether the card has sockets only, and all say they are
// empty.
func (c *Card) Unheard() bool {
	for _, p := range c.all {
		if plugged, known := c.jacks[p.Nodes[0]]; plugged || !known {
			return false
		}
	}
	return true
}

// Watch looks for ever; it returns at once for a card with no such socket.
func (c *Card) Watch(say func(string)) {
	if len(c.jacks) == 0 {
		return
	}
	for {
		time.Sleep(jackLook)
		if s := c.Look(); s != "" {
			say(s)
		}
	}
}
