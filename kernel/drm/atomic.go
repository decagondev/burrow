package drm

// atomic.go - MODE_ATOMIC and the properties' and blobs' requests.

import (
	"syscall"

	"burrow/kernel/fs/devfs"
)

const (
	maxAtomicProps = 4096
	maxBlobBytes   = 1 << 20
)

func (c *Client) atomicCommit(q *ModeAtomic, u devfs.Caller) error {
	c.d.mu.Lock()
	can := c.atomic
	c.d.mu.Unlock()
	test, event := q.Flags&ModeAtomicTestOnly != 0, q.Flags&ModePageFlipEvent != 0
	if !can || q.Flags&^ModeAtomicFlags != 0 || q.Reserved != 0 || test && event || q.Flags&ModePageFlipAsync != 0 {
		return syscall.EINVAL
	}
	ids, err := inSlice[uint32](u, q.Objs_ptr, q.Count_objs, maxAtomicProps)
	if err != nil {
		return err
	}
	counts, err := inSlice[uint32](u, q.Count_props_ptr, q.Count_objs, maxAtomicProps)
	if err != nil {
		return err
	}
	total := uint64(0)
	for _, n := range counts {
		total += uint64(n)
	}
	props, err := inSlice[uint32](u, q.Props_ptr, uint32(min(total, maxAtomicProps+1)), maxAtomicProps)
	if err != nil {
		return err
	}
	values, err := inSlice[uint64](u, q.Prop_values_ptr, uint32(total), maxAtomicProps)
	if err != nil {
		return err
	}
	o := options{test: test, nonblock: q.Flags&ModeAtomicNonblock != 0, modeset: q.Flags&ModeAtomicAllowModeset != 0, event: event, user: q.User_data}
	return c.d.kms.transact(c, u, o, func(tx *change) error {
		at := 0
		for i, id := range ids {
			obj := tx.k.objects[id]
			if obj == nil || len(obj.props) == 0 {
				return syscall.ENOENT
			}
			for range counts[i] {
				if err := tx.set(obj, props[at], values[at]); err != nil {
					return err
				}
				at++
			}
		}
		return nil
	})
}

// set gives property id of obj the value v.
func (tx *change) set(obj *object, id uint32, v uint64) error {
	for _, p := range obj.props {
		if p.id != id {
			continue
		}
		if p.set == nil || !p.valid(v) {
			return syscall.EINVAL
		}
		oc := &tx.outs[obj.out.index]
		oc.touched = true
		if obj.kind != ModeObjectPlane || tx.k.objects[obj.out.primary] == obj {
			oc.picture = true
		}
		return p.set(tx, obj.out, &tx.next[obj.out.index], v)
	}
	return syscall.ENOENT
}

// visible are the properties c is shown: the atomic ones only to a client
// that said it knows them.
func (c *Client) visible(obj *object) []objProp {
	c.d.mu.Lock()
	all := c.atomic
	c.d.mu.Unlock()
	var ps []objProp
	for _, p := range obj.props {
		if all || p.flags&ModePropAtomic == 0 {
			ps = append(ps, p)
		}
	}
	return ps
}

// propsOf writes obj's properties and their values to the program's arrays
// of n, and returns how many there are. The state's lock is held.
func (c *Client) propsOf(obj *object, idsVA, valuesVA uint64, n uint32, u devfs.Caller) (uint32, error) {
	ps := c.visible(obj)
	if int(n) < len(ps) {
		return uint32(len(ps)), nil
	}
	ids, values := make([]uint32, len(ps)), make([]uint64, len(ps))
	k := &c.d.kms
	for i, p := range ps {
		ids[i], values[i] = p.id, p.get(k, obj.out, &k.cur[obj.out.index])
	}
	if err := outSlice(u, idsVA, ids); err != nil {
		return 0, err
	}
	return uint32(len(ps)), outSlice(u, valuesVA, values)
}

