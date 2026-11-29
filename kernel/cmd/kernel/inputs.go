package main

// inputs.go - input devices that come and go (W40-S03): USB gamepads
// (driver.Env.Pad) and the devices programs make through /dev/uinput. Each
// gets the lowest free /dev/input/eventN from 3 up (0-2 are the keyboard,
// the mouse and the tablet) and, if it is a joystick, the lowest free
// /dev/input/jsN; making and removing them raises IN_CREATE and IN_DELETE
// on /dev/input for inotify readers (SDL finds pads that way without
// udev). Never blocks a driver beyond devfs's lock.
// Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S03).

import (
	"fmt"
	"sync"
	"time"

	"burrow/kernel/driver"
	"burrow/kernel/evdev"
	"burrow/kernel/fs/devfs"
	"burrow/kernel/klog"
)

const firstRuntimeEvent = 3

type inputNames struct{ event, js string }

// inputs is the registry of run-time input devices (evdev.Registry).
type inputs struct {
	dev    *devfs.FS
	clock  func() time.Duration
	log    *klog.Logger
	mu     sync.Mutex
	events map[int]bool
	jss    map[int]bool
	byPad  map[*evdev.Pad]inputNames
	notify func(name string, added bool) // set once the process system is up
}

func newInputs(dev *devfs.FS, clock func() time.Duration) *inputs {
	return &inputs{dev: dev, clock: clock, events: map[int]bool{}, jss: map[int]bool{}, byPad: map[*evdev.Pad]inputNames{}}
}

// setNotify starts raising inotify events (proc.System.DeviceNode).
func (in *inputs) setNotify(f func(name string, added bool)) {
	in.mu.Lock()
	in.notify = f
	in.mu.Unlock()
}

func lowestFree(used map[int]bool, from int) int {
	n := from
	for used[n] {
		n++
	}
	used[n] = true
	return n
}

// Add registers p's device files and says the sysfs-style name uinput's
// UI_GET_SYSNAME gives ("input3" for event3).
func (in *inputs) Add(p *evdev.Pad) string {
	in.mu.Lock()
	defer in.mu.Unlock()
	n := lowestFree(in.events, firstRuntimeEvent)
	names := inputNames{event: fmt.Sprintf("input/event%d", n)}
	in.dev.Register(names.event, p, 0o660)
	if j := p.Joydev(); j != nil {
		names.js = fmt.Sprintf("input/js%d", lowestFree(in.jss, 0))
		in.dev.Register(names.js, j, 0o660)
	}
	in.byPad[p] = names
	for _, name := range []string{names.event, names.js} {
		if name != "" && in.notify != nil {
			in.notify(name, true)
		}
	}
	if in.log != nil {
		also := ""
		if names.js != "" {
			also = " and /dev/" + names.js
		}
		in.log.Infof("%q is /dev/%s%s", p.Name(), names.event, also)
	}
	return fmt.Sprintf("input%d", n)
}

// Remove takes p's device files away.
func (in *inputs) Remove(p *evdev.Pad) {
	in.mu.Lock()
	defer in.mu.Unlock()
	names, ok := in.byPad[p]
	if !ok {
		return
	}
	delete(in.byPad, p)
	var n int
	fmt.Sscanf(names.event, "input/event%d", &n)
	delete(in.events, n)
	in.dev.Unregister(names.event)
	if names.js != "" {
		fmt.Sscanf(names.js, "input/js%d", &n)
		delete(in.jss, n)
		in.dev.Unregister(names.js)
	}
	for _, name := range []string{names.event, names.js} {
		if name != "" && in.notify != nil {
			in.notify(name, false)
		}
	}
}

// pad is driver.Env.Pad: a driver's device, its events and its removal.
func (in *inputs) pad(info driver.PadInfo) (feed func(typ, code uint16, value int32), gone func()) {
	p := evdev.NewPad(in.clock, info)
	in.Add(p)
	return p.Feed, func() { in.Remove(p); p.Remove() }
}
