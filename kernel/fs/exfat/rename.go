package exfat

// rename.go - rename(2)'s rules on exFAT: a file replaces a file, a
// directory an empty directory, and no directory moves into itself. A name
// that is taken keeps its entry set, which is pointed at the moved file in
// one sector's write, so after a cut it names the old file or the new one;
// a free name gets a new set before the old one goes. In between the file
// has both names, never none. A replaced file's clusters are freed last.

import (
	"io/fs"
	"syscall"
)

// Rename moves oldname to newname.
func (f *FS) Rename(oldname, newname string) error {
	return f.change("rename", oldname, func() error {
		op, od, obase, err := f.parentOf(oldname)
		if err != nil {
			return err
		}
		src := od.byKey[f.up.key(obase)]
		if src == nil {
			return fs.ErrNotExist
		}
		np, nd, nbase, err := f.parentOf(newname)
		if err != nil {
			return pathErr("rename", newname, err)
		}
		if oldname == newname {
			return nil
		}
		units, err := newName(nbase)
		if err != nil {
			return pathErr("rename", newname, err)
		}
		for p := np; p != nil; p = p.parent {
			if p == src {
				return pathErr("rename", newname, syscall.EINVAL)
			}
		}
		if err := f.mapRuns(src); err != nil {
			return err
		}
		dst := nd.byKey[f.up.key(nbase)]
		if dst != nil && dst != src {
			switch {
			case src.isDir() && !dst.isDir():
				err = syscall.ENOTDIR
			case !src.isDir() && dst.isDir():
				err = syscall.EISDIR
			default:
				err = f.removable(dst)
			}
			if err != nil {
				return pathErr("rename", newname, err)
			}
			return f.takeOver(op, od, src, np, nd, dst)
		}
		return f.rename(op, od, src, np, nd, nbase, units)
	})
}

// takeOver moves src onto dst's entry set, and ends dst.
func (f *FS) takeOver(op *node, od *dirState, src, np *node, nd *dirState, dst *node) error {
	oldSlot, oldSet := src.slot, src.set
	od.drop(src)
	nd.drop(dst)
	set := append([]byte(nil), dst.set...)
	copy(set[feCreated:], src.set[feCreated:feModified])
	set[feCreated10], set[feCreatedTZ] = src.set[feCreated10], src.set[feCreatedTZ]
	src.parent, src.slot, src.set, src.name, src.key = np, dst.slot, set, dst.name, dst.key
	if err := f.writeSet(src); err != nil {
		return err
	}
	nd.add(src)
	f.loaded--
	if err := f.wipe(op, oldSlot, oldSet); err != nil {
		return err
	}
	return f.lose(dst)
}

// rename gives src a name nothing else has. One that fits in the old set's
// entries, in the same directory and sector, is written over it.
func (f *FS) rename(op *node, od *dirState, src, np *node, nd *dirState, base string, units []uint16) error {
	oldSlot, oldSet := src.slot, src.set
	set := f.newSet(units, src.attr, src.mtime)
	copy(set[feCreated:], oldSet[feCreated:feModified])
	set[feCreated10], set[feCreatedTZ] = oldSet[feCreated10], oldSet[feCreatedTZ]
	inPlace := op == np && len(set) == len(oldSet) && oldSlot%f.perSector()+len(set)/entryBytes <= f.perSector()
	src.set = set
	if inPlace {
		src.encode()
		if err := f.writeRuns(op.runs, src.set, int64(oldSlot)*entryBytes); err != nil {
			return err
		}
	} else {
		if err := f.insert(np, src); err != nil {
			src.set, src.slot = oldSet, oldSlot
			return err
		}
		if err := f.wipe(op, oldSlot, oldSet); err != nil {
			return err
		}
	}
	od.drop(src)
	src.parent, src.name, src.key = np, base, f.up.key(base)
	nd.add(src)
	return nil
}
