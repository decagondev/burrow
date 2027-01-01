package proc_test

// devcaller_test.go - W61-S03: a device that hands out descriptors, takes
// them back, waits and asks who calls (kernel/proc/devcaller.go).

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/fs/devfs"
)

// fakeCard is such a device; what it hands out is a fakeShare.
type fakeCard struct {
	fakeFB
	share *fakeShare
	gone  chan struct{}
}

type fakeShare struct{ closed int }

func (*fakeShare) Read([]byte) (int, error)       { return 0, syscall.EINVAL }
func (*fakeShare) Write([]byte) (int, error)      { return 0, syscall.EINVAL }
func (*fakeShare) Seek(int64, int) (int64, error) { return 8192, nil }
func (s *fakeShare) Close() error                 { s.closed++; return nil }

func (*fakeCard) PhysRange() {} // not proc.Mappable: hides fakeFB's
func (*fakeCard) Ioctl()     {}

func (d *fakeCard) IoctlFor(req, arg uint64, c devfs.Caller) (int64, error) {
	switch req {
	case 1: // a descriptor
		fd, err := c.Install(d.share, "dmabuf", true, false)
		return int64(fd), err
	case 2: // whose is it
		v, release := c.File(int32(arg))
		if v == nil {
			return 0, syscall.EBADF
		}
		defer release()
		if v != any(d.share) {
			return 0, syscall.EINVAL
		}
		return 1, nil
	case 3:
		return 0, c.Wait(d.gone)
	case 4:
		_, uid := c.IDs()
		if c.Nonblocking() {
			uid += 100
		}
		return int64(uid), nil
	}
	return 0, syscall.ENOTTY
}

func TestDeviceThatHandsOutDescriptors(t *testing.T) {
	d := &fakeCard{share: &fakeShare{}, gone: make(chan struct{})}
	r := devRig(t, d)
	p := r.spawn()
	card := uint64(r.call(p, 2, r.str(p, scratch, "/dev/fb0"), 2|0x800))
	ask := func(req, arg uint64) int64 { return r.call(p, 16, card, req, arg) }

	fd := ask(1, 0)
	if fd < 3 {
		t.Fatalf("no descriptor: %d", fd)
	}
	if v := r.call(p, 72, uint64(fd), 1, 0); v != 1 { // F_GETFD
		t.Errorf("FD_CLOEXEC is %d", v)
	}
	if v := r.call(p, 8, uint64(fd), 0, 2); v != 8192 { // lseek to its end
		t.Errorf("its size is %d", v)
	}
	if v := ask(2, uint64(fd)); v != 1 {
		t.Errorf("given back: %d", v)
	}
	if v := ask(2, card); v != -int64(syscall.EINVAL) {
		t.Errorf("another device's: %d", v)
	}
	if v := ask(2, 99); v != -int64(syscall.EBADF) {
		t.Errorf("nobody's: %d", v)
	}
	if v := ask(4, 0); v != 100 {
		t.Errorf("root, not blocking: %d", v)
	}
	if v := ask(9, 0); v != -int64(syscall.ENOTTY) {
		t.Errorf("an unknown request: %d", v)
	}
	dup := r.call(p, 32, uint64(fd))
	r.call(p, 3, uint64(fd))
	if d.share.closed != 0 {
		t.Error("closed while another descriptor has it")
	}
	r.call(p, 3, uint64(dup))
	if d.share.closed != 1 {
		t.Errorf("closed %d times", d.share.closed)
	}
	time.AfterFunc(5*time.Millisecond, func() { close(d.gone) })
	if v := ask(3, 0); v != 0 {
		t.Errorf("waited: %d", v)
	}
}
