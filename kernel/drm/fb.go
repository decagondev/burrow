package drm

// fb.go - framebuffers: a buffer with a width, a height and a pixel format,
// ready to be shown.

import (
	"slices"
	"syscall"

	"burrow/kernel/fs/devfs"
)

// Framebuffer is one; it keeps its buffer.
type Framebuffer struct {
	ID            uint32 // 0 for a cursor a program gave as a buffer
	Width, Height int
	Format        uint32
	Pitch, Offset int
	Object        *Object

	k     *kms
	owner *Client
	refs  int // k.mu: its number's, and every screen's that has it
}

// pixelBytes are the formats there are, with a pixel's size.
var pixelBytes = map[uint32]int{
	FormatXrgb8888: 4, FormatArgb8888: 4, FormatXbgr8888: 4, FormatAbgr8888: 4,
	FormatXrgb2101010: 4, FormatRgb888: 3, FormatBgr888: 3, FormatRgb565: 2, FormatXrgb1555: 2,
}

func (fb *Framebuffer) number() uint32 {
	if fb == nil {
		return 0
	}
	return fb.ID
}

// PixelBytes is the size of one of its pixels.
func (fb *Framebuffer) PixelBytes() int { return pixelBytes[fb.Format] }

func (fb *Framebuffer) put() {
	if fb == nil {
		return
	}
	fb.k.mu.Lock()
	fb.refs--
	last := fb.refs == 0
	fb.k.mu.Unlock()
	if last {
		fb.Object.Unref()
	}
}

// newFB makes one of q with one reference, without a number.
func (c *Client) newFB(q *ModeFbCmd2) (*Framebuffer, error) {
	cpp := pixelBytes[q.Pixel_format]
	k := &c.d.kms
	known := slices.ContainsFunc(k.outs, func(n *out) bool {
		return slices.Contains(n.formats[0], q.Pixel_format) || slices.Contains(n.formats[1], q.Pixel_format)
	})
	switch {
	case cpp == 0 || !known:
		return nil, syscall.EINVAL
	case q.Width == 0 || q.Height == 0 || q.Width > maxDimension || q.Height > maxDimension:
		return nil, syscall.EINVAL
	case q.Flags&^ModeFbModifiers != 0 || q.Flags != 0 && (!c.d.info.Modifiers || q.Modifier[0] != FormatModLinear):
		return nil, syscall.EINVAL
	case q.Handles[0] == 0 || uint64(q.Pitches[0]) < uint64(q.Width)*uint64(cpp):
		return nil, syscall.EINVAL
	}
	for i := 1; i < len(q.Handles); i++ { // one plane each: nothing else may be set
		if q.Handles[i] != 0 || q.Pitches[i] != 0 || q.Offsets[i] != 0 || q.Modifier[i] != 0 {
			return nil, syscall.EINVAL
		}
	}
	o := c.Object(q.Handles[0])
	if o == nil {
		return nil, syscall.ENOENT
	}
	end := uint64(q.Offsets[0]) + uint64(q.Height-1)*uint64(q.Pitches[0]) + uint64(q.Width)*uint64(cpp)
	if end > uint64(o.Bytes) {
		o.Unref()
		return nil, syscall.EINVAL
	}
	if err := o.Prepare(q); err != nil {
		o.Unref()
		return nil, err
	}
	return &Framebuffer{Width: int(q.Width), Height: int(q.Height), Format: q.Pixel_format, Pitch: int(q.Pitches[0]),
		Offset: int(q.Offsets[0]), Object: o, k: k, owner: c, refs: 1}, nil
}

func (c *Client) addFB2(q *ModeFbCmd2, _ devfs.Caller) error {
	fb, err := c.newFB(q)
	if err != nil {
		return err
	}
	k := fb.k
	k.mu.Lock()
	defer k.mu.Unlock()
	fb.ID = k.id()
	k.fbs[fb.ID] = fb
	q.Fb_id = fb.ID
	return nil
}

