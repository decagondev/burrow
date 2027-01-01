package i915

// gem.go - a program's buffers: what the driver keeps of each, and the
// requests about one. All of them are the processor's ordinary memory,
// which chip and processor see through one last-level cache, so nothing is
// ever flushed between the two.

import (
	"syscall"
	"time"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const (
	tilingNone, tilingX, tilingY  = 0, 1, 2
	cachingCached, cachingDisplay = 1, 2
	domainCPU, domainGTT          = 0x1, 0x40
	domainWC                      = 0x80
	adviceNotNeeded               = 1
	mapWC, mapWB, mapUC           = 1, 2, 3
)

// bo is a buffer as the driver knows it (drm.Object.Priv).
type bo struct {
	frames []uint64 // once it has any
	places []*place // where it is, in every set of addresses; g.placeMu
	placed bool     // it ever was anywhere

	// What a program said of it, kept for whoever asks next; o's device's
	// programs may ask at once: g.placeMu.
	tiling, stride, caching uint32
	readOnly                bool // the chip never writes it
}

// boOf is o's, made when first asked for. g.placeMu is held.
func boOf(o *drm.Object) *bo {
	b, ok := o.Priv.(*bo)
	if !ok {
		b = &bo{caching: cachingCached}
		o.Priv = b
	}
	return b
}

// pages gives the buffer its memory. g.placeMu is held.
func (b *bo) pages(o *drm.Object) error {
	if b.frames != nil {
		return nil
	}
	f, err := o.Mem.Frames()
	if err != nil {
		return syscall.ENOMEM
	}
	b.frames = f
	return nil
}

func (s *session) create(c *drm.Client, q *gemCreate, _ devfs.Caller) error {
	if q.Size == 0 || q.Size > 1<<62 {
		return syscall.EINVAL
	}
	o, err := c.Device().NewObject(int64(q.Size))
	if err != nil {
		return err
	}
	defer o.Unref() // the handle keeps it
	q.Size = uint64(o.Bytes)
	q.Handle, err = c.Handle(o)
	return err
}

// of calls f with handle h's buffer, g.placeMu held.
func of(c *drm.Client, h uint32, f func(o *drm.Object, b *bo) error) error {
	o := c.Object(h)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	g := c.Session.(*session).g
	g.placeMu.Lock()
	defer g.placeMu.Unlock()
	return f(o, boOf(o))
}

// mapOffset is for the processor's own cached view; the others Linux has
// for memory that chip and processor do not share a cache over.
func mapOffset(c *drm.Client, q *gemMapOffset, _ devfs.Caller) error {
	if q.Extensions != 0 {
		return syscall.EINVAL
	}
	switch q.Flags {
	case mapWB, mapWC, mapUC:
	default:
		return syscall.ENODEV // through the aperture, or as a card's own memory
	}
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	q.Offset = o.MapOffset()
	return nil
}

func setDomain(c *drm.Client, q *gemSetDomain, u devfs.Caller) error {
	const known = domainCPU | domainGTT | domainWC
	if (q.Read|q.Write)&^known != 0 || q.Write != 0 && q.Read != q.Write {
		return syscall.EINVAL
	}
	if q.Read == 0 {
		return nil
	}
	if err := of(c, q.Handle, func(o *drm.Object, b *bo) error { return b.pages(o) }); err != nil {
		return err
	}
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	return drm.WaitAll(o.Resv.Fences(q.Write != 0), u)
}

// The chip's tiling is known to whoever draws: this only passes it on to
// the next program that gets the buffer. On this generation addresses are
// never swizzled.
func setTiling(c *drm.Client, q *gemTiling, _ devfs.Caller) error {
	if q.Mode > tilingY || q.Mode != tilingNone && (q.Stride == 0 || q.Stride%128 != 0 || q.Stride > 128*2048) {
		return syscall.EINVAL
	}
	return of(c, q.Handle, func(_ *drm.Object, b *bo) error {
		if q.Mode == tilingNone {
			q.Stride = 0
		}
		b.tiling, b.stride, q.Swizzle = q.Mode, q.Stride, 0
		return nil
	})
}

func getTiling(c *drm.Client, q *gemGetTiling, _ devfs.Caller) error {
	return of(c, q.Handle, func(_ *drm.Object, b *bo) error {
		q.Mode, q.Swizzle, q.PhysSwizzle = b.tiling, 0, 0
		return nil
	})
}

func setCaching(c *drm.Client, q *gemCaching, _ devfs.Caller) error {
	if q.Caching > cachingDisplay {
		return syscall.EINVAL
	}
	return of(c, q.Handle, func(_ *drm.Object, b *bo) error { b.caching = q.Caching; return nil })
}

func getCaching(c *drm.Client, q *gemCaching, _ devfs.Caller) error {
	return of(c, q.Handle, func(_ *drm.Object, b *bo) error { q.Caching = b.caching; return nil })
}

// madvise: nothing is ever taken from a program, so all is always retained.
func madvise(c *drm.Client, q *gemMadvise, _ devfs.Caller) error {
	if q.Advice > adviceNotNeeded {
		return syscall.EINVAL
	}
	return of(c, q.Handle, func(*drm.Object, *bo) error { q.Retained = 1; return nil })
}

// busy says which engines read the buffer (a bit each, from 16) and which
// writes it (its number and one).
func busy(c *drm.Client, q *gemBusy, _ devfs.Caller) error {
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	const reads, writes = 1 << 16, 1 // the render engine's number is 0
	q.Busy = 0
	if !drm.Over(o.Resv.Fences(true)) {
		q.Busy |= reads
	}
	if !drm.Over(o.Resv.Fences(false)) {
		q.Busy |= writes
	}
	return nil
}

func waitFor(c *drm.Client, q *gemWait, u devfs.Caller) error {
	if q.Flags != 0 {
		return syscall.EINVAL
	}
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	fences := o.Resv.Fences(true)
	if q.Timeout < 0 {
		return drm.WaitAll(fences, u)
	}
	start := time.Now()
	err := drm.WaitFor(fences, time.Duration(q.Timeout), u)
	q.Timeout = max(q.Timeout-int64(time.Since(start)), 0)
	return err
}

func (s *session) aperture(_ *drm.Client, q *gemAperture, _ devfs.Caller) error {
	q.Size = s.g.table.size()
	q.Available = q.Size
	return nil
}
