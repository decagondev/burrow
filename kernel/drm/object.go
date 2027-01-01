package drm

// object.go - buffers (Linux's GEM objects) and the handles clients name
// them by. A buffer lives while a handle, a framebuffer, a shared
// descriptor or a job of the device uses it; its memory lives on while a
// program maps it. Two programs share one only by descriptor (prime.go) or
// by a global name, which takes an authenticated client.

import (
	"sync"
	"syscall"

	"burrow/kernel/fs/devfs"
)

const (
	firstOffset  = 0x1_0000_0000 // mmap offsets start here, as Linux's do: never a real place in a file
	maxDumbBytes = 1 << 30
)

// Object is one buffer.
type Object struct {
	Dev   *Device
	Bytes int64 // whole pages
	Mem   Memory
	Priv  any // the driver's own
	Resv  Resv

	refs   int    // Dev.mu
	name   uint32 // GEM_FLINK's, 0 for none
	offset uint64 // mmap's, 0 until asked for
	pitch  uint32 // of a dumb buffer

	prepare sync.Mutex // one Driver.Prepare at a time
}

// NewObject makes a buffer with one reference, the caller's.
func (d *Device) NewObject(bytes int64) (*Object, error) {
	if bytes <= 0 || bytes > maxDumbBytes {
		return nil, syscall.EINVAL
	}
	bytes = (bytes + pageBytes - 1) &^ (pageBytes - 1)
	mem, err := NewMemory(bytes)
	if err != nil {
		return nil, syscall.ENOMEM
	}
	return &Object{Dev: d, Bytes: bytes, Mem: mem, refs: 1}, nil
}

// NewObjectOf makes a buffer of memory that is there already; it is the
// buffer's from then on. One reference, the caller's.
func (d *Device) NewObjectOf(m Memory, bytes int64) (*Object, error) {
	if bytes <= 0 || bytes > maxDumbBytes || bytes%pageBytes != 0 {
		return nil, syscall.EINVAL
	}
	return &Object{Dev: d, Bytes: bytes, Mem: m, refs: 1}, nil
}

// Ref keeps o for the caller until Unref.
func (o *Object) Ref() *Object {
	o.Dev.mu.Lock()
	o.refs++
	o.Dev.mu.Unlock()
	return o
}

// Unref gives one reference back.
func (o *Object) Unref() {
	o.Dev.mu.Lock()
	last := o.unrefLocked()
	o.Dev.mu.Unlock()
	if last {
		o.free()
	}
}

// unrefLocked says whether that was the last: the caller then calls free,
// without the lock.
func (o *Object) unrefLocked() bool {
	o.refs--
	if o.refs > 0 {
		return false
	}
	delete(o.Dev.names, o.name)
	if o.offset != 0 {
		delete(o.Dev.offsets, o.offset/pageBytes)
	}
	return true
}

func (o *Object) free() {
	o.Dev.drv.Forget(o)
	o.Mem.Release()
}

// DumbPitch is a dumb buffer's bytes a row; 0 for any other.
func (o *Object) DumbPitch() int { return int(o.pitch) }

// Prepare has the driver take o in, once per caller's need.
func (o *Object) Prepare(fb *ModeFbCmd2) error {
	o.prepare.Lock()
	defer o.prepare.Unlock()
	return o.Dev.drv.Prepare(o, fb)
}

// Handle gives c a handle for o: the one it has, or a new one. It takes its
// own reference.
func (c *Client) Handle(o *Object) (uint32, error) {
	h, made, err := c.handle(o)
	if made && c.Session != nil {
		if err = c.Session.Opened(o); err != nil {
			c.closeHandle(h)
		}
	}
	return h, err
}

