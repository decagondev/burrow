// desk.go chooses the card behind /dev/dsp (W60-S06). The first card built
// in is there for good; a headset, a speaker or a microphone that is
// plugged in takes over, playing and recording each by itself, and gives
// back when it is pulled out. Programs keep their open /dev/dsp and hear
// at most a short gap. With no card at all, /dev/dsp comes with the first
// one plugged in and stays (quiet.go). A second built-in card is /dev/dsp1
// and is left alone. Docs: ADR-0022, docs/man/man4/dsp.4.
package sound

import (
	"io/fs"
	"sync"

	"burrow/kernel/fs/devfs"
)

const mixerMode = 0o666

// Registrar is where device files are made (devfs.FS).
type Registrar interface {
	Register(name string, d devfs.Device, perm fs.FileMode) error
}

// Desk is the computer's sound.
type Desk struct {
	mu   sync.Mutex
	mix  *Mix // nil until there is a card
	mic  *Mic
	outs []Output // the built-in card's (or quiet) first; the last is in use
	ins  []source // the last of the highest rank is in use
}

// source is a microphone and how much it is wanted.
type source struct {
	in   Input
	rank int
}

const (
	rankBuiltIn = iota
	rankAlone   // a webcam's microphone
	rankHeadset // one with the speakers it belongs to
)

var desk Desk

// Install adds a card that is built in: /dev/dsp and /dev/mixer, or dsp1
// and mixer1 beside another. in is nil for a card that only plays. It
// returns the device's name.
func Install(dev Registrar, name string, out Output, in Input) (string, error) {
	return desk.install(dev, name, out, in)
}

// PlugIn has a card that was plugged in take over; unplug gives back. Each
// of out and in may be nil. Neither may be used by the desk after unplug.
func PlugIn(dev Registrar, name string, out Output, in Input) (unplug func(), err error) {
	return desk.plugIn(dev, name, out, in)
}

func (d *Desk) install(dev Registrar, name string, out Output, in Input) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.mix != nil {
		return register(dev, "1", name, NewMix(out), newMic(in))
	}
	d.mix, d.mic = NewMix(out), newMic(in)
	d.outs = []Output{out}
	if in != nil {
		d.ins = []source{{in, rankBuiltIn}}
	}
	return register(dev, "", name, d.mix, d.mic)
}

// newMic is a microphone that may be missing.
func newMic(in Input) *Mic {
	m := NewMic(in)
	if in == nil {
		m.in, m.absent = newQuiet(), true
	}
	return m
}

func register(dev Registrar, suffix, name string, mix *Mix, mic *Mic) (string, error) {
	if err := dev.Register("dsp"+suffix, NewDSP(mix, mic), DSPMode); err != nil {
		return "", err
	}
	return "dsp" + suffix, dev.Register("mixer"+suffix, NewMixer(name, mix, mic), mixerMode)
}

func (d *Desk) plugIn(dev Registrar, name string, out Output, in Input) (func(), error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.mix == nil {
		q := newQuiet()
		d.mix, d.mic, d.outs = NewMix(q), newMic(nil), []Output{q}
		if _, err := register(dev, "", name, d.mix, d.mic); err != nil {
			d.mix = nil
			return nil, err
		}
	}
	if out != nil {
		d.outs = append(d.outs, out)
		d.mix.use(out)
	}
	if in != nil {
		rank := rankAlone
		if out != nil {
			rank = rankHeadset
		}
		d.ins = append(d.ins, source{in, rank})
		d.mic.use(d.wanted())
	}
	var once sync.Once
	return func() { once.Do(func() { d.unplug(out, in) }) }, nil
}

func (d *Desk) unplug(out Output, in Input) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if out != nil {
		d.outs = without(d.outs, func(o Output) bool { return o == out })
		d.mix.use(d.outs[len(d.outs)-1])
	}
	if in != nil {
		d.ins = without(d.ins, func(s source) bool { return s.in == in })
		d.mic.use(d.wanted())
	}
}

func without[T any](list []T, gone func(T) bool) []T {
	var left []T
	for _, v := range list {
		if !gone(v) {
			left = append(left, v)
		}
	}
	return left
}

// wanted is the microphone to record from, nil when there is none.
func (d *Desk) wanted() Input {
	var best source
	for _, s := range d.ins {
		if best.in == nil || s.rank >= best.rank {
			best = s
		}
	}
	return best.in
}
