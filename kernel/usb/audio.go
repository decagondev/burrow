// audio.go makes a USB headset, speaker or microphone the card behind
// /dev/dsp (W60-S06): it reads the audio function (audiodesc.go), picks how
// to use it (audiochoose.go), sets its switches (audioctl.go) and plugs
// what plays (audioplay.go) and records (audiorec.go) into the sound desk,
// until the device is pulled out. Docs: ADR-0022,
// docs/04-plan/waves/WAVE-60-chat-and-calls.md (S06), docs/man/man4/dsp.4.
package usb

import (
	"fmt"
	"strings"

	"burrow/kernel/driver"
	"burrow/kernel/sound"
)

// goneOf is closed when d is pulled out; nil (never) if it cannot say.
func goneOf(d Device) <-chan struct{} {
	if g, ok := d.(Detacher); ok {
		return g.Gone()
	}
	return nil
}

// Gone is the device's (Detacher), which the embedded IsoDevice hides.
func (a *audioDevice) Gone() <-chan struct{} { return goneOf(a.IsoDevice) }

// groupOf is how many of ep's packets are 5 ms.
func (a *audioDevice) groupOf(ep Endpoint) int { return max(1, int(groupTime/a.IsoInterval(ep))) }

// openAudio is the function's playing and recording sides; either is nil if
// there is none, or it is of no use.
func openAudio(d IsoDevice, cfg Config, ctl Interface, warn func(string, ...any)) (*player, *recorder, error) {
	a := &audioDevice{d, parseAudio(cfg, ctl)}
	var p *player
	var r *recorder
	var why []string
	for _, out := range []bool{true, false} {
		s := a.f.choose(out)
		if s == nil {
			continue
		}
		rate, err := a.setClock(s)
		if err != nil || rate < 4000 {
			why = append(why, fmt.Sprintf("interface %d: %d Hz: %v", s.ifc, rate, err))
			continue
		}
		a.openWay(s)
		if out {
			p = newPlayer(a, s, rate, warn)
		} else {
			r = &recorder{dev: a, set: s, rate: rate}
		}
	}
	if p == nil && r == nil {
		return nil, nil, fmt.Errorf("nothing it can play or record with %s", strings.Join(why, "; "))
	}
	return p, r, nil
}

// startAudio plugs the function into the desk and takes it out when the
// device goes.
func startAudio(env *driver.Env, d Device, cfg Config, ctl Interface) (string, error) {
	iso, ok := d.(IsoDevice)
	if !ok || env.Dev == nil {
		return "", fmt.Errorf("the controller has no isochronous transfers")
	}
	p, r, err := openAudio(iso, cfg, ctl, env.Log.Warnf)
	if err != nil {
		return "", err
	}
	var out sound.Output // nil, not nil pointers
	var in sound.Input
	what := ""
	if p != nil {
		out = p
		what += fmt.Sprintf(", plays %s", p.set.describe(p.rate))
	}
	if r != nil {
		in = r
		what += fmt.Sprintf(", records %s", r.set.describe(r.rate))
	}
	unplug, err := sound.PlugIn(env.Dev, "USB", out, in)
	if err != nil {
		return "", err
	}
	var over chan struct{} // never, if it only records
	if p != nil {
		over = p.over
	}
	go func() {
		select {
		case <-goneOf(d):
		case <-over:
		}
		unplug()
		env.Log.Infof("/dev/dsp: the USB sound device is gone")
	}()
	return what, nil
}

func (s *audioSetting) describe(rate int) string {
	clock := ""
	if s.feedback != nil {
		clock = ", its own clock"
	}
	return fmt.Sprintf("%d Hz, %d channels, %d bits%s", rate, s.channels, 8*s.bytes, clock)
}
