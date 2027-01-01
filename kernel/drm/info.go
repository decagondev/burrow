package drm

// info.go - who the device is, what it can do and what a client may see.

import (
	"syscall"

	"burrow/kernel/fs/devfs"
)

const preferredDepth = 24

// outString gives a program as much of s as its buffer of *n holds, and its
// whole length.
func outString(u devfs.Caller, va uint64, n *uint64, s string) error {
	k := min(*n, uint64(len(s)))
	*n = uint64(len(s))
	if k == 0 || va == 0 {
		return nil
	}
	return u.Out(va, []byte(s[:k]))
}

func (c *Client) version(v *Version, u devfs.Caller) error {
	i := c.d.info
	v.Version_major, v.Version_minor, v.Version_patchlevel = i.Version[0], i.Version[1], i.Version[2]
	if err := outString(u, v.Name, &v.Name_len, i.Name); err != nil {
		return err
	}
	if err := outString(u, v.Date, &v.Date_len, i.Date); err != nil {
		return err
	}
	return outString(u, v.Desc, &v.Desc_len, i.Desc)
}

func (c *Client) unique(q *Unique, u devfs.Caller) error {
	return outString(u, q.Unique, &q.Len, c.d.info.Unique)
}

func (c *Client) setVersion(v *SetVersionArg, _ devfs.Caller) error {
	want := *v
	v.Di_major, v.Di_minor, v.Dd_major, v.Dd_minor = 1, 4, c.d.info.Version[0], c.d.info.Version[1]
	if want.Di_major != -1 && (want.Di_major != 1 || want.Di_minor < 0 || want.Di_minor > 4) ||
		want.Dd_major != -1 && (want.Dd_major != v.Dd_major || want.Dd_minor < 0 || want.Dd_minor > v.Dd_minor) {
		return syscall.EINVAL
	}
	return nil
}

func (c *Client) getClient(q *ClientInfo, u devfs.Caller) error {
	if q.Idx != 0 { // only oneself, as Linux since 4.x
		return syscall.EINVAL
	}
	pid, uid := u.IDs()
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	*q = ClientInfo{Pid: uint64(pid), Uid: uint64(uid)}
	if c.auth {
		q.Auth = 1
	}
	return nil
}

func (c *Client) getCap(q *GetCap, _ devfs.Caller) error {
	i, screens := c.d.info, len(c.d.kms.outs) > 0
	yes := func(b bool) uint64 {
		if b {
			return 1
		}
		return 0
	}
	q.Value = 0
	switch q.Capability { // these a device without screens has too
	case CapPrime:
		q.Value = PrimeCapImport | PrimeCapExport
		return nil
	case CapTimestampMonotonic, CapSyncobj, CapSyncobjTimeline:
		q.Value = 1
		return nil
	}
	if !screens {
		return syscall.EOPNOTSUPP
	}
	switch q.Capability {
	case CapDumbBuffer, CapVblankHighCrtc, CapCrtcInVblankEvent:
		q.Value = 1
	case CapDumbPreferredDepth:
		q.Value = preferredDepth
	case CapDumbPreferShadow:
		q.Value = yes(i.PreferShadow)
	case CapCursorWidth:
		q.Value = uint64(max(i.Cursor[0], defaultCursor))
	case CapCursorHeight:
		q.Value = uint64(max(i.Cursor[1], defaultCursor))
	case CapAddfb2Modifiers:
		q.Value = yes(i.Modifiers)
	case CapAsyncPageFlip, CapPageFlipTarget, CapAtomicAsyncPageFlip:
	default:
		return syscall.EINVAL
	}
	return nil
}

func (c *Client) setClientCap(q *SetClientCap, _ devfs.Caller) error {
	if len(c.d.kms.outs) == 0 {
		return syscall.EOPNOTSUPP
	}
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	if q.Value > 1 && !(q.Capability == ClientCapAtomic && q.Value == 2) {
		return syscall.EINVAL
	}
	on := q.Value != 0
	switch q.Capability {
	case ClientCapUniversalPlanes:
		c.universal = on
	case ClientCapAtomic:
		c.atomic, c.universal = on, on
	case ClientCapCursorPlaneHotspot:
		if !c.d.info.Hotspot {
			return syscall.EOPNOTSUPP
		}
		if !c.atomic {
			return syscall.EINVAL
		}
		c.hotspot = on
	case ClientCapStereo3d, ClientCapAspectRatio: // no such modes to hide
	case ClientCapWritebackConnectors:
		if !c.atomic {
			return syscall.EINVAL
		}
	default:
		return syscall.EINVAL
	}
	return nil
}
