package drm

// props.go - what each kind of object can be asked and told by name, as
// Linux's drivers offer it. Each property reads and writes one field of a
// screen's state; the numbers programs use for them are made at start-up.

import (
	"encoding/binary"
	"syscall"
)

const maxI32 = 1<<31 - 1

// property is one name with its range or its values.
type property struct {
	id     uint32
	name   string
	flags  uint32
	values []uint64
	enums  []string // the value's names, by value
}

// objProp is a property as one kind of object has it.
type objProp struct {
	*property
	get func(k *kms, n *out, s *screen) uint64
	set func(tx *change, n *out, s *screen, v uint64) error // nil: only read
}

type propTable struct {
	k       *kms
	by      map[string]*property
	hotspot bool
}

func (k *kms) newProps() *propTable { return &propTable{k: k, by: map[string]*property{}} }

// prop is the property called name, made the first time.
func (t *propTable) prop(name string, flags uint32, values []uint64, enums ...string) *property {
	if p := t.by[name]; p != nil {
		return p
	}
	p := &property{t.k.id(), name, flags, values, enums}
	t.by[name], t.k.props[p.id] = p, p
	return p
}

func bool64(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

func (t *propTable) crtc() []objProp {
	atomicOnly := uint32(ModePropAtomic)
	return []objProp{
		{t.prop("ACTIVE", ModePropRange|atomicOnly, []uint64{0, 1}),
			func(_ *kms, _ *out, s *screen) uint64 { return bool64(s.active) },
			func(_ *change, _ *out, s *screen, v uint64) error { s.active = v != 0; return nil }},
		{t.prop("MODE_ID", ModePropBlob|atomicOnly, nil),
			func(_ *kms, _ *out, s *screen) uint64 {
				if s.mode == nil {
					return 0
				}
				return uint64(s.mode.id)
			},
			func(tx *change, _ *out, s *screen, v uint64) error { return tx.setMode(s, uint32(v)) }},
		{t.prop("OUT_FENCE_PTR", ModePropRange|atomicOnly, []uint64{0, ^uint64(0)}),
			func(*kms, *out, *screen) uint64 { return 0 },
			func(tx *change, n *out, _ *screen, v uint64) error { tx.outs[n.index].fencePtr = v; return nil }},
	}
}

func (t *propTable) connector() []objProp {
	zero := func(*kms, *out, *screen) uint64 { return 0 }
	return []objProp{
		{t.prop("EDID", ModePropBlob|ModePropImmutable, nil),
			func(_ *kms, n *out, _ *screen) uint64 {
				if n.edid == nil {
					return 0
				}
				return uint64(n.edid.id)
			}, nil},
		{t.prop("DPMS", ModePropEnum, nil, "On", "Standby", "Suspend", "Off"),
			func(_ *kms, _ *out, s *screen) uint64 {
				if s.active || s.mode == nil {
					return ModeDpmsOn
				}
				return ModeDpmsOff
			},
			func(tx *change, _ *out, s *screen, v uint64) error { // not by an atomic request, as on Linux
				if !tx.legacy {
					return syscall.EINVAL
				}
				s.active = v == ModeDpmsOn && s.mode != nil
				return nil
			}},
		{t.prop("link-status", ModePropEnum, nil, "Good", "Bad"), zero,
			func(*change, *out, *screen, uint64) error { return nil }},
		{t.prop("non-desktop", ModePropRange|ModePropImmutable, []uint64{0, 1}), zero, nil},
		{t.prop("CRTC_ID", ModePropObject|ModePropAtomic, []uint64{ModeObjectCrtc}),
			func(_ *kms, n *out, s *screen) uint64 { return uint64(n.crtc) * bool64(s.linked) },
			func(_ *change, n *out, s *screen, v uint64) error {
				if v != 0 && uint32(v) != n.crtc {
					return syscall.EINVAL
				}
				s.linked = v != 0
				return nil
			}},
	}
}

// plane's are the primary's (i 0) or the cursor's (i 1).
func (t *propTable) plane(i int, info Info) []objProp {
	u32 := []uint64{0, 1<<32 - 1}
	signed := []uint64{uint64(1<<64 - 1<<31), maxI32}
	kind := []uint64{1, 2}[i] // Overlay, Primary, Cursor
	field := func(name string, flags uint32, values []uint64, get func(*planeState) uint64, set func(*planeState, uint64)) objProp {
		return objProp{t.prop(name, flags|ModePropAtomic, values),
			func(_ *kms, _ *out, s *screen) uint64 { return get(s.plane(i)) },
			func(_ *change, _ *out, s *screen, v uint64) error { set(s.plane(i), v); return nil }}
	}
	ps := []objProp{
		{t.prop("type", ModePropEnum|ModePropImmutable, nil, "Overlay", "Primary", "Cursor"),
			func(*kms, *out, *screen) uint64 { return kind }, nil},
		{t.prop("FB_ID", ModePropObject|ModePropAtomic, []uint64{ModeObjectFb}),
			func(_ *kms, _ *out, s *screen) uint64 { return uint64(s.plane(i).fb.number()) },
			func(tx *change, n *out, s *screen, v uint64) error { return tx.setFB(n, s, i, uint32(v)) }},
		{t.prop("IN_FENCE_FD", ModePropSignedRange|ModePropAtomic, []uint64{^uint64(0), maxI32}),
			func(*kms, *out, *screen) uint64 { return ^uint64(0) },
			func(tx *change, n *out, _ *screen, v uint64) error { return tx.waitFor(n, int32(v)) }},
		{t.prop("CRTC_ID", ModePropObject|ModePropAtomic, []uint64{ModeObjectCrtc}),
			func(_ *kms, n *out, s *screen) uint64 { return uint64(n.crtc) * bool64(s.plane(i).on) },
			func(_ *change, n *out, s *screen, v uint64) error {
				if v != 0 && uint32(v) != n.crtc {
					return syscall.EINVAL
				}
				s.plane(i).on = v != 0
				return nil
			}},
		field("CRTC_X", ModePropSignedRange, signed, func(p *planeState) uint64 { return uint64(int64(p.x)) }, func(p *planeState, v uint64) { p.x = int32(v) }),
		field("CRTC_Y", ModePropSignedRange, signed, func(p *planeState) uint64 { return uint64(int64(p.y)) }, func(p *planeState, v uint64) { p.y = int32(v) }),
		field("CRTC_W", ModePropRange, u32, func(p *planeState) uint64 { return uint64(p.w) }, func(p *planeState, v uint64) { p.w = uint32(v) }),
		field("CRTC_H", ModePropRange, u32, func(p *planeState) uint64 { return uint64(p.h) }, func(p *planeState, v uint64) { p.h = uint32(v) }),
	}
	for j, name := range []string{"SRC_X", "SRC_Y", "SRC_W", "SRC_H"} {
		ps = append(ps, field(name, ModePropRange, u32, func(p *planeState) uint64 { return uint64(p.src[j]) }, func(p *planeState, v uint64) { p.src[j] = uint32(v) }))
	}
	ps = append(ps, objProp{t.prop("FB_DAMAGE_CLIPS", ModePropBlob|ModePropAtomic, nil),
		func(*kms, *out, *screen) uint64 { return 0 },
		func(tx *change, n *out, _ *screen, v uint64) error { return tx.setDamage(n, i, uint32(v)) }})
	if info.Modifiers {
		ps = append(ps, objProp{t.prop("IN_FORMATS", ModePropBlob|ModePropImmutable, nil),
			func(_ *kms, n *out, _ *screen) uint64 { return uint64(n.inFormats[i].id) }, nil})
	}
	if i == 1 && info.Hotspot {
		ps = append(ps,
			field("HOTSPOT_X", ModePropSignedRange, signed, func(p *planeState) uint64 { return uint64(int64(p.hotX)) }, func(p *planeState, v uint64) { p.hotX = int32(v) }),
			field("HOTSPOT_Y", ModePropSignedRange, signed, func(p *planeState) uint64 { return uint64(int64(p.hotY)) }, func(p *planeState, v uint64) { p.hotY = int32(v) }))
	}
	return ps
}

// valid is whether v is one p takes (drm_property_change_valid_get); what
// an object or blob number leads to is its setter's to find.
func (p *property) valid(v uint64) bool {
	switch {
	case p.flags&ModePropImmutable != 0:
		return false
	case p.flags&ModePropSignedRange != 0:
		return int64(v) >= int64(p.values[0]) && int64(v) <= int64(p.values[1])
	case p.flags&ModePropRange != 0:
		return v >= p.values[0] && v <= p.values[1]
	case p.flags&ModePropEnum != 0:
		return v < uint64(len(p.enums))
	}
	return v <= 1<<32-1
}

// formatsBlob is IN_FORMATS: every format, with the linear layout.
func formatsBlob(fs []uint32) []byte {
	const head, mod = 24, 24
	le := binary.LittleEndian
	at := (head + 4*len(fs) + 7) &^ 7
	b := make([]byte, at+mod)
	le.PutUint32(b[0:], 1)
	le.PutUint32(b[8:], uint32(len(fs)))
	le.PutUint32(b[12:], head)
	le.PutUint32(b[16:], 1)
	le.PutUint32(b[20:], uint32(at))
	for i, f := range fs {
		le.PutUint32(b[head+4*i:], f)
	}
	le.PutUint64(b[at:], 1<<len(fs)-1)
	le.PutUint64(b[at+16:], FormatModLinear)
	return b
}
