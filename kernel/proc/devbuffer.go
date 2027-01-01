package proc

// devbuffer.go - a device whose buffers a program maps (W60-S07, a
// camera's, kernel/v4l2): shared memory of the programs' own kind
// (shm.go), which the driver writes to. It lives as long as either side
// uses it, so a buffer the device let go of stays valid, and private,
// while it is mapped; device memory proper (Mappable) does neither. And a
// request that waits: a device's ioctl that says EAGAIN is asked again
// when the device changes, until a signal comes.
// Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S07).

import "syscall"

// DeviceBuffer is one buffer; the device made it with NewDeviceBuffer.
type DeviceBuffer struct{ o *shmObj }

// NewDeviceBuffer is n zero bytes (v4l2.NewMemory).
func (s *System) NewDeviceBuffer(n int64) *DeviceBuffer {
	b := &DeviceBuffer{newShmObj(s.nu, "", n)}
	b.o.ref()
	return b
}

// WriteAt fills it from the driver.
func (b *DeviceBuffer) WriteAt(p []byte, off int64) (int, error) { return b.o.rw(p, off, true) }

// ReadAt is what the programs wrote.
func (b *DeviceBuffer) ReadAt(p []byte, off int64) (int, error) { return b.o.rw(p, off, false) }

// Frames is every page's physical address, each allocated now, for a device
// that reads and writes the buffer itself (W61-S03).
func (b *DeviceBuffer) Frames() ([]uint64, error) {
	b.o.mu.Lock()
	size := b.o.size
	b.o.mu.Unlock()
	out := make([]uint64, pageUpInt(size)/PageSize)
	for i := range out {
		pa, err := b.o.frame(int64(i))
		if err != nil {
			return nil, err
		}
		out[i] = pa
	}
	return out, nil
}

// Release is the device's: the memory goes when no program maps it.
func (b *DeviceBuffer) Release() { b.o.unref() }

// bufferMapper is a device that has buffers: the one n bytes from off are in.
type bufferMapper interface {
	MapBuffer(off, n uint64) (any, error)
}

// waitingIoctler is a device some of whose requests wait, unless the file
// is non-blocking, for as long as they answer EAGAIN.
type waitingIoctler interface {
	Poller
	IoctlWaits(req uint64) bool
}

// mmapBuffer maps n bytes of f's buffer at off, shared.
func (p *Process) mmapBuffer(f *file, d bufferMapper, off, n, flags uint64, pr Prot, none bool, addr uint64) int64 {
	switch {
	case flags&mapShared == 0:
		return -int64(syscall.EINVAL)
	case f.flags&oAccMode == oWRONLY || f.flags&oAccMode == oRDONLY && pr&ProtWrite != 0:
		return -int64(syscall.EACCES)
	}
	m, err := d.MapBuffer(off, n)
	if err != nil {
		return errno(err)
	}
	b, ok := m.(*DeviceBuffer)
	if !ok {
		return -int64(syscall.ENODEV)
	}
	return p.mmapObject(b.o, 0, n, flags, pr, none, f.flags&oAccMode == oRDONLY, addr)
}

// sysIoctlWaitFn is ioctl(2); one that is to wait does so here.
func sysIoctlWaitFn(t *Thread, a [6]uint64) (int64, bool) {
	if r, is := t.callerIoctl(a); is { // W61-S03
		return ok(r)
	}
	var changed <-chan struct{} // since before it was last asked
	for {
		r, exited := sysIoctlFn(t.p, a)
		if r != -int64(syscall.EAGAIN) {
			return r, exited
		}
		f := t.p.fds.get(a[0])
		if f == nil || f.flags&oNonblock != 0 {
			return r, exited
		}
		w, is := device(f).(waitingIoctler)
		if !is || !w.IoctlWaits(uint64(uint32(a[1]))) {
			return r, exited
		}
		if changed == nil {
			_, changed = w.Poll()
			continue
		}
		select {
		case <-changed:
			changed = nil
		case <-t.cancel():
			return ok(-int64(syscall.EINTR))
		}
	}
}

func init() { ttable[16] = sysIoctlWaitFn }
