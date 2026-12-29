package ext2

// xattrstore.go - writing an inode's extended attributes back (W41-S02):
// all into the inode's extra space when they fit there, else all into one
// attribute block, never both; a shared block (reference count above 1)
// is copied, never changed; a block no inode uses any more is freed, and
// i_blocks counts the block an inode holds. The volume is marked as having
// attributes (EXT2_FEATURE_COMPAT_EXT_ATTR) when a block is first written,
// as Linux does. Runs under the write lock; the caller writes the inode.
// Docs: WAVE-41-oci-podman.md (S02); xattr.go, xattrfmt.go.

import "syscall"

// storeXattrs makes xs in's attributes (in.fileACL and in.blocks512 change).
func (f *FS) storeXattrs(in *inode, xs []xattr) error {
	sortXattrs(xs)
	raw, err := f.rawInode(in.ino)
	if err != nil {
		return err
	}
	start, inInode := xattrArea(raw)
	if inInode {
		area := raw[start:]
		had := le.Uint32(area) == xattrMagic
		fits := len(xs) == 0 || encodeXattrs(area[xattrInodeMagic:], 0, xs)
		switch {
		case fits && len(xs) > 0:
			le.PutUint32(area, xattrMagic)
		case had || fits:
			clear(area) // empty, or every attribute goes to the block
		}
		if err := f.putRawInode(in.ino, raw); err != nil {
			return err
		}
		if fits {
			return f.releaseXattrBlock(in)
		}
	}
	if len(xs) == 0 {
		return f.releaseXattrBlock(in)
	}
	b, ok := encodeBlock(int(f.sb.blockSize), xs)
	if !ok {
		return syscall.ENOSPC
	}
	return f.writeXattrBlock(in, b)
}

// writeXattrBlock puts b in in's own attribute block: over the one it
// has if no other inode shares it, else in a new one.
func (f *FS) writeXattrBlock(in *inode, b []byte) error {
	if in.fileACL != 0 {
		old, err := f.xattrBlock(in.fileACL)
		if err != nil {
			return err
		}
		if _, refs, err := decodeBlock(old); err == nil && refs <= 1 {
			return f.putXattrBlock(b, in.fileACL)
		}
	}
	blk, err := f.allocBlock(f.goal(in)) // before the shared one is let go: this may fail, and be tried again
	if err != nil {
		return err
	}
	if err := f.releaseXattrBlock(in); err != nil {
		f.freeBlock(blk)
		return err
	}
	if err := f.putXattrBlock(b, blk); err != nil {
		f.freeBlock(blk)
		return err
	}
	in.fileACL = blk
	in.blocks512 += uint64(f.sb.blockSize / 512)
	le.PutUint32(f.super[sFeatureCompat:], le.Uint32(f.super[sFeatureCompat:])|compatExtAttr)
	return nil
}

func (f *FS) putXattrBlock(b []byte, blk uint32) error {
	f.sb.sealXattrBlock(blk, b)
	return f.putBlock(b, blk)
}

// releaseXattrBlock drops in's hold on its attribute block: the block's
// count goes down, or the block is freed with its last holder.
func (f *FS) releaseXattrBlock(in *inode) error {
	if in.fileACL == 0 {
		return nil
	}
	blk := in.fileACL
	b, err := f.xattrBlock(blk)
	if err != nil {
		return err
	}
	if _, refs, err := decodeBlock(b); err == nil && refs > 1 {
		le.PutUint32(b[xhRefcount:], refs-1)
		if err := f.putXattrBlock(b, blk); err != nil {
			return err
		}
	} else if err := f.freeBlock(blk); err != nil {
		return err
	}
	in.fileACL = 0
	in.blocks512 -= min(in.blocks512, uint64(f.sb.blockSize/512))
	return nil
}
