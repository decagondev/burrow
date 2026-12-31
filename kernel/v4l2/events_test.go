package v4l2

// events_test.go - W60-S07: the events of a control (events.go), and a
// buffer queued with a request, which a camera has not.

import (
	"syscall"
	"testing"
)

func TestControlEvents(t *testing.T) {
	d := New(&fakeCamera{value: 4})
	p, other := open(t, d), open(t, d)
	p.refused(syscall.EINVAL, subscribe, eventCtrl, Gamma)
	p.refused(syscall.EINVAL, subscribe, 5)
	p.must(subscribe, eventCtrl, UserClass, eventInitial)
	p.refused(syscall.EAGAIN, dqEvent)
	p.must(subscribe, eventCtrl, Brightness, eventInitial)
	p.must(subscribe, eventCtrl, Contrast)
	if ev, _ := p.h.Poll(); ev != pollPri|pollErr {
		t.Errorf("poll %#x", ev)
	}
	b := p.must(dqEvent)
	same(t, "at once", words(b, 0, 8, 12, 16, 28, 32, 72, 76, 96), eventCtrl, changedValue|changedFlags, ctrlInteger, 4,
		0xFFFFFFF6, 10, 0, 0, Brightness)

	p.must(setCtrl, Contrast, 10) // its own change is no news
	p.refused(syscall.EAGAIN, dqEvent)
	_, changed := p.h.Poll()
	other.must(setCtrl, Contrast, 20)
	<-changed
	other.must(setCtrl, Brightness, 1)
	other.must(setCtrl, Contrast, 30) // in the older one's place
	same(t, "brightness", words(p.must(dqEvent), 8, 16, 72, 96), changedValue, 1, 1, Brightness)
	same(t, "contrast", words(p.must(dqEvent), 8, 16, 72, 96), changedValue, 30, 0, Contrast)

	p.must(unsubscribe, eventCtrl, Contrast)
	other.must(setCtrl, Contrast, 40)
	p.must(unsubscribe, eventAll)
	other.must(setCtrl, Brightness, 2)
	p.refused(syscall.EAGAIN, dqEvent)
}

func TestNoRequests(t *testing.T) {
	p := open(t, New(&fakeCamera{}))
	p.must(reqBufs, 2, typeCapture, memoryMmap)
	b := make([]byte, qBuf>>16&0x3FFF)
	le.PutUint32(b[4:], typeCapture)
	le.PutUint32(b[12:], bufRequest)
	le.PutUint32(b[60:], memoryMmap)
	if err := p.with(qBuf, b); err != syscall.EBADR {
		t.Error(err)
	}
}