// addFB is the older request: bits and depth for a format.
func (c *Client) addFB(q *ModeFbCmd, u devfs.Caller) error {
	format := map[[2]uint32]uint32{{32, 24}: FormatXrgb8888, {32, 32}: FormatArgb8888, {32, 30}: FormatXrgb2101010,
		{24, 24}: FormatRgb888, {16, 16}: FormatRgb565, {16, 15}: FormatXrgb1555}[[2]uint32{q.Bpp, q.Depth}]
	r := ModeFbCmd2{Width: q.Width, Height: q.Height, Pixel_format: format}
	r.Handles[0], r.Pitches[0] = q.Handle, q.Pitch
	err := c.addFB2(&r, u)
	q.Id = r.Fb_id
	return err
}

// fb is number id's with a reference, or nil.
func (k *kms) fb(id uint32) *Framebuffer {
	k.mu.Lock()
	defer k.mu.Unlock()
	fb := k.fbs[id]
	if fb != nil {
		fb.refs++
	}
	return fb
}

func (c *Client) rmFB(q *uint32, _ devfs.Caller) error { return c.dropFB(*q, true) }

func (c *Client) closeFB(q *ModeCloseFb, _ devfs.Caller) error {
	if q.Pad != 0 {
		return syscall.EINVAL
	}
	return c.dropFB(q.Id, false)
}

// dropFB takes the number away; with hide also off the screens.
func (c *Client) dropFB(id uint32, hide bool) error {
	k := &c.d.kms
	k.mu.Lock()
	fb := k.fbs[id]
	if fb == nil || fb.owner != c {
		k.mu.Unlock()
		return syscall.ENOENT
	}
	delete(k.fbs, id)
	k.mu.Unlock()
	if hide {
		k.hide(fb)
	}
	fb.put()
	return nil
}

// getFB tells of a framebuffer; its buffer only to who may have it.
func (c *Client) getFB2(q *ModeFbCmd2, u devfs.Caller) error {
	fb := c.d.kms.fb(q.Fb_id)
	if fb == nil {
		return syscall.ENOENT
	}
	defer fb.put()
	*q = ModeFbCmd2{Fb_id: fb.ID, Width: uint32(fb.Width), Height: uint32(fb.Height), Pixel_format: fb.Format}
	q.Pitches[0], q.Offsets[0] = uint32(fb.Pitch), uint32(fb.Offset)
	if c.d.info.Modifiers {
		q.Flags = ModeFbModifiers
	}
	c.d.mu.Lock()
	master := c.d.master == c
	c.d.mu.Unlock()
	if !master && !u.Capable(capSysAdmin) {
		return nil
	}
	h, err := c.Handle(fb.Object)
	q.Handles[0] = h
	return err
}

func (c *Client) getFB(q *ModeFbCmd, u devfs.Caller) error {
	r := ModeFbCmd2{Fb_id: q.Id}
	if err := c.getFB2(&r, u); err != nil {
		return err
	}
	q.Width, q.Height, q.Pitch, q.Handle = r.Width, r.Height, r.Pitches[0], r.Handles[0]
	q.Bpp, q.Depth = uint32(8*pixelBytes[r.Pixel_format]), map[uint32]uint32{FormatArgb8888: 32, FormatAbgr8888: 32, FormatRgb565: 16,
		FormatXrgb1555: 15, FormatXrgb2101010: 30}[r.Pixel_format]
	if q.Depth == 0 {
		q.Depth = 24
	}
	return nil
}

// dirtyFB says a program drew into fb: where it is shown, it is shown again.
func (c *Client) dirtyFB(q *ModeFbDirty, u devfs.Caller) error {
	if q.Flags&^(ModeFbDirtyAnnotateCopy|ModeFbDirtyAnnotateFill) != 0 || q.Num_clips > 0 && q.Clips_ptr == 0 {
		return syscall.EINVAL
	}
	clips, err := inSlice[ClipRect](u, q.Clips_ptr, q.Num_clips, ModeFbDirtyMaxClips)
	if err != nil {
		return err
	}
	fb := c.d.kms.fb(q.Fb_id)
	if fb == nil {
		return syscall.ENOENT
	}
	defer fb.put()
	var dirty []Rect
	for _, r := range clips {
		if r.X2 > r.X1 && r.Y2 > r.Y1 {
			dirty = append(dirty, Rect{int(r.X1), int(r.Y1), int(r.X2 - r.X1), int(r.Y2 - r.Y1)})
		}
	}
	if len(clips) > 0 && dirty == nil {
		return nil
	}
	return c.d.kms.redraw(c, fb, dirty)
}
