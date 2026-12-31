// events.go - what a program waits for on a camera: poll, and the events
// of a control it subscribed to (VIDIOC_SUBSCRIBE_EVENT), which tell a
// program with sliders that another one moved something. As on Linux, one
// event a control is kept: a newer one takes its place. It never waits;
// proc does (IoctlWaits).
package v4l2

import (
	"slices"
	"syscall"
	"time"
)

// watch is one control's subscription.
type watch struct {
	id      uint32
	own     bool // the program wants to hear of its own changes too
	pending bool
	changes uint32
	value   int32
	number  uint32
	when    time.Duration
}

func (h *handle) subscribe(b []byte) error {
	id, flags := le.Uint32(b[4:]), le.Uint32(b[8:])
	c, ok := h.control(id &^ ctrlNext)
	if le.Uint32(b) != eventCtrl || !ok {
		return syscall.EINVAL
	}
	w := &watch{id: c.ID, own: flags&eventOwn != 0}
	first := flags&eventInitial != 0 && !c.class()
	if first {
		v, err := h.get(c.ID)
		if err != nil {
			return err
		}
		w.value = v
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if slices.ContainsFunc(h.watched, func(o *watch) bool { return o.id == c.ID }) {
		return nil
	}
	h.watched = append(h.watched, w)
	if first {
		h.tell(w, changedValue|changedFlags, w.value)
	}
	return nil
}

func (h *handle) unsubscribe(b []byte) error {
	kind, id := le.Uint32(b), le.Uint32(b[4:])
	if kind != eventAll && kind != eventCtrl {
		return syscall.EINVAL
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.watched = slices.DeleteFunc(h.watched, func(w *watch) bool { return kind == eventAll || w.id == id })
	return nil
}

// tell makes w's event. h.mu is held.
func (h *handle) tell(w *watch, changes uint32, v int32) {
	if !w.pending {
		w.changes = 0
	}
	w.pending, w.changes, w.value, w.number, w.when = true, w.changes|changes, v, h.events, Now()
	h.events++
	h.wake()
}

// tellAll says that by set control id to v.
func (d *Device) tellAll(by *handle, id uint32, v int32) {
	d.mu.Lock()
	all := make([]*handle, 0, len(d.handles))
	for h := range d.handles {
		all = append(all, h)
	}
	d.mu.Unlock()
	for _, h := range all {
		h.mu.Lock()
		for _, w := range h.watched {
			if w.id == id && (h != by || w.own) {
				h.tell(w, changedValue, v)
			}
		}
		h.mu.Unlock()
	}
}

// firstEvent is the oldest one not yet taken. h.mu is held.
func (h *handle) firstEvent() *watch {
	var first *watch
	for _, w := range h.watched {
		if w.pending && (first == nil || w.number < first.number) {
			first = w
		}
	}
	return first
}

// dqEvent hands out a struct v4l2_event, or EAGAIN.
func (h *handle) dqEvent(b []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.firstEvent()
	if w == nil {
		return syscall.EAGAIN
	}
	w.pending = false
	left := uint32(0)
	for _, o := range h.watched {
		if o.pending {
			left++
		}
	}
	c, _ := h.control(w.id)
	clear(b)
	for at, v := range map[int]uint32{0: eventCtrl, 8: w.changes, 12: c.kind(), 24: 0, 28: uint32(c.Min), 32: uint32(c.Max),
		36: uint32(c.Step), 40: uint32(c.Default), 72: left, 76: w.number, 96: w.id} {
		le.PutUint32(b[at:], v)
	}
	le.PutUint64(b[16:], uint64(int64(w.value)))
	le.PutUint64(b[80:], uint64(w.when/time.Second))
	le.PutUint64(b[88:], uint64(w.when%time.Second))
	return nil
}

const (
	pollIn  = 0x001
	pollPri = 0x002
	pollErr = 0x008
	pollHup = 0x010
)

// Poll (proc.Poller): a picture is there, or an event (POLLPRI); the camera is gone; or, as Linux
// says it, an error when it does not run or never got a buffer.
func (h *handle) Poll() (int16, <-chan struct{}) {
	gone := h.d.isGone()
	h.mu.Lock()
	defer h.mu.Unlock()
	pri := int16(0)
	if h.firstEvent() != nil {
		pri = pollPri
	}
	switch {
	case gone:
		return pollErr | pollHup | pri, h.changed
	case len(h.done) > 0:
		return pollIn | pri, h.changed
	case !h.on || !h.fed:
		return pollErr | pri, h.changed
	}
	return pri, h.changed
}
