package v4l2

import (
	"syscall"
	"testing"
)

// As v4l2-compliance's testPrio, and what a recorder's priority is for.
func TestPriority(t *testing.T) {
	d := New(&fakeCamera{})
	p, other := open(t, d), open(t, d)
	same(t, "at first", words(p.must(getPriority), 0), 2)
	p.must(setPriority, 3)
	same(t, "the other sees it", words(other.must(getPriority), 0), 3)
	other.refused(syscall.EBUSY, setPriority, 2)
	other.refused(syscall.EBUSY, setCtrl, Brightness, 1)
	other.must(getFmt, 1) // it may look
	p.refused(syscall.EINVAL, setPriority, 9)
	p.must(setPriority, 1)
	same(t, "the highest of the two", words(p.must(getPriority), 0), 2)
	p.refused(syscall.EBUSY, setFmt, 1)
	other.h.Close()
	p.must(setFmt, 1, 0, 320, 240, FourCC("YUYV"))
}

func TestQueryExtCtrl(t *testing.T) {
	p := open(t, New(&fakeCamera{}))
	const compound = 0x40000000
	var ids []uint32
	for id := uint32(0); ; {
		b, err := p.ask(queryExtCtrl, id|ctrlNext|compound)
		if err != nil {
			break
		}
		one := p.must(queryCtrl, id|ctrlNext)
		id = le.Uint32(b)
		ids = append(ids, id)
		if string(b[:40]) != string(one[:40]) || int64(le.Uint64(b[40:])) != int64(int32(le.Uint32(one[40:]))) {
			t.Errorf("%x: %x, singly %x", id, b[:80], one)
		}
		same(t, "one value of four bytes", words(b, 76, 80, 84), 4, 1, 0)
	}
	if len(ids) != 1+len(p.h.d.cam.Controls()) { // and their heading
		t.Errorf("controls %x", ids)
	}
	p.refused(syscall.EINVAL, queryExtCtrl, compound) // it has none
}
