package proc

// devcaller.go - a device's requests that need more of their caller than
// its memory (W61-S03; devfs.Caller): graphics devices hand out descriptors
// for buffers and fences, take them back from others, wait, and ask who
// calls. Files made this way have no path and live as long as a descriptor
// names them. Docs: ADR-0023.

import (
	"io"
	"io/fs"
	"syscall"

	"burrow/kernel/fs/devfs"
	"burrow/kernel/landlock"
)

// callerIoctler is such a device.
type callerIoctler interface {
	IoctlFor(req, arg uint64, c devfs.Caller) (int64, error)
}

// callerIoctl answers an ioctl of one; false: a[0] is something else.
func (t *Thread) callerIoctl(a [6]uint64) (int64, bool) {
	f := t.p.fds.get(a[0])
	if f == nil {
		return 0, false
	}
	d, is := device(f).(callerIoctler)
	if !is {
		return 0, false
	}
	req := uint64(uint32(a[1]))
	if f.llNo&landlock.IoctlDev != 0 && !llIoctlFree[req] {
		return -int64(syscall.EACCES), true
	}
	if r, handled := t.p.fileIoctl(a[0], f, req, a[2]); handled {
		return r, true
	}
	f.ref() // another thread may close it while this waits
	defer f.unref()
	r, err := d.IoctlFor(req, a[2], &deviceCaller{t, f})
	if err != nil {
		return errno(err), true
	}
	return r, true
}

// deviceCaller is devfs.Caller for one call of t on f.
type deviceCaller struct {
	t *Thread
	f *file
}

func (c *deviceCaller) In(va uint64, b []byte) error  { return c.t.p.mem.CopyIn(va, b) }
func (c *deviceCaller) Out(va uint64, b []byte) error { return c.t.p.mem.CopyOut(va, b) }

func (c *deviceCaller) Install(d devfs.Device, name string, cloexec, readOnly bool) (int32, error) {
	f := newFile(&deviceFD{d, name}, nil)
	if readOnly {
		f.flags = oRDONLY
	}
	n, err := c.t.p.fds.add(f, 0, cloexec)
	if err != nil {
		f.unref()
		return -1, err
	}
	return int32(n), nil
}

func (c *deviceCaller) File(fd int32) (any, func()) {
	if fd < 0 {
		return nil, nil
	}
	f := c.t.p.fds.get(uint64(fd))
	if f == nil {
		return nil, nil
	}
	f.ref()
	return device(f), func() { f.unref() }
}

func (c *deviceCaller) Wait(ready <-chan struct{}) error {
	select {
	case <-ready:
		return nil
	case <-c.t.cancel():
		return syscall.EINTR
	}
}

func (c *deviceCaller) Nonblocking() bool { return c.f.flags&oNonblock != 0 }
func (c *deviceCaller) Capable(cap int) bool {
	cr := c.t.p.Cred()
	return cr.capable(cap)
}
func (c *deviceCaller) IDs() (int, uint32) { return c.t.p.PID, c.t.p.Cred().UID[idReal] }

// deviceFD is a file with no path that is a device of a driver's making.
type deviceFD struct {
	d    devfs.Device
	name string
}

func (f *deviceFD) Device() devfs.Device        { return f.d }
func (f *deviceFD) Read(b []byte) (int, error)  { return f.d.Read(b) }
func (f *deviceFD) Write(b []byte) (int, error) { return f.d.Write(b) }

func (f *deviceFD) Close() error {
	if c, ok := f.d.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

func (f *deviceFD) Stat() (fs.FileInfo, error) {
	i := deviceFDInfo{anonInfo(f.name), 0}
	if s, ok := f.d.(io.Seeker); ok {
		i.size, _ = s.Seek(0, io.SeekEnd) // a buffer's; these have no position to lose
	}
	return i, nil
}

// target is its name in /proc/<pid>/fd, as Linux writes it.
func (f *deviceFD) target() string {
	if f.name == "dmabuf" {
		return "/dmabuf:"
	}
	return "anon_inode:" + f.name
}

type deviceFDInfo struct {
	anonInfo
	size int64
}

func (i deviceFDInfo) Size() int64 { return i.size }

// IsEventfd tells a driver that a descriptor is one it may write to
// (drm's SYNCOBJ_EVENTFD).
func (e *eventfd) IsEventfd() {}