func (c *Client) handle(o *Object) (h uint32, made bool, err error) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	if c.closed {
		return 0, false, syscall.EBADF
	}
	if h, ok := c.byObject[o]; ok {
		return h, false, nil
	}
	if o.refs == 0 {
		return 0, false, syscall.ENOENT
	}
	for {
		c.next++
		if _, used := c.handles[c.next]; !used && c.next != 0 {
			break
		}
	}
	o.refs++
	c.handles[c.next], c.byObject[o] = o, c.next
	return c.next, true, nil
}

// Object is handle h's buffer with a reference for the caller, or nil.
func (c *Client) Object(h uint32) *Object {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	o := c.handles[h]
	if o != nil {
		o.refs++
	}
	return o
}

func (c *Client) closeHandle(h uint32) error {
	c.d.mu.Lock()
	o := c.handles[h]
	if o == nil {
		c.d.mu.Unlock()
		return syscall.EINVAL
	}
	delete(c.handles, h)
	delete(c.byObject, o)
	c.d.mu.Unlock()
	if c.Session != nil {
		c.Session.Closed(o)
	}
	c.d.mu.Lock()
	last := o.unrefLocked()
	c.d.mu.Unlock()
	if last {
		o.free()
	}
	return nil
}

func (c *Client) gemClose(q *GemClose, _ devfs.Caller) error { return c.closeHandle(q.Handle) }

func (c *Client) gemFlink(q *GemFlink, _ devfs.Caller) error {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	o := c.handles[q.Handle]
	if o == nil {
		return syscall.ENOENT
	}
	if o.name == 0 {
		d.name++
		o.name = d.name
		d.names[o.name] = o
	}
	q.Name = o.name
	return nil
}

func (c *Client) gemOpen(q *GemOpen, _ devfs.Caller) error {
	c.d.mu.Lock()
	o := c.d.names[q.Name]
	c.d.mu.Unlock()
	if o == nil {
		return syscall.ENOENT
	}
	h, err := c.Handle(o)
	q.Handle, q.Size = h, uint64(o.Bytes)
	return err
}

// MapOffset is what o is called in mmap's offset.
func (o *Object) MapOffset() uint64 {
	d := o.Dev
	d.mu.Lock()
	defer d.mu.Unlock()
	if o.offset == 0 {
		o.offset = d.offset
		d.offset += uint64(o.Bytes)
		d.offsets[o.offset/pageBytes] = o
	}
	return o.offset
}

// MapBuffer is the memory at off, for mmap (proc's bufferMapper): of a
// buffer this client has a handle for, as Linux's drm_vma_node_is_allowed.
func (c *Client) MapBuffer(off, n uint64) (any, error) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	o := c.d.offsets[off/pageBytes]
	switch {
	case o == nil || off%pageBytes != 0 || n > uint64(o.Bytes):
		return nil, syscall.EINVAL
	case c.byObject[o] == 0:
		return nil, syscall.EACCES
	}
	return o.Mem, nil
}

func (c *Client) createDumb(q *ModeCreateDumb, _ devfs.Caller) error {
	if q.Width == 0 || q.Height == 0 || q.Bpp == 0 || q.Bpp > 128 || q.Flags != 0 {
		return syscall.EINVAL
	}
	pitch := (uint64(q.Width)*uint64((q.Bpp+7)/8) + 63) &^ 63
	bytes := pitch * uint64(q.Height)
	if pitch > 1<<20 || bytes > maxDumbBytes {
		return syscall.EINVAL
	}
	o, err := c.d.NewObject(int64(bytes))
	if err != nil {
		return err
	}
	defer o.Unref() // the handle keeps it
	o.pitch = uint32(pitch)
	if q.Handle, err = c.Handle(o); err != nil {
		return err
	}
	q.Pitch, q.Size = uint32(pitch), uint64(o.Bytes)
	return nil
}

func (c *Client) mapDumb(q *ModeMapDumb, _ devfs.Caller) error {
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	q.Offset = o.MapOffset()
	return nil
}

func (c *Client) destroyDumb(q *ModeDestroyDumb, _ devfs.Caller) error {
	return c.closeHandle(q.Handle)
}
