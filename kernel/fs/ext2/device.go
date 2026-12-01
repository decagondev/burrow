package ext2

// device.go - device nodes (W41-S03: an overlay's whiteout is a character
// device numbered 0/0, and container images carry device nodes): made by
// MakeDeviceAs, their number kept as Linux's ext2 keeps it, in the block
// pointers (a small one in i_block[0], else Linux's new encoding in
// i_block[1]), and reported as Linux's dev_t in fsattr.Attr.Rdev. A
// device, a named pipe or a socket owns no blocks: freeData never takes
// its pointers for blocks. Never opens a device (kernel/proc decides what
// opening one means). Docs: WAVE-41-oci-podman.md (S03).

import (
	"io/fs"

	"burrow/kernel/fsattr"
)

// MakeDeviceAs makes a device node, a character one when n.Mode has
// fs.ModeCharDevice, numbered rdev (Linux's dev_t).
func (f *FS) MakeDeviceAs(name string, n fsattr.New, rdev uint64) error {
	typ := uint16(modeBlk)
	if n.Mode&fs.ModeCharDevice != 0 {
		typ = modeChr
	}
	return f.change("mknod", name, func() error {
		dir, base, err := f.parentOf(name)
		if err != nil {
			return err
		}
		return f.create(dir, base, typ, n, func(in *inode) error {
			in.ptr[0], in.ptr[1] = encodeDev(rdev)
			return nil
		})
	})
}

func (in *inode) isDevice() bool {
	t := in.mode & modeType
	return t == modeChr || t == modeBlk
}

// hasBlocks says whether in's pointers are blocks: a regular file's, a
// directory's or a slow link's.
func (f *FS) hasBlocks(in *inode) bool {
	return (in.isReg() || in.isDir() || in.isLink()) && !f.fastLink(in)
}

// devMajor and devMinor split Linux's dev_t; mkdev joins them.
func devMajor(d uint64) uint32 { return uint32(d>>8&0xfff | d>>32&^0xfff) }
func devMinor(d uint64) uint32 { return uint32(d&0xff | d>>12&^0xff) }
func mkdev(major, minor uint32) uint64 {
	ma, mi := uint64(major), uint64(minor)
	return mi&0xff | ma&0xfff<<8 | mi&^0xff<<12 | ma&^0xfff<<32
}

// encodeDev is i_block[0] and i_block[1] for device number d.
func encodeDev(d uint64) (uint32, uint32) {
	ma, mi := devMajor(d), devMinor(d)
	if ma < 256 && mi < 256 {
		return ma<<8 | mi, 0
	}
	return 0, mi&0xff | ma<<8 | (mi&^0xff)<<12
}

// decodeDev is the device number in i_block[0] and i_block[1].
func decodeDev(b0, b1 uint32) uint64 {
	if b0 != 0 {
		return mkdev(b0>>8&0xff, b0&0xff)
	}
	return mkdev(b1&0xfff00>>8, b1&0xff|b1>>12&0xfff00)
}
