package drm

import (
	"encoding/binary"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// event reads the next event of c, waiting for it.
func event(t *testing.T, c *Client) (typ uint32, user uint64, seq uint32) {
	t.Helper()
	stop := make(chan struct{})
	timer := time.AfterFunc(5*time.Second, func() { close(stop) })
	defer timer.Stop()
	b := make([]byte, 1024)
	n, err := c.ReadCancel(b, stop)
	if err != nil || n != 32 {
		t.Fatalf("an event of %d bytes: %v", n, err)
	}
	le := binary.LittleEndian
	return le.Uint32(b), le.Uint64(b[8:]), le.Uint32(b[24:])
}

func TestResources(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(false)
	r := must(p, c, ioModeGetresources, ModeCardRes{})
	if r.Count_crtcs != 1 || r.Count_connectors != 1 || r.Count_encoders != 1 {
		t.Fatalf("%+v", r)
	}
	r.Connector_id_ptr = p.alloc(4)
	r = must(p, c, ioModeGetresources, r)
	id := read[uint32](p, r.Connector_id_ptr, 1)[0]
	q := must(p, c, ioModeGetconnector, ModeGetConnector{Connector_id: id})
	if q.Connection != 1 || q.Count_modes != 2 || q.Count_encoders != 1 {
		t.Fatalf("%+v", q)
	}
	q.Modes_ptr, q.Count_props, q.Count_encoders = p.alloc(2*68), 0, 0
	q = must(p, c, ioModeGetconnector, q)
	if m := read[ModeInfo](p, q.Modes_ptr, 2); text(m[0].Name[:]) != "640x480" || m[0].Type&ModeTypePreferred == 0 {
		t.Errorf("the first mode is %+v", m[0])
	}
	if n := must(p, c, ioModeGetplaneresources, ModeGetPlaneRes{}).Count_planes; n != 0 {
		t.Errorf("%d overlays", n)
	}
	refused(p, c, ioModeSetgamma, ModeCrtcLut{Crtc_id: d.kms.outs[0].crtc, Gamma_size: 256}, syscall.ENOSYS)
	must(p, c, ioSetClientCap, SetClientCap{Capability: ClientCapUniversalPlanes, Value: 1})
	if n := must(p, c, ioModeGetplaneresources, ModeGetPlaneRes{}).Count_planes; n != 2 {
		t.Errorf("%d planes, want the primary and the cursor", n)
	}
}

// A program lights the screen, flips, and is gone: the console comes back.
func TestShowFlipAndGone(t *testing.T) {
	d, drv, p, held := newCard(t)
	c := d.open(false)
	one, _ := p.picture(c, 640, 480)
	two, _ := p.picture(c, 640, 480)
	crtc := d.kms.outs[0].crtc
	refused(p, c, ioModePageFlip, ModePageFlip{Crtc_id: crtc, Fb_id: one}, syscall.EBUSY) // nothing to flip from
	p.light(c, one)
	if f := drv.last(); !f.On || f.FB.ID != one || f.Src != (Rect{0, 0, 640, 480}) {
		t.Fatalf("shown: %+v", f)
	}
	if !slices.Equal(*held, []bool{true}) {
		t.Errorf("the console was told %v", *held)
	}
	must(p, c, ioModePageFlip, ModePageFlip{Crtc_id: crtc, Fb_id: two, Flags: ModePageFlipEvent, User_data: 42})
	refused(p, c, ioModePageFlip, ModePageFlip{Crtc_id: crtc, Fb_id: one}, syscall.EBUSY) // one each picture
	typ, user, first := event(t, c)
	if typ != TypeFlipComplete || user != 42 || drv.last().FB.ID != two {
		t.Errorf("event %d for %d, shown %d", typ, user, drv.last().FB.ID)
	}
	must(p, c, ioModePageFlip, ModePageFlip{Crtc_id: crtc, Fb_id: one, Flags: ModePageFlipEvent})
	if _, _, seq := event(t, c); seq <= first {
		t.Errorf("picture %d after %d", seq, first)
	}
	c.Close()
	if drv.early {
		t.Error("the console was shown before it had drawn")
	}
	if drv.released != 1 || !slices.Equal(*held, []bool{true, false}) || drv.forgot != 2 {
		t.Errorf("released %d, console told %v, %d buffers freed", drv.released, *held, drv.forgot)
	}
}

func TestDirtyAndCursor(t *testing.T) {
	d, drv, p, _ := newCard(t)
	c := d.open(false)
	fb, _ := p.picture(c, 640, 480)
	other, _ := p.picture(c, 640, 480)
	p.light(c, fb)
	n := drv.count()
	must(p, c, ioModeDirtyfb, ModeFbDirty{Fb_id: other}) // not shown: nothing to do
	if drv.count() != n {
		t.Error("a hidden picture was shown")
	}
	must(p, c, ioModeDirtyfb, ModeFbDirty{Fb_id: fb, Num_clips: 1, Clips_ptr: array(p, ClipRect{10, 20, 30, 50})})
	if f := drv.last(); !f.Fresh || !slices.Equal(f.Dirty, []Rect{{10, 20, 20, 30}}) {
		t.Errorf("shown: %+v", f)
	}
	crtc := d.kms.outs[0].crtc
	h := must(p, c, ioModeCreateDumb, ModeCreateDumb{Width: 64, Height: 64, Bpp: 32}).Handle
	must(p, c, ioModeCursor2, ModeCursor2{Flags: ModeCursorBo | ModeCursorMove, Crtc_id: crtc, X: 5, Y: -3, Width: 64, Height: 64, Handle: h, Hot_x: 2})
	if f := drv.last(); f.Cursor == nil || !f.CursorFresh || f.Fresh || f.CursorX != 5 || f.CursorY != -3 || f.HotX != 2 {
		t.Errorf("the cursor: %+v", f)
	}
	must(p, c, ioModeCursor, ModeCursor{Flags: ModeCursorMove, Id: crtc, X: 9, Y: 9})
	if f := drv.last(); f.Cursor == nil || f.CursorFresh || f.CursorX != 9 {
		t.Errorf("moved: %+v", f)
	}
	must(p, c, ioModeCursor, ModeCursor{Flags: ModeCursorBo, Id: crtc})
	if drv.last().Cursor != nil {
		t.Error("the cursor stays")
	}
}

// named is the number of obj's property name.
func named(t *testing.T, d *Device, obj uint32, name string) uint32 {
	t.Helper()
	for _, p := range d.kms.objects[obj].props {
		if p.name == name {
			return p.id
		}
	}
	t.Fatalf("no property %s", name)
	return 0
}

// setting is one property of an atomic commit.
type setting struct {
	obj   uint32
	name  string
	value uint64
}

func commit(t *testing.T, p *program, c *Client, flags uint32, user uint64, set ...setting) error {
	t.Helper()
	var objs, counts, props []uint32
	var values []uint64
	for _, s := range set {
		objs, counts = append(objs, s.obj), append(counts, 1)
		props, values = append(props, named(t, c.d, s.obj, s.name)), append(values, s.value)
	}
	q := ModeAtomic{Flags: flags, Count_objs: uint32(len(objs)), Objs_ptr: array(p, objs...), Count_props_ptr: array(p, counts...),
		Props_ptr: array(p, props...), Prop_values_ptr: array(p, values...), User_data: user}
	return ask(p, c, ioModeAtomic, &q)
}

func TestAtomic(t *testing.T) {
	d, drv, p, _ := newCard(t)
	c := d.open(false)
	n := d.kms.outs[0]
	fb, _ := p.picture(c, 640, 480)
	if err := commit(t, p, c, 0, 0, setting{n.crtc, "ACTIVE", 1}); err != syscall.EINVAL {
		t.Errorf("before the client said it knows: %v", err)
	}
	must(p, c, ioSetClientCap, SetClientCap{Capability: ClientCapAtomic, Value: 1})
	m := NewMode(640, 480, 60, true)
	mode := must(p, c, ioModeCreatepropblob, ModeCreateBlob{Data: array(p, m), Length: uint32(unsafe.Sizeof(m))}).Id
	all := []setting{{n.connector, "CRTC_ID", uint64(n.crtc)}, {n.crtc, "MODE_ID", uint64(mode)}, {n.crtc, "ACTIVE", 1},
		{n.primary, "FB_ID", uint64(fb)}, {n.primary, "CRTC_ID", uint64(n.crtc)}, {n.primary, "CRTC_W", 640}, {n.primary, "CRTC_H", 480},
		{n.primary, "SRC_W", 640 << 16}, {n.primary, "SRC_H", 480 << 16}}
	if err := commit(t, p, c, 0, 0, all...); err != syscall.EINVAL {
		t.Errorf("a mode set without leave: %v", err)
	}
	if err := commit(t, p, c, ModeAtomicTestOnly|ModeAtomicAllowModeset, 0, all...); err != nil || drv.count() != 0 {
		t.Errorf("only tried: %v, shown %d times", err, drv.count())
	}
	if err := commit(t, p, c, ModeAtomicAllowModeset, 0, all[:3]...); err != nil || !drv.last().On || drv.last().FB != nil {
		t.Errorf("a timing with no picture: %v, %+v", err, drv.last())
	}
	must(p, c, ioModeDestroypropblob, ModeDestroyBlob{Id: mode})
	if err := commit(t, p, c, 0, 0, append(all[3:8:8], setting{n.primary, "SRC_H", 479 << 16})...); err != syscall.ERANGE {
		t.Errorf("a stretched picture: %v", err)
	}

	// The picture waits for its fence; the program is told by event and fence.
	work := NewFence("fake", "work", 1, 1)
	in, _ := p.Install(NewSyncFile("in", work), "", false, false)
	out := p.alloc(4)
	set := append(all[3:], setting{n.primary, "IN_FENCE_FD", uint64(in)}, setting{n.crtc, "OUT_FENCE_PTR", out})
	if err := commit(t, p, c, ModeAtomicNonblock|ModePageFlipEvent, 7, set...); err != nil {
		t.Fatal(err)
	}
	if err := commit(t, p, c, ModeAtomicNonblock, 0, all[3:]...); err != syscall.EBUSY {
		t.Errorf("a second change at once: %v", err)
	}
	seen := p.fds[read[int32](p, out, 1)[0]].(*SyncFile).fences[0]
	time.Sleep(30 * time.Millisecond)
	if drv.last().FB != nil || seen.IsDone() {
		t.Error("shown before its work was done")
	}
	work.Signal(nil)
	if typ, user, _ := event(t, c); typ != TypeFlipComplete || user != 7 || !seen.IsDone() || drv.last().FB.ID != fb {
		t.Errorf("event %d for %d, fence over %v", typ, user, seen.IsDone())
	}
	if v := must(p, c, ioModeGetcrtc, ModeCrtc{Crtc_id: n.crtc}); v.Mode_valid != 1 || v.Fb_id != fb {
		t.Errorf("GETCRTC: %+v", v)
	}
	// The framebuffer's number goes: so does the picture.
	must(p, c, ioModeRmfb, fb)
	if f := drv.last(); !f.On || f.FB != nil {
		t.Errorf("after RMFB: %+v", f)
	}
}

func TestVblank(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(false)
	refused(p, c, ioWaitVblank, WaitVblankReply{Type: VblankRelative}, syscall.EINVAL) // the screen is off
	fb, _ := p.picture(c, 640, 480)
	p.light(c, fb)
	now := must(p, c, ioWaitVblank, WaitVblankReply{Type: VblankRelative}).Sequence
	start := time.Now()
	then := must(p, c, ioWaitVblank, WaitVblankReply{Type: VblankRelative, Sequence: 6})
	if took := time.Since(start); then.Sequence < now+6 || took < 70*time.Millisecond || took > time.Second {
		t.Errorf("from %d to %d in %v", now, then.Sequence, took)
	}
	must(p, c, ioWaitVblank, WaitVblankReply{Type: VblankRelative | VblankEvent, Sequence: 1, Sec: 9})
	if typ, user, seq := event(t, c); typ != TypeVblank || user != 9 || seq <= then.Sequence {
		t.Errorf("event %d for %d at %d", typ, user, seq)
	}
	q := must(p, c, ioCrtcGetSequence, CrtcGetSequence{Crtc_id: d.kms.outs[0].crtc})
	if q.Active != 1 || q.Sequence <= uint64(then.Sequence) {
		t.Errorf("%+v", q)
	}
}
