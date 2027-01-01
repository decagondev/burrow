// monitor.go - a monitor with speakers (W61-S09). The graphics driver says
// that there is one and lets its codec have power; the driver of the sound
// cards then finds that codec and gives it its place here: /dev/dsp1, or
// /dev/dsp itself while the PC's own sockets are all empty. Many monitors
// say they have sound and only have a socket nobody uses, so it never takes
// the sound away from a speaker. Docs: docs/man/man4/dsp.4.
package sound

import (
	"slices"
	"sync"
)

// Monitor is a monitor that takes sound.
type Monitor struct {
	Name        string
	Port        int  // the chip's: 1 is B
	DisplayPort bool // not HDMI
	// Wake keeps its codec answering while it is looked for; may be nil.
	Wake func(on bool)
}

var monitor struct {
	sync.Mutex
	m *Monitor
}

// SetMonitor is the graphics driver's word, before the cards start.
func SetMonitor(m *Monitor) { monitor.Lock(); monitor.m = m; monitor.Unlock() }

// TheMonitor is the one there is, or nil.
func TheMonitor() *Monitor { monitor.Lock(); defer monitor.Unlock(); return monitor.m }

// Spare is a built-in card that can stand in for the first one.
type Spare struct {
	mu  sync.Mutex
	out Output // nil: it is the first card itself
	own *Mix   // its own device's
	in  bool   // it stands in
}

// InstallSpare adds out as the next built-in card; it is the first when the
// PC has no other.
func InstallSpare(dev Registrar, name string, out Output) (*Spare, string, error) {
	return desk.spare(dev, name, out)
}

func (d *Desk) spare(dev Registrar, name string, out Output) (*Spare, string, error) {
	d.mu.Lock()
	first := d.mix == nil
	d.mu.Unlock()
	if first {
		file, err := d.install(dev, name, out, nil)
		return &Spare{}, file, err
	}
	s := &Spare{out: out, own: NewMix(out)}
	file, err := register(dev, "1", name, s.own, newMic(nil))
	return s, file, err
}

// StandIn has it play what is meant for the first card, or stop that. Its
// own device is silent meanwhile.
func (s *Spare) StandIn(on bool) { s.standIn(&desk, on) }

func (s *Spare) standIn(d *Desk, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.out == nil || on == s.in {
		return
	}
	s.in = on
	if on {
		s.own.use(newQuiet())
		d.mu.Lock()
		d.outs = slices.Insert(d.outs, 1, s.out) // before what is plugged in, which plays on
		d.mix.use(d.outs[len(d.outs)-1])
		d.mu.Unlock()
		return
	}
	d.unplug(s.out, nil)
	s.own.use(s.out)
}