// object is number id's, of kind unless that is "any".
func (k *kms) object(id, kind uint32) *object {
	obj := k.objects[id]
	if obj == nil || kind != ModeObjectAny && obj.kind != kind {
		return nil
	}
	return obj
}

func (c *Client) objGetProps(q *ModeObjGetProperties, u devfs.Caller) (err error) {
	k := &c.d.kms
	k.mu.Lock()
	defer k.mu.Unlock()
	obj := k.object(q.Obj_id, q.Obj_type)
	if obj == nil {
		return syscall.ENOENT
	}
	if obj.props == nil {
		return syscall.EINVAL
	}
	q.Count_props, err = c.propsOf(obj, q.Props_ptr, q.Prop_values_ptr, q.Count_props, u)
	return err
}

func (c *Client) objSetProp(q *ModeObjSetProperty, u devfs.Caller) error {
	return c.d.kms.transact(c, u, options{modeset: true, legacy: true}, func(tx *change) error {
		obj := tx.k.object(q.Obj_id, q.Obj_type)
		if obj == nil {
			return syscall.ENOENT
		}
		for _, p := range obj.props {
			if p.id == q.Prop_id && p.flags&ModePropAtomic != 0 {
				return syscall.EINVAL
			}
		}
		err := tx.set(obj, q.Prop_id, q.Value)
		if err == syscall.ENOENT {
			err = syscall.EINVAL
		}
		return err
	})
}

func (c *Client) setProp(q *ModeConnectorSetProperty, u devfs.Caller) error {
	return c.objSetProp(&ModeObjSetProperty{Value: q.Value, Prop_id: q.Prop_id, Obj_id: q.Connector_id, Obj_type: ModeObjectConnector}, u)
}

func (c *Client) getProp(q *ModeGetProperty, u devfs.Caller) error {
	k := &c.d.kms
	k.mu.Lock()
	p := k.props[q.Prop_id]
	k.mu.Unlock()
	if p == nil {
		return syscall.ENOENT
	}
	q.Flags = p.flags
	setText(q.Name[:], p.name)
	values, room := p.values, q.Count_values
	enums, enumRoom := make([]ModePropertyEnum, len(p.enums)), q.Count_enum_blobs
	for i, name := range p.enums {
		values = append(values, uint64(i))
		enums[i].Value = uint64(i)
		setText(enums[i].Name[:], name)
	}
	q.Count_values, q.Count_enum_blobs = uint32(len(values)), uint32(len(enums))
	if int(room) >= len(values) {
		if err := outSlice(u, q.Values_ptr, values); err != nil {
			return err
		}
	}
	if int(enumRoom) >= len(enums) {
		return outSlice(u, q.Enum_blob_ptr, enums)
	}
	return nil
}

func (c *Client) getBlob(q *ModeGetBlob, u devfs.Caller) error {
	k := &c.d.kms
	k.mu.Lock()
	b := k.blob(q.Id)
	k.mu.Unlock()
	if b == nil {
		return syscall.ENOENT
	}
	room := q.Length
	q.Length = uint32(len(b.data))
	if room != q.Length {
		return nil
	}
	return outSlice(u, q.Data, b.data)
}

func (c *Client) createBlob(q *ModeCreateBlob, u devfs.Caller) error {
	if q.Length == 0 {
		return syscall.EINVAL
	}
	data, err := inSlice[byte](u, q.Data, q.Length, maxBlobBytes)
	if err != nil {
		return err
	}
	k := &c.d.kms
	k.mu.Lock()
	defer k.mu.Unlock()
	q.Id = k.newBlob(append(make([]byte, 0, len(data)+8), data...), c).id
	return nil
}

func (c *Client) destroyBlob(q *ModeDestroyBlob, _ devfs.Caller) error {
	k := &c.d.kms
	k.mu.Lock()
	defer k.mu.Unlock()
	switch b := k.blobs[q.Id]; {
	case b == nil:
		return syscall.ENOENT
	case b.owner != c:
		return syscall.EPERM
	}
	delete(k.blobs, q.Id)
	return nil
}
