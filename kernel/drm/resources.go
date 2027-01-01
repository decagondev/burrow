package drm

// resources.go - what screens there are, as programs ask: lists of numbers
// (written when the program's array is big enough; the count always), then
// each thing by its number.

import (
	"syscall"

	"burrow/kernel/fs/devfs"
)

func kmsCalls() map[uint8]Call {
	return map[uint8]Call{
		nr(ioModeGetresources):      On(0, (*Client).getResources),
		nr(ioModeGetcrtc):           On(0, (*Client).getCrtc),
		nr(ioModeSetcrtc):           On(NeedMaster, (*Client).setCrtc),
		nr(ioModeCursor):            On(NeedMaster, (*Client).cursorCall),
		nr(ioModeCursor2):           On(NeedMaster, (*Client).cursor2),
		nr(ioModeGetgamma):          On(0, (*Client).gamma),
		nr(ioModeSetgamma):          On(NeedMaster, (*Client).setGamma),
		nr(ioModeGetencoder):        On(0, (*Client).getEncoder),
		nr(ioModeGetconnector):      On(0, (*Client).getConnector),
		nr(ioModeGetproperty):       On(0, (*Client).getProp),
		nr(ioModeSetproperty):       On(NeedMaster, (*Client).setProp),
		nr(ioModeGetpropblob):       On(0, (*Client).getBlob),
		nr(ioModeCreatepropblob):    On(0, (*Client).createBlob),
		nr(ioModeDestroypropblob):   On(0, (*Client).destroyBlob),
		nr(ioModeGetfb):             On(0, (*Client).getFB),
		nr(ioModeGetfb2):            On(0, (*Client).getFB2),
		nr(ioModeAddfb):             On(0, (*Client).addFB),
		nr(ioModeAddfb2):            On(0, (*Client).addFB2),
		nr(ioModeRmfb):              On(0, (*Client).rmFB),
		nr(ioModeClosefb):           On(0, (*Client).closeFB),
		nr(ioModePageFlip):          On(NeedMaster, (*Client).pageFlip),
		nr(ioModeDirtyfb):           On(NeedMaster, (*Client).dirtyFB),
		nr(ioModeCreateDumb):        On(0, (*Client).createDumb),
		nr(ioModeMapDumb):           On(0, (*Client).mapDumb),
		nr(ioModeDestroyDumb):       On(0, (*Client).destroyDumb),
		nr(ioModeGetplaneresources): On(0, (*Client).getPlanes),
		nr(ioModeGetplane):          On(0, (*Client).getPlane),
		nr(ioModeSetplane):          On(NeedMaster, (*Client).setPlane),
		nr(ioModeObjGetproperties):  On(0, (*Client).objGetProps),
		nr(ioModeObjSetproperty):    On(NeedMaster, (*Client).objSetProp),
		nr(ioModeAtomic):            On(NeedMaster, (*Client).atomicCommit),
		nr(ioWaitVblank):            On(0, (*Client).waitVblank),
		nr(ioCrtcGetSequence):       On(0, (*Client).getSequence),
		nr(ioCrtcQueueSequence):     On(0, (*Client).queueSequence),
	}
}

// list writes v to the program's array of *n at va if it fits, and its
// length to *n.
func list[T any](u devfs.Caller, va uint64, n *uint32, v []T) error {
	room := *n
	*n = uint32(len(v))
	if int(room) < len(v) || va == 0 {
		return nil
	}
	return outSlice(u, va, v)
}

