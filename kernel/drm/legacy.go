package drm

// legacy.go - the requests from before atomic commits, each written as one.

import (
	"syscall"
	"unsafe"

	"burrow/kernel/fs/devfs"
)

const maxConnectors = 64

// crtc is the output whose CRTC has number id.
func (c *Client) crtc(id uint32) (*out, error) {
	for _, n := range c.d.kms.outs {
		if n.crtc == id {
			return n, nil
		}
	}
	return nil, syscall.ENOENT
}

// older are a legacy request's options.
var older = options{modeset: true, legacy: true}

func (c *Client) setCrtc(q *ModeCrtc, u devfs.Caller) error {
	n, err := c.crtc(q.Crtc_id)
	if err != nil {
		return err
	}
	conns, err := inSlice[uint32](u, q.Set_connectors_ptr, q.Count_connectors, maxConnectors)
	if err != nil {
		return err
	}
	return c.d.kms.transact(c, u, older, func(tx *change) error {
		s, oc := &tx.next[n.index], &tx.outs[n.index]
		oc.touched, oc.picture = true, true
		if q.Mode_valid == 0 {
			if len(conns) > 0 {
				return syscall.EINVAL
			}
			s.active, s.mode, s.linked, s.primary = false, nil, false, planeState{}
			return nil
		}
		fb := tx.k.fbs[q.Fb_id]
		if q.Fb_id == ^uint32(0) {
			fb = s.primary.fb
		}
		switch {
		case fb == nil:
			return syscall.ENOENT
		case len(conns) == 0:
			return syscall.EINVAL
		}
		for _, id := range conns {
			if tx.k.object(id, ModeObjectConnector) == nil {
				return syscall.ENOENT
			}
			if id != n.connector {
				return syscall.EINVAL
			}
		}
		m := q.Mode
		b := tx.k.newBlob(append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(&m)), unsafe.Sizeof(m))...), c)
		delete(tx.k.blobs, b.id) // the screen alone keeps it
		if sameMode(b, s.mode) {
			b = s.mode
		}
		s.active, s.mode, s.linked = true, b, true
		w, h := uint32(m.Hdisplay), uint32(m.Vdisplay)
		s.primary = planeState{fb: fb, on: true, w: w, h: h, src: [4]uint32{q.X << 16, q.Y << 16, w << 16, h << 16}}
		return nil
	})
}

func (c *Client) pageFlip(q *ModePageFlip, u devfs.Caller) error {
	if q.Flags&^ModePageFlipEvent != 0 || q.Reserved != 0 { // no flips in mid-picture here, nor at a chosen one
		return syscall.EINVAL
	}
	n, err := c.crtc(q.Crtc_id)
	if err != nil {
		return err
	}
	o := options{nonblock: true, legacy: true, event: q.Flags != 0, user: q.User_data}
	return c.d.kms.transact(c, u, o, func(tx *change) error {
		s, oc := &tx.next[n.index], &tx.outs[n.index]
		old, fb := s.primary.fb, tx.k.fbs[q.Fb_id]
		switch {
		case old == nil || !s.active:
			return syscall.EBUSY // as Linux: nothing to flip from
		case fb == nil:
			return syscall.ENOENT
		case fb.Format != old.Format:
			return syscall.EINVAL
		}
		oc.touched, oc.picture = true, true
		s.primary.fb = fb
		return nil
	})
}

func (c *Client) cursorCall(q *ModeCursor, u devfs.Caller) error {
	return c.cursor2(&ModeCursor2{Flags: q.Flags, Crtc_id: q.Id, X: q.X, Y: q.Y, Width: q.Width, Height: q.Height, Handle: q.Handle}, u)
}

func (c *Client) cursor2(q *ModeCursor2, u devfs.Caller) error {
	if q.Flags == 0 || q.Flags&^ModeCursorFlags != 0 {
		return syscall.EINVAL
	}
	n, err := c.crtc(q.Crtc_id)
	if err != nil {
		return err
	}
	if n.cursor == 0 {
		return syscall.ENXIO
	}
	var fb *Framebuffer
	if q.Flags&ModeCursorBo != 0 && q.Handle != 0 {
		r := ModeFbCmd2{Width: q.Width, Height: q.Height, Pixel_format: FormatArgb8888}
		r.Handles[0], r.Pitches[0] = q.Handle, q.Width*4
		if fb, err = c.newFB(&r); err != nil {
			return err
		}
		defer fb.put()
	}
	return c.d.kms.transact(c, u, older, func(tx *change) error {
		p, oc := &tx.next[n.index].cursor, &tx.outs[n.index]
		oc.touched = true
		if q.Flags&ModeCursorMove != 0 {
			p.x, p.y = q.X, q.Y
		}
		if q.Flags&ModeCursorBo != 0 {
			oc.cursorFresh = true
			*p = planeState{x: p.x, y: p.y}
			if fb != nil {
				p.fb, p.on, p.w, p.h, p.hotX, p.hotY = fb, true, q.Width, q.Height, q.Hot_x, q.Hot_y
				p.src = [4]uint32{0, 0, q.Width << 16, q.Height << 16}
			}
		}
		return nil
	})
}

func (c *Client) setPlane(q *ModeSetPlane, u devfs.Caller) error {
	return c.d.kms.transact(c, u, older, func(tx *change) error {
		obj := tx.k.object(q.Plane_id, ModeObjectPlane)
		if obj == nil {
			return syscall.ENOENT
		}
		n := obj.out
		i := n.plane(q.Plane_id)
		p, oc := tx.next[n.index].plane(i), &tx.outs[n.index]
		oc.touched, oc.picture, oc.cursorFresh = true, i == 0, i == 1
		if q.Fb_id == 0 {
			*p = planeState{x: p.x, y: p.y}
			return nil
		}
		fb := tx.k.fbs[q.Fb_id]
		if fb == nil || q.Crtc_id != n.crtc {
			return syscall.ENOENT
		}
		*p = planeState{fb: fb, on: true, x: q.Crtc_x, y: q.Crtc_y, w: q.Crtc_w, h: q.Crtc_h,
			src: [4]uint32{q.Src_x, q.Src_y, q.Src_w, q.Src_h}, hotX: p.hotX, hotY: p.hotY}
		return nil
	})
}
