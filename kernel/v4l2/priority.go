package v4l2

// priority.go - who may change a camera while several programs have it open
// (VIDIOC_S_PRIORITY): a program that records may ask that the others only
// look. The highest anybody has asked for is the camera's; a request that
// changes something from a program below it is EBUSY, as on Linux.

import "syscall"

const (
	priorityDefault = 2 // V4L2_PRIORITY_INTERACTIVE
	priorityHighest = 3 // V4L2_PRIORITY_RECORD
)

// changes are the requests that need the camera's priority.
var changes = map[uint64]bool{
	setFmt: true, setParm: true, setInput: true, setCtrl: true, setExtCtrls: true, setPriority: true,
	reqBufs: true, streamOn: true, streamOff: true,
}

// highestLocked is the camera's priority (d.mu held).
func (d *Device) highestLocked() uint32 {
	top := uint32(0)
	for h := range d.handles {
		top = max(top, h.priority)
	}
	return top
}

func (h *handle) mayChange() bool {
	h.d.mu.Lock()
	defer h.d.mu.Unlock()
	return h.priority >= h.d.highestLocked()
}

func (h *handle) getPriority(b []byte) error {
	h.d.mu.Lock()
	defer h.d.mu.Unlock()
	le.PutUint32(b, h.d.highestLocked())
	return nil
}

func (h *handle) setPriority(b []byte) error {
	p := le.Uint32(b)
	if p < 1 || p > priorityHighest {
		return syscall.EINVAL
	}
	h.d.mu.Lock()
	defer h.d.mu.Unlock()
	h.priority = p
	return nil
}
