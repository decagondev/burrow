//go:build burrow

package main

// drmcards.go - /dev/dri (W61-S03): a card for each graphics device a driver
// found, and one for the firmware's framebuffer when none of them has it.
// The text console stands aside while a program shows its own picture on
// the console's card, and is back when that program is gone. A card that
// shows a copy of the console's pixels (a virtio-vga once a program has had
// it) is told when they change. Docs: ADR-0023.

import (
	"slices"
	"sync/atomic"
	"time"

	"burrow/kernel/drivers/bga"
	"burrow/kernel/drivers/fwdrm"
	"burrow/kernel/drivers/virtiogpu"
	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
	"burrow/kernel/klog"
)

const refreshEvery = time.Second / 30

// cards are the machine's, card0 first.
var cards []*drm.Device

// makeCards makes them; so is the screen console, nil without one.
func makeCards(dev *devfs.FS, so *screenOut, log *klog.Logger) {
	found, hasConsole := drm.Found(), false
	for _, d := range found {
		hasConsole = hasConsole || d.Info().Console
	}
	if fb := bga.Screen(); fb != nil && !hasConsole {
		found = append(found, fwdrm.New(fb))
	}
	slices.SortStableFunc(found, func(a, b drm.Driver) int { // card0 has a screen: Xorg takes it
		return min(len(b.Outputs()), 1) - min(len(a.Outputs()), 1)
	})
	for i, drv := range found {
		info := drv.Info()
		var hold func(bool)
		if so != nil && info.Console {
			hold = so.holdCard
		}
		d := drm.New(drv, i, hold)
		d.Log = func(s string) { log.Warnf("%s: %s", d.CardName(), s) }
		if err := d.Register(dev); err != nil {
			log.Errorf("%s: %v", d.CardName(), err)
			continue
		}
		cards = append(cards, d)
		if len(d.Connectors()) == 0 {
			log.Infof("%s: %s, no screens", d.CardName(), info.Name)
		}
		if g, ok := drv.(*virtiogpu.GPU); ok {
			g.SetChanged(d.OutputsChanged)
			if so != nil && info.Console {
				so.copied(g.Refresh)
			}
		}
		for _, c := range d.Connectors() {
			mode := "nothing plugged in"
			if len(c.Monitor.Modes) > 0 {
				m := c.Monitor.Modes[0]
				mode = m.String()
			}
			log.Infof("%s: %s, %s %s", d.CardName(), info.Name, c.Name, mode)
		}
	}
}

func (s *screenOut) holdCard(held bool) { s.set(func() { s.card = held }) }

// copied has refresh called soon after the console's pixels change: at most
// every 33 ms, and as often while a program draws in /dev/fb0.
func (s *screenOut) copied(refresh func()) {
	var due atomic.Bool
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drew = func() {
		if !due.CompareAndSwap(false, true) {
			return
		}
		time.AfterFunc(refreshEvery, func() {
			due.Store(false)
			refresh()
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.fb {
				s.tellCard()
			}
		})
	}
}

// tellCard says the console's pixels changed. s.mu is held.
func (s *screenOut) tellCard() {
	if s.drew != nil {
		s.drew()
	}
}
