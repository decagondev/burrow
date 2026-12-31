package proc_test

// devbuffer_test.go - W60-S07: a device's buffers in a program's memory,
// and an ioctl that waits (kernel/proc/devbuffer.go).

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

// fakeCamera has one buffer and a request that waits until it is ready.
type fakeCamera struct {
	fakeFB
	buf *proc.DeviceBuffer
	ask chan struct{} // told of each time it is asked
}

func (*fakeCamera) PhysRange() {} // not proc.Mappable: hides fakeFB's

func (d *fakeCamera) MapBuffer(off, n uint64) (any, error) {
	if off != 0x4000 || n > 2*proc.PageSize {
		return nil, syscall.EINVAL
	}
	return d.buf, nil
}

func (d *fakeCamera) IoctlWaits(req uint64) bool { return req == 0x5611 }

func (d *fakeCamera) Ioctl(req, _ uint64, _, _ func(uint64, []byte) error) (int64, error) {
	d.ask <- struct{}{}
	if d.ready {
		return 9, nil
	}
	return 0, syscall.EAGAIN
}

func (d *fakeCamera) Poll() (int16, <-chan struct{}) {
	if d.ready {
		return 0x1, d.changed
	}
	return 0, d.changed
}

func TestMapADevicesBuffer(t *testing.T) {
	d := &fakeCamera{}
	r := devRig(t, d)
	free := r.nu.FramesInUse()
	d.buf = r.sys.NewDeviceBuffer(2 * proc.PageSize)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/dev/fb0"), 2))
	if e := r.call(p, 9, 0, proc.PageSize, 3, 0x02, fd, 0x4000); e != -int64(syscall.EINVAL) {
		t.Errorf("mapped privately: %d", e)
	}
	if e := r.call(p, 9, 0, proc.PageSize, 3, 0x01, fd, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("mapped where no buffer is: %d", e)
	}
	d.buf.WriteAt([]byte("before"), 0)
	va := uint64(r.call(p, 9, 0, 2*proc.PageSize, 3, 0x01, fd, 0x4000))
	seen := func(at uint64, want string) {
		t.Helper()
		b := make([]byte, len(want))
		if err := p.Mem().CopyIn(at, b); err != nil || string(b) != want {
			t.Errorf("at %#x: %q, %v, want %q", at-va, b, err, want)
		}
	}
	seen(va, "before")
	d.buf.WriteAt([]byte("across"), proc.PageSize-3)
	seen(va+proc.PageSize-3, "across")
	d.buf.WriteAt([]byte{0, 0}, 0) // zeros over what was there
	seen(va, "\x00\x00fore")

	d.buf.Release() // the device is done with it; the program still maps it
	seen(va+proc.PageSize-3, "across")
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 231})
	wait(t, p)
	if n := r.nu.FramesInUse(); n > free {
		t.Errorf("%d frames kept", n-free)
	}
}

func TestIoctlThatWaits(t *testing.T) {
	d := &fakeCamera{ask: make(chan struct{}, 9)}
	d.changed = make(chan struct{})
	r := devRig(t, d)
	p := r.spawn()
	fd := uint64(r.call(p, 2, r.str(p, scratch, "/dev/fb0"), 2|0x800)) // O_NONBLOCK
	if e := r.call(p, 16, fd, 0x5611, 0); e != -int64(syscall.EAGAIN) {
		t.Errorf("non-blocking: %d", e)
	}
	<-d.ask
	fd = uint64(r.call(p, 2, r.str(p, scratch, "/dev/fb0"), 2))
	if e := r.call(p, 16, fd, 0x5612, 0); e != -int64(syscall.EAGAIN) {
		t.Errorf("one that never waits: %d", e)
	}
	<-d.ask
	go func() {
		<-d.ask
		time.Sleep(5 * time.Millisecond)
		d.ready = true
		close(d.changed)
	}()
	if v := r.call(p, 16, fd, 0x5611, 0); v != 9 {
		t.Errorf("waited for %d", v)
	}
}
