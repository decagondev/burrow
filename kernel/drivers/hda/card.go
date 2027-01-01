// card.go sets one controller up as a card (W61-S01): the first of its
// codecs that can be heard, a stream out and one in. A controller none of
// whose codecs answers, or which only feeds a monitor's cable, is an error
// that says so and nothing more: the PC's other controllers are still
// tried (driver.go). Knows nothing of PCI. Docs: PIT-108.
package hda

import (
	"errors"
	"fmt"
	"strings"
)

// NewCard sets the controller's sound up; every codec that answered is in
// codecs, whether it can be heard or not, for the hardware report.
func NewCard(c *Controller, page DMAPage) (card *Card, codecs []*Codec, err error) {
	var why []string
	for _, cad := range c.Codecs() {
		codec, err := ReadCodec(c, cad)
		if err != nil {
			why = append(why, fmt.Sprintf("codec %d: %v", cad, err))
			continue
		}
		codecs = append(codecs, codec)
		if card != nil {
			continue
		}
		if card, err = openCodec(c, codec, page); err != nil {
			why = append(why, fmt.Sprintf("codec %d %08x: %v", cad, codec.Vendor, err))
		}
	}
	if card == nil {
		return nil, codecs, errors.New(strings.Join(why, "; "))
	}
	return card, codecs, nil
}

func openCodec(c *Controller, codec *Codec, page DMAPage) (*Card, error) {
	all, err := codec.OutputPaths()
	if err != nil {
		return nil, err
	}
	jacks, err := codec.Sense(c)
	if err != nil {
		return nil, err
	}
	card := &Card{codec: codec, v: c, all: all, jacks: jacks, seen: jacks}
	if card.out, err = NewStream(c, 0, codec, codec.Heard(all, jacks), page); err != nil {
		return nil, err
	}
	return card, nil
}

// openMicrophone adds the recording side and says what it hears; a codec
// with none leaves the card to playing.
func (c *Card) openMicrophone(ctl *Controller, page DMAPage) string {
	p, err := c.codec.InputPath(c.jacks)
	if err != nil {
		return "nothing: " + err.Error()
	}
	in, err := NewCapture(ctl, c.codec, p, page)
	if err != nil {
		return "nothing: " + err.Error()
	}
	c.in = in
	return c.codec.InputString(p)
}
