// controls.go - brightness and the like: what there is, and getting and
// setting one, singly (VIDIOC_G_CTRL) and several at once
// (VIDIOC_G_EXT_CTRLS).
package v4l2

import (
	"slices"
	"syscall"
)

// control is the one a program names, or the next one after it.
func (h *handle) control(id uint32) (Control, bool) {
	all := slices.Clone(h.d.cam.Controls())
	if len(all) > 0 {
		all = append(all, Control{ID: UserClass, Name: "User Controls"})
	}
	slices.SortFunc(all, func(a, b Control) int { return int(a.ID) - int(b.ID) })
	next := id&ctrlNext != 0
	for _, c := range all {
		if !next && c.ID == id || next && c.ID > id&ctrlIDMask {
			return c, true
		}
	}
	return Control{}, false
}

func (h *handle) queryCtrl(b []byte) error {
	c, ok := h.control(le.Uint32(b))
	if !ok {
		return syscall.EINVAL
	}
	clear(b)
	le.PutUint32(b, c.ID)
	le.PutUint32(b[4:], c.kind())
	text(b[8:40], c.Name)
	for i, v := range []int32{c.Min, c.Max, c.Step, c.Default} {
		le.PutUint32(b[40+4*i:], uint32(v))
	}
	le.PutUint32(b[56:], c.flags())
	return nil
}

// queryExtCtrl is the same in the structure with room for more, which
// v4l2-ctl and v4l2-compliance ask first.
func (h *handle) queryExtCtrl(b []byte) error {
	c, ok := h.control(le.Uint32(b))
	if !ok {
		return syscall.EINVAL
	}
	clear(b)
	le.PutUint32(b, c.ID)
	le.PutUint32(b[4:], c.kind())
	text(b[8:40], c.Name)
	for i, v := range []int32{c.Min, c.Max, c.Step, c.Default} {
		le.PutUint64(b[40+8*i:], uint64(int64(v)))
	}
	le.PutUint32(b[72:], c.flags())
	le.PutUint32(b[76:], 4) // bytes of a value, and one of them
	le.PutUint32(b[80:], 1)
	return nil
}

// class says that c is only a heading: it has no value.
func (c Control) class() bool { return c.ID == UserClass }

func (c Control) flags() uint32 {
	if c.class() {
		return ctrlNoAccess
	}
	return 0
}

func (c Control) kind() uint32 {
	switch {
	case c.class():
		return ctrlClass
	case c.Boolean:
		return ctrlBoolean
	case c.Menu != nil:
		return ctrlMenu
	}
	return ctrlInteger
}

func (h *handle) queryMenu(b []byte) error {
	c, ok := h.control(le.Uint32(b))
	i := le.Uint32(b[4:])
	if !ok || int(i) >= len(c.Menu) || int32(i) < c.Min || int32(i) > c.Max {
		return syscall.EINVAL
	}
	clear(b[8:])
	text(b[8:40], c.Menu[i])
	return nil
}

func (h *handle) getCtrl(b []byte) error {
	v, err := h.get(le.Uint32(b))
	le.PutUint32(b[4:], uint32(v))
	return err
}

func (h *handle) setCtrl(b []byte) error {
	v, err := h.fit(le.Uint32(b), int32(le.Uint32(b[4:])))
	if err != nil {
		return err
	}
	le.PutUint32(b[4:], uint32(v))
	return h.set(le.Uint32(b), v)
}

func (h *handle) get(id uint32) (int32, error) {
	c, ok := h.control(id &^ ctrlNext)
	if !ok {
		return 0, syscall.EINVAL
	}
	if c.class() {
		return 0, syscall.EACCES
	}
	v, err := h.d.cam.Get(id)
	if err != nil {
		return 0, syscall.EIO
	}
	return v, nil
}

func (h *handle) set(id uint32, v int32) error {
	if err := h.d.cam.Set(id, v); err != nil {
		return syscall.EIO
	}
	h.d.tellAll(h, id, v)
	return nil
}

// fit is v as the control takes it: within its limits, on one of its steps.
func (h *handle) fit(id uint32, v int32) (int32, error) {
	c, ok := h.control(id &^ ctrlNext)
	if !ok {
		return 0, syscall.EINVAL
	}
	if c.class() {
		return 0, syscall.EACCES
	}
	if c.Menu != nil && (v < c.Min || v > c.Max) {
		return 0, syscall.ERANGE
	}
	v = min(max(v, c.Min), c.Max)
	if c.Step > 1 {
		v = c.Min + (v-c.Min+c.Step/2)/c.Step*c.Step
	}
	return min(v, c.Max), nil
}

// extCtrls answers the three requests about several controls. A wrong one
// is named in error_idx; before anything was set, that is the count.
func (h *handle) extCtrls(req, arg uint64, in, out copyFn) error {
	head := make([]byte, req>>16&0x3FFF)
	if err := in(arg, head); err != nil {
		return err
	}
	which, n, at := le.Uint32(head), le.Uint32(head[4:]), le.Uint64(head[24:])
	if n > maxExtCtrls || which >= whichRequest { // nor a least and a most to be asked for
		return syscall.EINVAL
	}
	list := make([]byte, n*extCtrlBytes)
	if err := in(at, list); err != nil && n > 0 {
		return err
	}
	bad := func(i uint32, err error) error {
		le.PutUint32(head[8:], i)
		out(arg, head)
		return err
	}
	for i := range n { // look before anything is changed
		c := list[i*extCtrlBytes:]
		id := le.Uint32(c)
		v, err := h.fit(id, int32(le.Uint32(c[12:])))
		if err == nil && which != 0 && which != whichDefault && which != id&ctrlClassOf || which == whichDefault && req != getExtCtrls {
			err = syscall.EINVAL
		}
		if err != nil {
			if req != tryExtCtrls {
				i = n
			}
			return bad(i, err)
		}
		if req != getExtCtrls {
			le.PutUint32(c[12:], uint32(v))
		}
	}
	for i := range n {
		c := list[i*extCtrlBytes:]
		if err := h.extCtrl(req, which, c); err != nil {
			return bad(i, err)
		}
	}
	if n > 0 {
		if err := out(at, list); err != nil {
			return err
		}
	}
	return out(arg, head)
}

// extCtrl gets or sets one of the list.
func (h *handle) extCtrl(req uint64, which uint32, c []byte) error {
	id := le.Uint32(c)
	switch {
	case req == tryExtCtrls:
		return nil
	case req == setExtCtrls:
		return h.set(id, int32(le.Uint32(c[12:])))
	case which == whichDefault:
		ctl, _ := h.control(id)
		le.PutUint32(c[12:], uint32(ctl.Default))
		return nil
	}
	v, err := h.get(id)
	le.PutUint32(c[12:], uint32(v))
	return err
}
