package drm

// kms.go - the screens' side of a device (Linux's kernel mode setting): its
// objects by number, and the state every one is in. All of it is under one
// lock; a driver's Show runs outside it.

import (
	"sync"
)

const (
	maxDimension  = 8192
	defaultCursor = 64
)

// planeState is a plane's: what it shows, and where.
type planeState struct {
	fb         *Framebuffer
	on         bool // it has its CRTC
	x, y       int32
	w, h       uint32
	src        [4]uint32 // x, y, w, h in 1/65536 pixels
	hotX, hotY int32
}

// screen is one output's whole state; a commit changes a copy.
type screen struct {
	active  bool
	mode    *blob // a ModeInfo
	linked  bool  // the connector has the CRTC
	primary planeState
	cursor  planeState
}

func (s *screen) plane(i int) *planeState {
	if i == 1 {
		return &s.cursor
	}
	return &s.primary
}

type blob struct {
	id    uint32
	data  []byte
	owner *Client // nil: the kernel's
}

// object is anything with a number and properties.
type object struct {
	kind  uint32
	out   *out
	props []objProp
}

type kms struct {
	d    *Device
	outs []*out // never changes

	mu      sync.Mutex
	next    uint32
	objects map[uint32]*object
	props   map[uint32]*property
	blobs   map[uint32]*blob
	fbs     map[uint32]*Framebuffer
	cur     []screen
	show    []sync.Mutex // around each output's Show; taken without mu
}

func (k *kms) id() uint32 { k.next++; return k.next }

func (k *kms) init(d *Device, outs []Output) {
	k.d = d
	k.objects, k.props = map[uint32]*object{}, map[uint32]*property{}
	k.blobs, k.fbs = map[uint32]*blob{}, map[uint32]*Framebuffer{}
	k.cur, k.show = make([]screen, len(outs)), make([]sync.Mutex, len(outs))
	pt := k.newProps()
	kinds := map[uint32]uint32{}
	for i, o := range outs {
		n := &out{o: o, index: i}
		n.typ, n.encKind = o.Kind()
		kinds[n.typ]++
		n.typeID = kinds[n.typ]
		n.formats[0], n.formats[1] = o.Formats()
		n.crtc, n.primary, n.encoder, n.connector = k.id(), k.id(), k.id(), k.id()
		n.inFormats[0] = k.newBlob(formatsBlob(n.formats[0]), nil)
		k.objects[n.crtc] = &object{ModeObjectCrtc, n, pt.crtc()}
		k.objects[n.primary] = &object{ModeObjectPlane, n, pt.plane(0, d.info)}
		k.objects[n.encoder] = &object{ModeObjectEncoder, n, nil}
		k.objects[n.connector] = &object{ModeObjectConnector, n, pt.connector()}
		if len(n.formats[1]) > 0 {
			n.cursor = k.id()
			n.inFormats[1] = k.newBlob(formatsBlob(n.formats[1]), nil)
			k.objects[n.cursor] = &object{ModeObjectPlane, n, pt.plane(1, d.info)}
		}
		n.tick.start(0, ModeInfo{}, Now())
		k.outs = append(k.outs, n)
		k.readMonitor(n)
	}
}

// newBlob makes one with the lock held (or before anyone can ask).
func (k *kms) newBlob(data []byte, owner *Client) *blob {
	b := &blob{k.id(), data, owner}
	k.blobs[b.id] = b
	return b
}

// blob is number id's, also one its maker destroyed while a screen uses it.
func (k *kms) blob(id uint32) *blob {
	if b := k.blobs[id]; b != nil {
		return b
	}
	for i := range k.cur {
		if m := k.cur[i].mode; m != nil && m.id == id {
			return m
		}
	}
	return nil
}

func (k *kms) readMonitor(n *out) {
	n.mon = n.o.Monitor()
	if n.edid != nil {
		delete(k.blobs, n.edid.id)
		n.edid = nil
	}
	if len(n.mon.EDID) > 0 {
		n.edid = k.newBlob(n.mon.EDID, nil)
	}
}

// OutputsChanged has every monitor read again (a cable, or a window that
// changed its size).
func (d *Device) OutputsChanged() {
	d.kms.mu.Lock()
	defer d.kms.mu.Unlock()
	for _, n := range d.kms.outs {
		d.kms.readMonitor(n)
	}
}

// Connector is one for the hardware report and /sys.
type Connector struct {
	ID      uint32
	Name    string
	Monitor Monitor
	On      bool
}

func (d *Device) Connectors() []Connector {
	d.kms.mu.Lock()
	defer d.kms.mu.Unlock()
	var cs []Connector
	for i, n := range d.kms.outs {
		cs = append(cs, Connector{n.connector, n.name(), n.mon, d.kms.cur[i].active})
	}
	return cs
}

// giveBack makes every output the console's again: its master is gone.
// The console draws (repaint) before its framebuffer is shown, so that
// nobody sees it blank.
func (k *kms) giveBack(repaint func()) {
	old := make([]screen, len(k.outs))
	for i := range k.outs {
		k.show[i].Lock()
		k.mu.Lock()
		old[i], k.cur[i] = k.cur[i], screen{}
		k.mu.Unlock()
	}
	repaint()
	for i, n := range k.outs {
		n.o.Release()
		k.show[i].Unlock()
		old[i].primary.fb.put()
		old[i].cursor.fb.put()
	}
}

// forgetClient removes c's framebuffers and blobs.
func (k *kms) forgetClient(c *Client) {
	k.mu.Lock()
	var fbs []*Framebuffer
	for id, fb := range k.fbs {
		if fb.owner == c {
			delete(k.fbs, id)
			fbs = append(fbs, fb)
		}
	}
	for id, b := range k.blobs {
		if b.owner == c {
			delete(k.blobs, id)
		}
	}
	k.mu.Unlock()
	for _, fb := range fbs {
		k.hide(fb)
		fb.put()
	}
}