func (c *Client) getResources(q *ModeCardRes, u devfs.Caller) error {
	var fbs, crtcs, conns, encs []uint32
	k := &c.d.kms
	k.mu.Lock()
	for id, fb := range k.fbs {
		if fb.owner == c {
			fbs = append(fbs, id)
		}
	}
	k.mu.Unlock()
	for _, n := range k.outs {
		crtcs, conns, encs = append(crtcs, n.crtc), append(conns, n.connector), append(encs, n.encoder)
	}
	q.Min_width, q.Min_height, q.Max_width, q.Max_height = 1, 1, maxDimension, maxDimension
	for _, l := range []struct {
		va uint64
		n  *uint32
		v  []uint32
	}{{q.Fb_id_ptr, &q.Count_fbs, fbs}, {q.Crtc_id_ptr, &q.Count_crtcs, crtcs},
		{q.Connector_id_ptr, &q.Count_connectors, conns}, {q.Encoder_id_ptr, &q.Count_encoders, encs}} {
		if err := list(u, l.va, l.n, l.v); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) getCrtc(q *ModeCrtc, _ devfs.Caller) error {
	n, err := c.crtc(q.Crtc_id)
	if err != nil {
		return err
	}
	k := &c.d.kms
	k.mu.Lock()
	defer k.mu.Unlock()
	s := &k.cur[n.index]
	*q = ModeCrtc{Crtc_id: n.crtc, Fb_id: s.primary.fb.number(), X: s.primary.src[0] >> 16, Y: s.primary.src[1] >> 16}
	if s.mode != nil {
		q.Mode_valid, q.Mode = 1, *modeOf(s.mode)
	}
	return nil
}

func (c *Client) getEncoder(q *ModeGetEncoder, _ devfs.Caller) error {
	k := &c.d.kms
	k.mu.Lock()
	defer k.mu.Unlock()
	obj := k.object(q.Encoder_id, ModeObjectEncoder)
	if obj == nil {
		return syscall.ENOENT
	}
	n := obj.out
	*q = ModeGetEncoder{Encoder_id: n.encoder, Encoder_type: n.encKind, Possible_crtcs: 1 << n.index}
	if k.cur[n.index].linked {
		q.Crtc_id = n.crtc
	}
	return nil
}

func (c *Client) getConnector(q *ModeGetConnector, u devfs.Caller) (err error) {
	const connected, disconnected, subpixelUnknown = 1, 2, 1
	k := &c.d.kms
	k.mu.Lock()
	defer k.mu.Unlock()
	obj := k.object(q.Connector_id, ModeObjectConnector)
	if obj == nil {
		return syscall.ENOENT
	}
	n := obj.out
	if q.Count_modes == 0 { // asks for a fresh look
		if m := n.o.Monitor(); m.Connected != n.mon.Connected || len(m.Modes) != len(n.mon.Modes) || len(m.Modes) > 0 && m.Modes[0] != n.mon.Modes[0] {
			k.readMonitor(n)
		}
	}
	q.Connector_type, q.Connector_type_id, q.Subpixel, q.Pad = n.typ, n.typeID, subpixelUnknown, 0
	q.Mm_width, q.Mm_height, q.Connection, q.Encoder_id = n.mon.Mm[0], n.mon.Mm[1], disconnected, 0
	if n.mon.Connected {
		q.Connection = connected
	}
	if k.cur[n.index].linked {
		q.Encoder_id = n.encoder
	}
	if err := list(u, q.Encoders_ptr, &q.Count_encoders, []uint32{n.encoder}); err != nil {
		return err
	}
	if err := list(u, q.Modes_ptr, &q.Count_modes, n.mon.Modes); err != nil {
		return err
	}
	q.Count_props, err = c.propsOf(obj, q.Props_ptr, q.Prop_values_ptr, q.Count_props, u)
	return err
}

// planes are the numbers c is told of: without the universal planes' cap
// only overlays, of which there are none; and a virtual machine's cursor is
// kept from one that knows nothing of its hot spot.
func (c *Client) planes() []uint32 {
	c.d.mu.Lock()
	all, cursor := c.universal, !c.d.info.Hotspot || !c.atomic || c.hotspot
	c.d.mu.Unlock()
	if !all {
		return nil
	}
	var ids []uint32
	for _, n := range c.d.kms.outs {
		ids = append(ids, n.primary)
		if n.cursor != 0 && cursor {
			ids = append(ids, n.cursor)
		}
	}
	return ids
}

func (c *Client) getPlanes(q *ModeGetPlaneRes, u devfs.Caller) error {
	return list(u, q.Plane_id_ptr, &q.Count_planes, c.planes())
}

func (c *Client) getPlane(q *ModeGetPlane, u devfs.Caller) error {
	k := &c.d.kms
	k.mu.Lock()
	obj := k.object(q.Plane_id, ModeObjectPlane)
	if obj == nil {
		k.mu.Unlock()
		return syscall.ENOENT
	}
	n := obj.out
	i := n.plane(q.Plane_id)
	p := *k.cur[n.index].plane(i)
	q.Crtc_id, q.Fb_id, q.Possible_crtcs, q.Gamma_size = 0, p.fb.number(), 1<<n.index, 0
	k.mu.Unlock()
	if p.on {
		q.Crtc_id = n.crtc
	}
	return list(u, q.Format_type_ptr, &q.Count_format_types, n.formats[i])
}

// gamma: no driver here has a table to set.
func (c *Client) gamma(q *ModeCrtcLut, _ devfs.Caller) error {
	if _, err := c.crtc(q.Crtc_id); err != nil {
		return err
	}
	return syscall.EINVAL // its size is 0, and nobody asks for that
}

// setGamma: ENOSYS is how Linux says there is no table; programs go on.
func (c *Client) setGamma(q *ModeCrtcLut, _ devfs.Caller) error {
	if _, err := c.crtc(q.Crtc_id); err != nil {
		return err
	}
	return syscall.ENOSYS
}
