package ext2

// xattr.go - extended attributes (W41-S02, fsattr.Xattrer): read from an
// inode's extra space and from its attribute block (i_file_acl), written
// back whole after each change: into the inode's space when every
// attribute fits there (as ext4 prefers), else all into one attribute
// block. A block shared by several inodes (its reference count above 1,
// as mke2fs and Linux's ext2 make them) is never changed in place: this
// inode gets a block of its own and the shared one's count drops. A
// removed inode's block is given back (write.go). Immutable and
// append-only inodes refuse every change. Names are whole; a final link
// is never followed (kernel/proc resolved the path). Never writes on a
// read-only mount. Docs: WAVE-41-oci-podman.md (S02); xattrfmt.go.

import (
	"slices"
	"syscall"
)

// Xattr is name's attribute attr.
func (f *FS) Xattr(name, attr string) ([]byte, error) {
	idx, rest, ok := splitXattr(attr)
	if !ok {
		return nil, pathErr("getxattr", name, syscall.EOPNOTSUPP)
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, false)
	if err != nil {
		return nil, pathErr("getxattr", name, err)
	}
	xs, err := f.loadXattrs(in)
	if err != nil {
		return nil, pathErr("getxattr", name, err)
	}
	if i := findXattr(xs, idx, rest); i >= 0 {
		return xs[i].value, nil
	}
	return nil, pathErr("getxattr", name, syscall.ENODATA)
}

// Xattrs is the whole names of name's attributes.
func (f *FS) Xattrs(name string) ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, false)
	if err != nil {
		return nil, pathErr("listxattr", name, err)
	}
	xs, err := f.loadXattrs(in)
	if err != nil {
		return nil, pathErr("listxattr", name, err)
	}
	var out []string
	for _, x := range xs {
		if n := x.fullName(); n != "" {
			out = append(out, n)
		}
	}
	return out, nil
}

// SetXattr sets name's attribute attr to value; how is 0,
// fsattr.XattrCreate or fsattr.XattrReplace.
func (f *FS) SetXattr(name, attr string, value []byte, how int) error {
	idx, rest, ok := splitXattr(attr)
	switch {
	case !ok:
		return pathErr("setxattr", name, syscall.EOPNOTSUPP)
	case len(rest) > maxNameLen || int64(len(value)) > f.sb.blockSize-xattrHeaderSize:
		return pathErr("setxattr", name, syscall.ERANGE) // as Linux's ext2
	}
	return f.changeXattrs("setxattr", name, func(xs []xattr) ([]xattr, error) {
		i := findXattr(xs, idx, rest)
		switch {
		case i >= 0 && how == xattrCreate:
			return nil, syscall.EEXIST
		case i < 0 && how == xattrReplace:
			return nil, syscall.ENODATA
		case i >= 0:
			xs[i].value = slices.Clone(value)
			return xs, nil
		}
		return append(xs, xattr{index: idx, name: rest, value: slices.Clone(value)}), nil
	})
}

// RemoveXattr removes name's attribute attr.
func (f *FS) RemoveXattr(name, attr string) error {
	idx, rest, ok := splitXattr(attr)
	if !ok {
		return pathErr("removexattr", name, syscall.EOPNOTSUPP)
	}
	return f.changeXattrs("removexattr", name, func(xs []xattr) ([]xattr, error) {
		i := findXattr(xs, idx, rest)
		if i < 0 {
			return nil, syscall.ENODATA
		}
		return slices.Delete(xs, i, i+1), nil
	})
}

const (
	xattrCreate  = 1 // fsattr.XattrCreate
	xattrReplace = 2 // fsattr.XattrReplace
)

func findXattr(xs []xattr, idx uint8, name string) int {
	for i, x := range xs {
		if x.index == idx && x.name == name {
			return i
		}
	}
	return -1
}

// changeXattrs runs edit on name's attributes and stores what it returns.
func (f *FS) changeXattrs(op, name string, edit func([]xattr) ([]xattr, error)) error {
	return f.change(op, name, func() error {
		in, err := f.walk(name, false)
		if err != nil {
			return err
		}
		if err := fixed(in); err != nil {
			return err
		}
		xs, err := f.loadXattrs(in)
		if err != nil {
			return err
		}
		if xs, err = edit(xs); err != nil {
			return err
		}
		if err := f.storeXattrs(in, xs); err != nil {
			return err
		}
		in.ctime = f.stamp()
		return f.putInode(in, false)
	})
}

// rawInode is inode ino's bytes as stored.
func (f *FS) rawInode(ino uint32) ([]byte, error) {
	b := make([]byte, f.sb.inodeSize)
	_, err := f.r.ReadAt(b, f.inodeOffset(ino))
	return b, err
}

// xattrArea is where raw's attribute space starts (its magic), false
// where the inode has none: a 128-byte inode, or an implausible
// i_extra_isize.
func xattrArea(raw []byte) (int, bool) {
	if len(raw) <= oldInodeSize {
		return 0, false
	}
	start := oldInodeSize + int(le.Uint16(raw[iExtraIsize:]))
	if start < oldInodeSize+4 || start&3 != 0 || start+xattrInodeMagic+4 > len(raw) {
		return 0, false
	}
	return start, true
}

// loadXattrs is in's attributes: the inode's own, then its block's.
func (f *FS) loadXattrs(in *inode) ([]xattr, error) {
	raw, err := f.rawInode(in.ino)
	if err != nil {
		return nil, err
	}
	var xs []xattr
	if start, ok := xattrArea(raw); ok && le.Uint32(raw[start:]) == xattrMagic {
		if xs, err = decodeXattrs(raw[start+xattrInodeMagic:], 0); err != nil {
			return nil, err
		}
	}
	if in.fileACL != 0 {
		b, err := f.xattrBlock(in.fileACL)
		if err != nil {
			return nil, err
		}
		bxs, _, err := decodeBlock(b)
		if err != nil {
			return nil, err
		}
		xs = append(xs, bxs...)
	}
	return xs, nil
}

// xattrBlock reads attribute block blk.
func (f *FS) xattrBlock(blk uint32) ([]byte, error) {
	if blk < f.sb.firstDataBlock || blk >= f.sb.blocks {
		return nil, errBadXattr
	}
	b := make([]byte, f.sb.blockSize)
	if _, err := f.r.ReadAt(b, int64(blk)*f.sb.blockSize); err != nil {
		return nil, err
	}
	return b, f.sb.checkXattrBlock(blk, b)
}
